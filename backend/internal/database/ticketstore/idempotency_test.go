package ticketstore_test

import (
	"context"
	"crypto/sha256"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/ticketstore"
	"github.com/publiciallc/go-help-desk/backend/internal/dbgen"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

// The Idempotency-Key claim against real Postgres: one row per (account, door,
// key), written with ON CONFLICT DO NOTHING so that a duplicate is a plain
// "false" and not an aborted transaction.

func claimFor(account uuid.UUID, scope, key string) ticket.IdempotencyClaim {
	return ticket.IdempotencyClaim{
		UserID:     account,
		RequestKey: ticket.RequestKey{Scope: scope, Key: key, Hash: sha256.Sum256([]byte(scope + key))},
	}
}

func TestClaimIdempotencyKey_ASecondClaimOfTheSameKeyIsRefused(t *testing.T) {
	db, closeDB := testutil.NewDB(t)
	defer closeDB()
	q, rollback := testutil.TxQueries(t, db)
	defer rollback()
	ctx := context.Background()
	ts := ticketstore.New(q)

	account, ticketID, replyID := uuid.New(), uuid.New(), uuid.New()
	c := claimFor(account, ticket.ScopeReply, "k-"+uuid.NewString())

	ok, err := ts.ClaimIdempotencyKey(ctx, c, ticketID, &replyID)
	require.NoError(t, err)
	require.True(t, ok)

	ok, err = ts.ClaimIdempotencyKey(ctx, c, uuid.New(), nil)
	require.NoError(t, err, "a duplicate is a plain false, not an error")
	require.False(t, ok)

	// The transaction was not aborted by the duplicate, and the row is the first's.
	rec, found, err := ts.GetIdempotencyKey(ctx, account, c.Scope, c.Key)
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, ticketID, rec.TicketID)
	require.Equal(t, &replyID, rec.ReplyID)
	require.Equal(t, c.Hash, rec.Hash)
}

func TestClaimIdempotencyKey_OtherAccountOrScopeIsIndependent(t *testing.T) {
	db, closeDB := testutil.NewDB(t)
	defer closeDB()
	q, rollback := testutil.TxQueries(t, db)
	defer rollback()
	ctx := context.Background()
	ts := ticketstore.New(q)

	key := "k-" + uuid.NewString()
	a, b := uuid.New(), uuid.New()
	for name, c := range map[string]ticket.IdempotencyClaim{
		"first":           claimFor(a, ticket.ScopeCreate, key),
		"another account": claimFor(b, ticket.ScopeCreate, key),
		"another door":    claimFor(a, ticket.ScopeMCPCreate, key),
	} {
		ok, err := ts.ClaimIdempotencyKey(ctx, c, uuid.New(), nil)
		require.NoError(t, err, name)
		require.True(t, ok, name)
	}

	_, found, err := ts.GetIdempotencyKey(ctx, a, ticket.ScopeReply, key)
	require.NoError(t, err)
	require.False(t, found, "a door that never claimed it has no row")
}

func TestClaimIdempotencyKey_ARolledBackClaimLeavesTheKeyFree(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	defer closeDB()
	ctx := context.Background()
	c := claimFor(uuid.New(), ticket.ScopeCreate, "k-1")

	tx, err := db.SQL.BeginTx(ctx, nil)
	require.NoError(t, err)
	ok, err := ticketstore.New(dbgen.New(tx)).ClaimIdempotencyKey(ctx, c, uuid.New(), nil)
	require.NoError(t, err)
	require.True(t, ok)
	require.NoError(t, tx.Rollback())

	ts := ticketstore.New(db.Queries)
	_, found, err := ts.GetIdempotencyKey(ctx, c.UserID, c.Scope, c.Key)
	require.NoError(t, err)
	require.False(t, found)
	ok, err = ts.ClaimIdempotencyKey(ctx, c, uuid.New(), nil)
	require.NoError(t, err)
	require.True(t, ok, "the key is free again")
}

