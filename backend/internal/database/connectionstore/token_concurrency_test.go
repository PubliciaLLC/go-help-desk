package connectionstore_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/connectionstore"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/connection"
	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

// outcome is the token endpoint's verdict (the contract's connection.Outcome,
// which WP-1b owns). It is restated here so the store's transaction can be
// exercised the way the service will run it: the function returns nil for
// every outcome but a store fault, so the transaction COMMITS for Refused and
// Replayed as well as Issued.
type outcome int

const (
	issued outcome = iota + 1
	refused
	replayed
)

// exchange is contract 4.4's code exchange written against the store, with the
// checks that need no input from the test left out (client, redirect, PKCE).
func exchange(ctx context.Context, r *connectionstore.Runner, codeHash, accessHash, refreshHash string) (outcome, error) {
	var out outcome
	err := r.InTx(ctx, func(s connection.Store, a audit.Store) error {
		out = 0 // a retried attempt starts clean
		spent, found, err := s.SpendCode(ctx, codeHash)
		if err != nil {
			return err
		}
		if !found {
			g, replay, err := s.ReplayedCodeGrant(ctx, codeHash)
			if err != nil {
				return err
			}
			if !replay {
				out = refused
				return nil
			}
			if _, _, err := s.DeleteGrant(ctx, g); err != nil {
				return err
			}
			if err := a.Create(ctx, audit.Entry{
				ID: uuid.New(), EntityType: "oauth_connection", EntityID: g, Action: "code_replayed", CreatedAt: time.Now(),
			}); err != nil {
				return err
			}
			out = replayed
			return nil
		}
		exp := time.Now().Add(time.Hour)
		for _, tk := range []connection.NewToken{
			{TokenHash: accessHash, GrantID: spent.GrantID, Kind: "access", Scopes: spent.Scopes, ExpiresAt: exp},
			{TokenHash: refreshHash, GrantID: spent.GrantID, Kind: "refresh", Scopes: spent.Scopes, ExpiresAt: exp},
		} {
			if err := s.InsertToken(ctx, tk); err != nil {
				return err
			}
		}
		if err := s.MarkClientRedeemed(ctx, spent.ClientRowID); err != nil {
			return err
		}
		if err := s.TouchGrant(ctx, spent.GrantID); err != nil {
			return err
		}
		out = issued
		return nil
	})
	if errors.Is(err, connection.ErrGrantGone) {
		return refused, nil // the connection was deleted under it: invalid_grant
	}
	return out, err
}

// seedApproved commits a client, a person, a connection and an approved
// request holding a code, and returns the connection's id.
func seedApproved(t *testing.T, ctx context.Context, r *connectionstore.Runner, uid, clientRow uuid.UUID, handle, code string) uuid.UUID {
	t.Helper()
	grant := uuid.New()
	require.NoError(t, r.InTx(ctx, func(s connection.Store, _ audit.Store) error {
		if ok, err := s.InsertGrant(ctx, connection.NewGrant{
			ID: grant, UserID: uid, ClientRowID: clientRow, Scopes: []string{"tickets:read"},
			Resource: "https://h.example/mcp", ExpiresAt: time.Now().Add(time.Hour),
		}, 20); err != nil || !ok {
			return errors.Join(err, errors.New("grant not inserted"))
		}
		if ok, err := s.InsertRequest(ctx, newReq(clientRow, handle), 100, 100); err != nil || !ok {
			return errors.Join(err, errors.New("request not inserted"))
		}
		if ok, err := s.ApproveRequest(ctx, connection.Approval{
			HandleHash: handle, BindingHash: "bind-" + handle, UserID: uid, GrantID: grant,
			Scopes: []string{"tickets:read"}, CodeHash: code, CodeExpiresAt: time.Now().Add(time.Minute),
		}); err != nil || !ok {
			return errors.Join(err, errors.New("request not approved"))
		}
		return nil
	}))
	return grant
}

