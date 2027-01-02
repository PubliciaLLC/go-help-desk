package database_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

const (
	migrationClientUsedUp   = "migrations/000074_oauth_clients_last_used.up.sql"
	migrationClientUsedDown = "migrations/000074_oauth_clients_last_used.down.sql"
)

// Migration 000074 (1.3.0 hardening) adds oauth_clients.last_used_at. Run here,
// verbatim, against a TEMP stand-in (see 000071's test for why): a client that
// existed before has never been seen using its secret, so the column is NULL,
// and the down migration removes it.
func TestMigration074_OAuthClientsLastUsed(t *testing.T) {
	db, closeDB := testutil.NewDB(t)
	defer closeDB()
	ctx := context.Background()
	tx, err := db.SQL.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()

	for _, stmt := range []string{
		`CREATE TEMP TABLE oauth_clients (id int, name text) ON COMMIT DROP`,
		`INSERT INTO oauth_clients VALUES (1, 'existing')`,
	} {
		_, err := tx.ExecContext(ctx, stmt)
		require.NoError(t, err)
	}
	filenode := func() uint32 {
		var n uint32
		require.NoError(t, tx.QueryRowContext(ctx, `SELECT pg_relation_filenode('pg_temp.oauth_clients'::regclass)`).Scan(&n))
		return n
	}
	before := filenode()

	execMigrationFile(t, ctx, tx, migrationClientUsedUp, nil)
	require.Equal(t, before, filenode(), "adding the column must not rewrite the table")
	var used *string
	require.NoError(t, tx.QueryRowContext(ctx, `SELECT last_used_at::text FROM oauth_clients WHERE id = 1`).Scan(&used))
	require.Nil(t, used, "a client that existed before has not been seen using its secret")
	_, err = tx.ExecContext(ctx, `UPDATE oauth_clients SET last_used_at = now() WHERE id = 1`)
	require.NoError(t, err)

	execMigrationFile(t, ctx, tx, migrationClientUsedDown, nil)
	var n int
	require.NoError(t, tx.QueryRowContext(ctx, `SELECT count(*) FROM information_schema.columns
		WHERE table_schema = (SELECT nspname FROM pg_namespace WHERE oid = pg_my_temp_schema())
		AND table_name = 'oauth_clients' AND column_name = 'last_used_at'`).Scan(&n))
	require.Zero(t, n, "the down migration removes the column")
}

// The migration also ran on this database when the schema was built.
func TestMigration074_RanOnTheRealSchema(t *testing.T) {
	db, closeDB := testutil.NewDB(t)
	defer closeDB()
	var n int
	require.NoError(t, db.SQL.QueryRow(`SELECT count(*) FROM information_schema.columns
		WHERE table_schema = 'public' AND table_name = 'oauth_clients' AND column_name = 'last_used_at'`).Scan(&n))
	require.Equal(t, 1, n)
}
