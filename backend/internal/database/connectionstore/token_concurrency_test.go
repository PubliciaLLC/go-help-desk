package connectionstore_test

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/connectionstore"
	"github.com/publiciallc/go-help-desk/backend/internal/dbgen"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/connection"
	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

// These tests COMMIT, in a database of their own: the second statement of a race
// waits on the first's row lock, which one rolled-back transaction cannot show.

// countingAtomic counts how many times the Runner ran a function, a retry after a
// deadlock included.
type countingAtomic struct {
	*connectionstore.Runner
	runs *atomic.Int64
}

func (a countingAtomic) InTx(ctx context.Context, fn func(connection.Store, audit.Store) error) error {
	return a.Runner.InTx(ctx, func(s connection.Store, au audit.Store) error {
		a.runs.Add(1)
		return fn(s, au)
	})
}

// raceEnv is the Service over the real store and Runner, on committed
// transactions, with one person and one app.
type raceEnv struct {
	*e2e
	db   *testutil.DB
	runs *atomic.Int64
}

func newRaceEnv(t *testing.T) *raceEnv {
	t.Helper()
	db, closeDB := testutil.NewIsolatedDB(t)
	t.Cleanup(closeDB)
	ctx := context.Background()
	owner := uuid.New()
	_, err := db.SQL.ExecContext(ctx, `INSERT INTO users (id, email, display_name, role) VALUES ($1, $2, 'Owner', 'staff')`,
		owner, owner.String()+"@example.com")
	require.NoError(t, err)
	runs := &atomic.Int64{}
	svc := connection.NewService(connectionstore.New(db.Queries),
		countingAtomic{Runner: connectionstore.NewRunner(db.SQL), runs: runs},
		connection.Config{Issuer: e2eIssuer}, func() time.Time { return time.Now().UTC() })
	name := "Race app"
	client, _, err := svc.Register(ctx, connection.RegistrationInput{Name: &name, RedirectURIs: []string{e2eRedirect}})
	require.NoError(t, err)
	return &raceEnv{
		e2e:  &e2e{t: t, ctx: ctx, db: db.SQL, svc: svc, owner: owner, client: client, verifier: strings.Repeat("v", 43)},
		db:   db,
		runs: runs,
	}
}

// approved is a code for a new connection, not yet exchanged.
func (r *raceEnv) approved() (code string) {
	r.t.Helper()
	handle, binding := r.authorize()
	redirect, err := r.approve(r.svc, handle, binding, false)
	require.NoError(r.t, err)
	return codeOf(r.t, redirect)
}

func (r *raceEnv) clearGrants() {
	_, err := r.db.SQL.ExecContext(r.ctx, `DELETE FROM oauth_grants`)
	require.NoError(r.t, err)
}

type exchanged struct {
	pair connection.TokenPair
	out  connection.Outcome
	err  error
}

// together runs each function at the same instant.
func together(fns ...func()) {
	start := make(chan struct{})
	var wg sync.WaitGroup
	for _, fn := range fns {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			fn()
		}()
	}
	close(start)
	wg.Wait()
}

