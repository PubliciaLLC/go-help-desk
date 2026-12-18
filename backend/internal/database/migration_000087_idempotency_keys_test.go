package database_test

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

const (
	migration087Up   = "migrations/000087_idempotency_keys.up.sql"
	migration087Down = "migrations/000087_idempotency_keys.down.sql"
)

// Migration 000087 adds the Idempotency-Key table. Down then up, verbatim, in a
// transaction that is rolled back, on a database of its own (the down's DROP
// TABLE takes a lock on the table; see 000063's test for why that is not run on
// the shared database).
//
//   - down drops the table, up brings it back empty;
//   - a key is stored once per account and door, and the same key under another
//     account or door is another row;
//   - a key is 1 to 128 characters and a hash is 32 bytes;
//   - there are no foreign keys: a key insert must not lock an account row (the
//     last-administrator guards lock every administrator), and the key is
//     written before the ticket row exists;
//   - the sweep's index on created_at exists.
func TestMigration087_IdempotencyKeys(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	defer closeDB()
	ctx := context.Background()
	tx, err := db.SQL.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()

	exists := func() bool {
		var ok bool
		require.NoError(t, tx.QueryRowContext(ctx, `SELECT to_regclass('idempotency_keys') IS NOT NULL`).Scan(&ok))
		return ok
	}
	require.True(t, exists(), "the migration has run in the test database")

	execMigrationFile(t, ctx, tx, migration087Down, nil)
	require.False(t, exists(), "down drops the table")
	execMigrationFile(t, ctx, tx, migration087Up, nil)
	require.True(t, exists())

	var n int
	require.NoError(t, tx.QueryRowContext(ctx, `SELECT count(*) FROM idempotency_keys`).Scan(&n))
	require.Zero(t, n, "starts empty")

	var fks int
	require.NoError(t, tx.QueryRowContext(ctx,
		`SELECT count(*) FROM pg_constraint WHERE conrelid = 'idempotency_keys'::regclass AND contype = 'f'`).Scan(&fks))
	require.Zero(t, fks, "no foreign keys")

	var idx bool
	require.NoError(t, tx.QueryRowContext(ctx,
		`SELECT to_regclass('idempotency_keys_created_at') IS NOT NULL`).Scan(&idx))
	require.True(t, idx, "the sweep deletes by created_at and needs the index")

	const insert = `INSERT INTO idempotency_keys (user_id, scope, key, request_hash, ticket_id)
		VALUES ($1, $2, $3, decode(repeat('00', $4), 'hex'), gen_random_uuid())`
	var user = "00000000-0000-0000-0000-000000000001"
	_, err = tx.ExecContext(ctx, insert, user, "tickets.create", "k", 32)
	require.NoError(t, err)

	attempt := func(name, user, scope, key string, hashBytes int) {
		t.Helper()
		_, err := tx.ExecContext(ctx, `SAVEPOINT s`)
		require.NoError(t, err)
		_, err = tx.ExecContext(ctx, insert, user, scope, key, hashBytes)
		require.Error(t, err, name)
		_, err = tx.ExecContext(ctx, `ROLLBACK TO SAVEPOINT s`)
		require.NoError(t, err)
	}
	attempt("the same account, door and key twice", user, "tickets.create", "k", 32)
	attempt("an empty key", user, "tickets.create", "", 32)
	attempt("a 129 character key", user, "tickets.create", strings.Repeat("k", 129), 32)
	attempt("a short hash", user, "tickets.create", "k2", 31)

	for name, args := range map[string][3]string{
		"another account": {"00000000-0000-0000-0000-000000000002", "tickets.create", "k"},
		"another door":    {user, "mcp.create_ticket", "k"},
	} {
		_, err = tx.ExecContext(ctx, insert, args[0], args[1], args[2], 32)
		require.NoError(t, err, name)
	}
	_, err = tx.ExecContext(ctx, insert, user, "tickets.reply", strings.Repeat("k", 128), 32)
	require.NoError(t, err, "128 characters is allowed")
}
