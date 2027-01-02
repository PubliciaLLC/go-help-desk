package database_test

import (
	"context"
	"os"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

// Migration 000100 lets the check row carry the unseal marker: no key and no
// canary. Up admits it and refuses a half-empty row; down takes it away and
// restores the constraints that only a named key satisfies. Both run inside a
// transaction that is rolled back, so the database is left as it was.
func TestMigration000100_UnsealMarker(t *testing.T) {
	ctx := context.Background()
	db, closeDB := testutil.NewIsolatedDB(t)
	defer closeDB()

	const (
		marker  = `INSERT INTO secret_key_check (id, key_id, canary) VALUES (true, '', '')`
		keyed   = `INSERT INTO secret_key_check (id, key_id, canary) VALUES (true, '0123456789abcdef', 'enc:v1:x')`
		noKey   = `INSERT INTO secret_key_check (id, key_id, canary) VALUES (true, '', 'enc:v1:x')`
		noCanry = `INSERT INTO secret_key_check (id, key_id, canary) VALUES (true, '0123456789abcdef', '')`
	)
	// try runs one insert in its own transaction and reports whether it was admitted.
	try := func(stmt string) bool {
		tx, err := db.SQL.BeginTx(ctx, nil)
		require.NoError(t, err)
		defer func() { _ = tx.Rollback() }()
		_, _ = tx.ExecContext(ctx, `DELETE FROM secret_key_check`)
		_, err = tx.ExecContext(ctx, stmt)
		return err == nil
	}

	require.True(t, try(marker), "up refused the unseal marker")
	require.True(t, try(keyed), "up refused a keyed row")
	require.False(t, try(noKey), "up admitted a row with a canary and no key")
	require.False(t, try(noCanry), "up admitted a keyed row with no canary")

	down, err := os.ReadFile("migrations/000100_secret_key_unsealed.down.sql")
	require.NoError(t, err)
	tx, err := db.SQL.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()
	_, err = tx.ExecContext(ctx, `DELETE FROM secret_key_check`)
	require.NoError(t, err)
	_, err = tx.ExecContext(ctx, marker)
	require.NoError(t, err)
	_, err = tx.ExecContext(ctx, string(down))
	require.NoError(t, err, "down did not run with a marker row present")

	var n int
	require.NoError(t, tx.QueryRowContext(ctx, `SELECT count(*) FROM secret_key_check WHERE key_id = ''`).Scan(&n))
	require.Equal(t, 0, n, "down kept the unseal marker")
	// Each refusal is made inside a savepoint, so the next statement still runs.
	refused := func(stmt string) bool {
		_, err := tx.ExecContext(ctx, `SAVEPOINT refusal`)
		require.NoError(t, err)
		_, err = tx.ExecContext(ctx, stmt)
		_, rerr := tx.ExecContext(ctx, `ROLLBACK TO SAVEPOINT refusal`)
		require.NoError(t, rerr)
		return err != nil
	}
	require.True(t, refused(noKey), "down admitted a row with no key")
	require.True(t, refused(noCanry), "down admitted a keyed row with no canary")
}