// Two exchanges of the same code at the same instant, through the Service: one
// spends it and is issued a pair; the other finds it spent, sees the replay, and
// deletes the connection, so the pair the first was issued is dead too.
func TestToken_ConcurrentSpendOneWins(t *testing.T) {
	r := newRaceEnv(t)
	for round := 0; round < 10; round++ {
		code := r.approved()
		res := make([]exchanged, 2)
		var fns []func()
		for i := range res {
			fns = append(fns, func() {
				res[i].pair, res[i].out, res[i].err = r.svc.Exchange(r.ctx, connection.ExchangeInput{
					Code: code, ClientID: r.client.ClientID, CodeVerifier: r.verifier, RedirectURI: e2eRedirect,
				})
			})
		}
		together(fns...)

		var won, lost *exchanged
		for i := range res {
			require.NoError(t, res[i].err, "round %d", round)
			switch res[i].out {
			case connection.Issued:
				require.Nil(t, won, "round %d: two pairs issued", round)
				won = &res[i]
			case connection.Replayed:
				require.Nil(t, lost, "round %d: two replays", round)
				lost = &res[i]
			default:
				t.Fatalf("round %d: outcome %d", round, res[i].out)
			}
		}
		require.NotNil(t, won, "round %d: nobody was issued a pair", round)
		require.NotNil(t, lost, "round %d: the second exchange was not seen as a replay", round)

		require.Zero(t, r.count(`SELECT count(*) FROM oauth_grants`), "round %d: the replay deleted the connection", round)
		_, err := r.svc.LookupToken(r.ctx, won.pair.Access)
		require.ErrorIs(t, err, connection.ErrNotFound, "round %d: the issued access token is dead with its connection", round)
		_, out, err := r.svc.Refresh(r.ctx, connection.RefreshInput{RefreshToken: won.pair.Refresh, ClientID: r.client.ClientID})
		require.NoError(t, err)
		require.Equal(t, connection.Refused, out, "round %d: and so is the refresh token", round)
		require.Equal(t, 1, r.count(`SELECT count(*) FROM audit_log WHERE entity_type = $1 AND action = $2`,
			connection.EntityGrant, connection.ActionRevoked), "round %d: the replay is audited once, committed with the delete", round)
		_, err = r.db.SQL.ExecContext(r.ctx, `DELETE FROM audit_log WHERE entity_type = $1`, connection.EntityGrant)
		require.NoError(t, err)
	}
}

// Two parallel refreshes of one token, as a client does routinely: one rotates
// it, the other lands in the grace window and is refused. Nothing is revoked and
// the rotated pair works.
func TestToken_ConcurrentRefreshOneIssuedOneInGrace(t *testing.T) {
	r := newRaceEnv(t)
	for round := 0; round < 10; round++ {
		pair, _, grantID := r.connect()
		res := make([]exchanged, 2)
		var fns []func()
		for i := range res {
			fns = append(fns, func() {
				res[i].pair, res[i].out, res[i].err = r.svc.Refresh(r.ctx, connection.RefreshInput{
					RefreshToken: pair.Refresh, ClientID: r.client.ClientID,
				})
			})
		}
		together(fns...)

		var issued *exchanged
		var graced int
		for i := range res {
			require.NoError(t, res[i].err, "round %d", round)
			switch res[i].out {
			case connection.Issued:
				require.Nil(t, issued, "round %d: two pairs issued", round)
				issued = &res[i]
			case connection.InGrace:
				graced++
			default:
				t.Fatalf("round %d: outcome %d", round, res[i].out)
			}
		}
		require.NotNil(t, issued, "round %d", round)
		require.Equal(t, 1, graced, "round %d: the other is in grace", round)
		require.Equal(t, 1, r.count(`SELECT count(*) FROM oauth_grants WHERE id = $1`, grantID), "round %d: the connection lives", round)
		_, err := r.svc.LookupToken(r.ctx, issued.pair.Access)
		require.NoError(t, err, "round %d: the rotated pair works", round)
		require.Zero(t, r.audited(grantID, connection.ActionRevoked), "round %d: a grace is not a revocation", round)
		r.clearGrants()
	}
}

// Reuse after the grace, over Postgres: the spent token presented again later
// deletes the connection and says so in the audit log, in the same transaction.
func TestToken_ReuseAfterGraceRevokesOverPostgres(t *testing.T) {
	r := newRaceEnv(t)
	pair, _, grantID := r.connect()
	rotated, out, err := r.svc.Refresh(r.ctx, connection.RefreshInput{RefreshToken: pair.Refresh, ClientID: r.client.ClientID})
	require.NoError(t, err)
	require.Equal(t, connection.Issued, out)

	_, err = r.db.SQL.ExecContext(r.ctx,
		`UPDATE oauth_tokens SET used_at = clock_timestamp() - interval '11 seconds' WHERE kind = 'refresh' AND used_at IS NOT NULL`)
	require.NoError(t, err)
	_, out, err = r.svc.Refresh(r.ctx, connection.RefreshInput{RefreshToken: pair.Refresh, ClientID: r.client.ClientID})
	require.NoError(t, err)
	require.Equal(t, connection.Replayed, out)

	require.Zero(t, r.count(`SELECT count(*) FROM oauth_grants`))
	require.Zero(t, r.count(`SELECT count(*) FROM oauth_tokens`), "everything the connection issued went with it")
	_, err = r.svc.LookupToken(r.ctx, rotated.Access)
	require.ErrorIs(t, err, connection.ErrNotFound)
	require.Equal(t, 1, r.audited(grantID, connection.ActionRevoked))
	_, out, err = r.svc.Refresh(r.ctx, connection.RefreshInput{RefreshToken: rotated.Refresh, ClientID: r.client.ClientID})
	require.NoError(t, err)
	require.Equal(t, connection.Refused, out, "after the revocation the token is just unknown")
}