// A claim of a key whose first claim is still in flight waits for that
// transaction to end (Postgres's own unique-index wait), then does nothing if it
// committed and takes the key if it rolled back. This is the whole of "a
// duplicate that arrives while the first runs waits for it, then replays".
// It needs a database of its own: the shared harness joins one transaction and
// cannot show two connections.
func TestClaimIdempotencyKey_WaitsForAnInFlightClaim(t *testing.T) {
	cases := []struct {
		name       string
		commit     bool
		wantClaim  bool
		wantTicket func(first, second uuid.UUID) uuid.UUID
	}{
		{"the first commits: the second is refused", true, false, func(first, _ uuid.UUID) uuid.UUID { return first }},
		{"the first rolls back: the second takes the key", false, true, func(_, second uuid.UUID) uuid.UUID { return second }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			db, closeDB := testutil.NewIsolatedDB(t)
			defer closeDB()
			ctx := context.Background()
			c := claimFor(uuid.New(), ticket.ScopeCreate, "k-1")
			first, second := uuid.New(), uuid.New()

			tx, err := db.SQL.BeginTx(ctx, nil)
			require.NoError(t, err)
			ok, err := ticketstore.New(dbgen.New(tx)).ClaimIdempotencyKey(ctx, c, first, nil)
			require.NoError(t, err)
			require.True(t, ok)

			type result struct {
				ok  bool
				err error
			}
			done := make(chan result, 1)
			go func() {
				ok, err := ticketstore.New(db.Queries).ClaimIdempotencyKey(ctx, c, second, nil)
				done <- result{ok, err}
			}()

			select {
			case r := <-done:
				t.Fatalf("the second claim did not wait for the first transaction: %+v", r)
			case <-time.After(300 * time.Millisecond):
			}

			if tc.commit {
				require.NoError(t, tx.Commit())
			} else {
				require.NoError(t, tx.Rollback())
			}
			select {
			case r := <-done:
				require.NoError(t, r.err)
				require.Equal(t, tc.wantClaim, r.ok)
			case <-time.After(5 * time.Second):
				t.Fatal("the second claim never finished")
			}

			rec, found, err := ticketstore.New(db.Queries).GetIdempotencyKey(ctx, c.UserID, c.Scope, c.Key)
			require.NoError(t, err)
			require.True(t, found)
			require.Equal(t, tc.wantTicket(first, second), rec.TicketID)
		})
	}
}

// The sweep removes what is older than the cutoff and nothing else, in batches
// (more rows than one batch holds here), and a key younger than the cutoff is
// still there afterwards.
func TestDeleteExpiredIdempotencyKeys_DeletesOnlyOlderThanTheCutoffInBatches(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	defer closeDB()
	ctx := context.Background()
	ts := ticketstore.New(db.Queries)

	const old = ticketstore.IdempotencySweepBatch*2 + 3
	_, err := db.SQL.ExecContext(ctx, `
		INSERT INTO idempotency_keys (user_id, scope, key, request_hash, ticket_id, created_at)
		SELECT gen_random_uuid(), 'tickets.create', 'old-' || g, decode(repeat('00', 32), 'hex'), gen_random_uuid(),
		       now() - interval '25 hours'
		FROM generate_series(1, $1) g`, old)
	require.NoError(t, err)
	_, err = db.SQL.ExecContext(ctx, `
		INSERT INTO idempotency_keys (user_id, scope, key, request_hash, ticket_id, created_at)
		SELECT gen_random_uuid(), 'tickets.create', 'new-' || g, decode(repeat('00', 32), 'hex'), gen_random_uuid(),
		       now() - interval '23 hours'
		FROM generate_series(1, 2) g`)
	require.NoError(t, err)

	n, err := ts.DeleteExpiredIdempotencyKeys(ctx, time.Now().Add(-24*time.Hour))
	require.NoError(t, err)
	require.EqualValues(t, old, n)

	var left int
	require.NoError(t, db.SQL.QueryRowContext(ctx, `SELECT count(*) FROM idempotency_keys`).Scan(&left))
	require.Equal(t, 2, left, "only the younger ones remain")

	n, err = ts.DeleteExpiredIdempotencyKeys(ctx, time.Now().Add(-24*time.Hour))
	require.NoError(t, err)
	require.Zero(t, n)
}