// Two exchanges of the same code at the same instant: one spends it and is
// issued a pair; the other finds it spent, sees the replay, and deletes the
// connection, so the pair the first was issued is dead too. Run on committed
// transactions in a database of its own: the second statement waits on the
// first's row lock, which a single rolled-back transaction cannot show.
func TestToken_ConcurrentSpendOneWins(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	defer closeDB()
	ctx := context.Background()
	r := connectionstore.NewRunner(db.SQL)
	s := connectionstore.New(db.Queries)

	uid := uuid.New()
	_, err := db.SQL.ExecContext(ctx, `INSERT INTO users (id, email, display_name, role) VALUES ($1, 'u@example.com', 'U', 'user')`, uid)
	require.NoError(t, err)
	clientRow := uuid.New()
	_, err = db.SQL.ExecContext(ctx, `INSERT INTO oauth_public_clients (id, client_id, metadata_hash, redirect_uris)
		VALUES ($1, 'ghd_pc_`+hex(32, "a")+`', '`+hex(64, "a")+`', '{https://app.example/cb}')`, clientRow)
	require.NoError(t, err)

	for round := 0; round < 10; round++ {
		handle, code := "h"+uuid.NewString(), "code"+uuid.NewString()
		grant := seedApproved(t, ctx, r, uid, clientRow, handle, code)

		type result struct {
			out        outcome
			err        error
			access     string
			refreshTok string
		}
		results := make([]result, 2)
		start := make(chan struct{})
		var wg sync.WaitGroup
		for i := range results {
			results[i].access = uuid.NewString() + uuid.NewString()[:28]
			results[i].access = hex(32, string(rune('a'+i))) + hex(32, "0")
			results[i].refreshTok = hex(32, string(rune('c'+i))) + hex(32, "1")
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				results[i].out, results[i].err = exchange(ctx, r, code, results[i].access, results[i].refreshTok)
			}()
		}
		close(start)
		wg.Wait()

		var won, lost *result
		for i := range results {
			require.NoError(t, results[i].err)
			switch results[i].out {
			case issued:
				require.Nil(t, won, "round %d: two pairs issued", round)
				won = &results[i]
			case replayed:
				require.Nil(t, lost, "round %d: two replays", round)
				lost = &results[i]
			default:
				t.Fatalf("round %d: outcome %d", round, results[i].out)
			}
		}
		require.NotNil(t, won, "round %d: nobody was issued a pair", round)
		require.NotNil(t, lost, "round %d: the second exchange was not seen as a replay", round)

		_, found, err := s.GrantWithClient(ctx, grant)
		require.NoError(t, err)
		require.False(t, found, "round %d: the replay deleted the connection", round)
		_, found, err = s.LookupToken(ctx, won.access)
		require.NoError(t, err)
		require.False(t, found, "round %d: the issued access token is dead with its connection", round)
		_, found, err = s.SpendRefresh(ctx, won.refreshTok, "ghd_pc_"+hex(32, "a"))
		require.NoError(t, err)
		require.False(t, found, "round %d: and so is the refresh token", round)

		var entries int
		require.NoError(t, db.SQL.QueryRowContext(ctx,
			`SELECT count(*) FROM audit_log WHERE action = 'code_replayed' AND entity_id = $1`, grant).Scan(&entries))
		require.Equal(t, 1, entries, "round %d: the replay is audited once, committed with the delete", round)
	}
}

// A token insert for a connection that is gone (SQLSTATE 23503) comes back as
// ErrGrantGone, and because the transaction fails the spend it was part of is
// undone with it: the code is unspent, though its connection no longer exists.
// (A connection deleted while an exchange is between its spend and its insert
// is a lock cycle, which Postgres breaks with 40P01; dbretry runs the exchange
// again and it finds nothing to spend.)
func TestToken_ErrGrantGoneRollsTheSpendBack(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	defer closeDB()
	ctx := context.Background()
	r := connectionstore.NewRunner(db.SQL)

	uid, clientRow := uuid.New(), uuid.New()
	_, err := db.SQL.ExecContext(ctx, `INSERT INTO users (id, email, display_name, role) VALUES ($1, 'u@example.com', 'U', 'user')`, uid)
	require.NoError(t, err)
	_, err = db.SQL.ExecContext(ctx, `INSERT INTO oauth_public_clients (id, client_id, metadata_hash, redirect_uris)
		VALUES ($1, 'ghd_pc_`+hex(32, "a")+`', '`+hex(64, "a")+`', '{https://app.example/cb}')`, clientRow)
	require.NoError(t, err)
	seedApproved(t, ctx, r, uid, clientRow, "h1", "code1")

	err = r.InTx(ctx, func(s connection.Store, _ audit.Store) error {
		if _, found, err := s.SpendCode(ctx, "code1"); err != nil || !found {
			return errors.Join(err, errors.New("not spent"))
		}
		return s.InsertToken(ctx, connection.NewToken{
			TokenHash: hex(64, "a"), GrantID: uuid.New(), Kind: "access", Scopes: []string{"tickets:read"},
			ExpiresAt: time.Now().Add(time.Hour),
		})
	})
	require.ErrorIs(t, err, connection.ErrGrantGone)

	_, found, err := connectionstore.New(db.Queries).SpendCode(ctx, "code1")
	require.NoError(t, err)
	require.True(t, found, "rolled back with the failed insert")
}