// waitBlocked waits until some other session is waiting on a lock with a
// statement that contains fragment.
func waitBlocked(t *testing.T, db *sql.DB, fragment string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		var n int
		require.NoError(t, db.QueryRow(`SELECT count(*) FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock' AND query LIKE '%' || $1 || '%'`, fragment).Scan(&n))
		if n > 0 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("nothing is waiting on a lock in %q", fragment)
}

// A spend and a delete of its connection must not deadlock. Both take the
// connection's row lock first: the spend holds it before it touches the code or
// the token, so the delete waits for the spend's commit instead of holding the
// connection while the spend holds the row the delete's cascade needs.
//
// The interleaving is forced: the spend has run, the delete is queued behind it,
// and only then does the spend insert its tokens (which needs the connection).
// With the locks the other way round this is a deadlock and one side is killed
// after the deadlock timeout.
func TestToken_SpendAndConnectionDeleteDoNotDeadlock(t *testing.T) {
	for _, kind := range []string{"code", "refresh"} {
		t.Run(kind, func(t *testing.T) {
			r := newRaceEnv(t)
			var spendTx *sql.Tx
			var grantID uuid.UUID
			var spend func(connection.Store) error

			switch kind {
			case "code":
				code := r.approved()
				require.NoError(t, r.db.SQL.QueryRowContext(r.ctx, `SELECT grant_id FROM oauth_authorization_requests WHERE code_hash = $1`,
					connection.HashSecret(code)).Scan(&grantID))
				spend = func(s connection.Store) error {
					_, found, err := s.SpendCode(r.ctx, connection.HashSecret(code))
					if err == nil && !found {
						err = errors.New("code not spent")
					}
					return err
				}
			case "refresh":
				pair, _, id := r.connect()
				grantID = id
				spend = func(s connection.Store) error {
					_, found, err := s.SpendRefresh(r.ctx, connection.HashSecret(pair.Refresh), r.client.ClientID)
					if err == nil && !found {
						err = errors.New("refresh token not spent")
					}
					return err
				}
			}

			spendTx, err := r.db.SQL.BeginTx(r.ctx, nil)
			require.NoError(t, err)
			defer func() { _ = spendTx.Rollback() }()
			spendStore := connectionstore.New(dbgen.New(spendTx))
			require.NoError(t, spend(spendStore))

			deleteTx, err := r.db.SQL.BeginTx(r.ctx, nil)
			require.NoError(t, err)
			defer func() { _ = deleteTx.Rollback() }()
			deleted := make(chan error, 1)
			go func() {
				_, found, err := connectionstore.New(dbgen.New(deleteTx)).DeleteGrant(r.ctx, grantID)
				if err == nil && !found {
					err = errors.New("connection not deleted")
				}
				if err == nil {
					err = deleteTx.Commit()
				}
				deleted <- err
			}()
			waitBlocked(t, r.db.SQL, "DELETE FROM oauth_grants")

			for _, k := range []connection.TokenKind{connection.KindAccess, connection.KindRefresh} {
				_, err := spendStore.InsertToken(r.ctx, connection.NewToken{
					TokenHash: connection.HashSecret(string(k) + uuid.NewString()), GrantID: grantID, Kind: string(k),
					Scopes: []string{"tickets:read"}, TTL: time.Hour,
				})
				require.NoError(t, err, "the spend was killed to break a lock cycle: %s", k)
			}
			require.NoError(t, spendTx.Commit())
			select {
			case err := <-deleted:
				require.NoError(t, err, "the delete was killed to break a lock cycle")
			case <-time.After(5 * time.Second):
				t.Fatal("the delete never finished")
			}

			require.Zero(t, r.count(`SELECT count(*) FROM oauth_grants`), "the delete won in the end")
			require.Zero(t, r.count(`SELECT count(*) FROM oauth_tokens`), "and took the spend's tokens with it")
		})
	}
}

// A spend racing a delete through the Service: whichever wins, nobody gets an
// error, the end state is the same (no connection, no token), and no function
// ran twice: nothing needed a deadlock retry.
func TestToken_SpendRacingARevokeIsDeterministic(t *testing.T) {
	r := newRaceEnv(t)
	for round := 0; round < 15; round++ {
		code := r.approved()
		var grantID uuid.UUID
		require.NoError(t, r.db.SQL.QueryRowContext(r.ctx, `SELECT grant_id FROM oauth_authorization_requests WHERE code_hash = $1`,
			connection.HashSecret(code)).Scan(&grantID))

		before := r.runs.Load()
		var ex exchanged
		var revokeErr error
		together(
			func() {
				ex.pair, ex.out, ex.err = r.svc.Exchange(r.ctx, connection.ExchangeInput{
					Code: code, ClientID: r.client.ClientID, CodeVerifier: r.verifier, RedirectURI: e2eRedirect,
				})
			},
			func() { revokeErr = r.svc.RevokeOne(r.ctx, r.owner, r.owner, grantID, connection.ReasonOwner) },
		)
		require.NoError(t, ex.err, "round %d", round)
		require.NoError(t, revokeErr, "round %d", round)
		require.Contains(t, []connection.Outcome{connection.Issued, connection.Refused}, ex.out, "round %d", round)
		require.EqualValues(t, 2, r.runs.Load()-before, "round %d: a transaction was retried: a lock cycle", round)

		require.Zero(t, r.count(`SELECT count(*) FROM oauth_grants`), "round %d", round)
		require.Zero(t, r.count(`SELECT count(*) FROM oauth_tokens`), "round %d", round)
		if ex.out == connection.Issued {
			_, err := r.svc.LookupToken(r.ctx, ex.pair.Access)
			require.ErrorIs(t, err, connection.ErrNotFound, "round %d: the pair died with its connection", round)
		}
	}
}

// The Runner runs a function again when Postgres kills its transaction to break
// a lock cycle, and the second attempt succeeds. Two transactions take two
// people's rows in opposite orders on purpose.
func TestRunner_RetriesADeadlockedTransaction(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	defer closeDB()
	ctx := context.Background()
	r := connectionstore.NewRunner(db.SQL)
	a, b := uuid.New(), uuid.New()
	for _, id := range []uuid.UUID{a, b} {
		_, err := db.SQL.ExecContext(ctx, `INSERT INTO users (id, email, display_name, role) VALUES ($1, $2, 'U', 'user')`, id, id.String()+"@example.com")
		require.NoError(t, err)
	}

	var attempts [2]atomic.Int64
	var firstLocked sync.WaitGroup
	firstLocked.Add(2)
	run := func(i int, first, second uuid.UUID) error {
		return r.InTx(ctx, func(s connection.Store, _ audit.Store) error {
			n := attempts[i].Add(1)
			if _, found, err := s.LockUser(ctx, first); err != nil || !found {
				return errors.Join(err, errors.New("first lock"))
			}
			if n == 1 {
				firstLocked.Done()
				firstLocked.Wait() // both hold one row: the next lock closes the cycle
			}
			if _, found, err := s.LockUser(ctx, second); err != nil || !found {
				return errors.Join(err, errors.New("second lock"))
			}
			return nil
		})
	}
	errs := make([]error, 2)
	together(
		func() { errs[0] = run(0, a, b) },
		func() { errs[1] = run(1, b, a) },
	)
	require.NoError(t, errs[0])
	require.NoError(t, errs[1])
	require.EqualValues(t, 3, attempts[0].Load()+attempts[1].Load(), "one of the two was killed and ran again")
}
