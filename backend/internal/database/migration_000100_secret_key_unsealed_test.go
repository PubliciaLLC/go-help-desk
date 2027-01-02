package database_test

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

// Migration 000100 lets the check row carry the unseal marker: no key and no
// canary. Up admits it and refuses a half-empty row. Down is a no-op, so the
// marker survives a rollback: a start during the down chain keeps waiting
// instead of sealing the plaintext again. The chain that goes past 000078 drops
// the table; the up then runs again cleanly.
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
	// tryAlone runs one insert in its own transaction and reports whether it was admitted.
	tryAlone := func(stmt string) bool {
		tx, err := db.SQL.BeginTx(ctx, nil)
		require.NoError(t, err)
		defer func() { _ = tx.Rollback() }()
		_, _ = tx.ExecContext(ctx, `DELETE FROM secret_key_check`)
		_, err = tx.ExecContext(ctx, stmt)
		return err == nil
	}
	require.True(t, tryAlone(marker), "up refused the unseal marker")
	require.True(t, tryAlone(keyed), "up refused a keyed row")
	require.False(t, tryAlone(noKey), "up admitted a row with a canary and no key")
	require.False(t, tryAlone(noCanry), "up admitted a keyed row with no canary")

	tx, err := db.SQL.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()
	_, err = tx.ExecContext(ctx, `DELETE FROM secret_key_check`)
	require.NoError(t, err)
	_, err = tx.ExecContext(ctx, marker)
	require.NoError(t, err)

	runMigration(t, tx, 100, "down")
	var n int
	require.NoError(t, tx.QueryRowContext(ctx, `SELECT count(*) FROM secret_key_check WHERE key_id = ''`).Scan(&n))
	require.Equal(t, 1, n, "down removed the unseal marker: a start would seal the plaintext again")
	require.False(t, savepointAdmits(t, tx, noKey), "down admitted a row with no key")
	require.False(t, savepointAdmits(t, tx, noCanry), "down admitted a keyed row with no canary")

	// Down, then up again: the up runs over the constraint the down kept.
	runMigration(t, tx, 100, "up")
	require.True(t, savepointAdmits(t, tx, marker), "up after down refused the marker")
	require.False(t, savepointAdmits(t, tx, noKey))
}

// TestMigration000100_RollbackChainKeepsTheMarker: the whole down chain past
// 000078 runs with the marker present. The marker is not deleted on the way, and
// the plaintext value stays plaintext. 000078 drops the table last, and the up
// chain runs again from there.
func TestMigration000100_RollbackChainKeepsTheMarker(t *testing.T) {
	ctx := context.Background()
	db, closeDB := testutil.NewIsolatedDB(t)
	defer closeDB()
	tx, err := db.SQL.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()

	_, err = tx.ExecContext(ctx, `DELETE FROM secret_key_check`)
	require.NoError(t, err)
	_, err = tx.ExecContext(ctx, `INSERT INTO secret_key_check (id, key_id, canary) VALUES (true, '', '')`)
	require.NoError(t, err)
	_, err = tx.ExecContext(ctx, `INSERT INTO settings (key, value) VALUES ('oidc_client_secret', '"client-secret"'::jsonb)
		ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value`)
	require.NoError(t, err)

	for v := 100; v >= 78; v-- {
		// 000086 has no down file: it is not reversible, and the rollback steps
		// never run it. Every other version runs its down here.
		if v == 86 {
			continue
		}
		runMigration(t, tx, v, "down")
	}
	var plain string
	require.NoError(t, tx.QueryRowContext(ctx, `SELECT value #>> '{}' FROM settings WHERE key = 'oidc_client_secret'`).Scan(&plain))
	require.Equal(t, "client-secret", plain, "the rollback chain changed a plaintext value")
	var exists bool
	require.NoError(t, tx.QueryRowContext(ctx, `SELECT to_regclass('secret_key_check') IS NOT NULL`).Scan(&exists))
	require.False(t, exists, "000078 down did not drop the check row table")

	for v := 78; v <= 100; v++ {
		if v == 86 {
			continue
		}
		runMigration(t, tx, v, "up")
	}
	var marked int
	require.NoError(t, tx.QueryRowContext(ctx, `SELECT count(*) FROM secret_key_check WHERE key_id = ''`).Scan(&marked))
	require.Equal(t, 0, marked, "a fresh up starts with no marker: the table is new")
}

// runMigration runs the up or down file of version v inside tx.
func runMigration(t *testing.T, tx *sql.Tx, v int, dir string) {
	t.Helper()
	matches, err := filepath.Glob(filepath.Join("migrations", fmt.Sprintf("%06d_*.%s.sql", v, dir)))
	require.NoError(t, err)
	require.Len(t, matches, 1, "migration %06d %s", v, dir)
	src, err := os.ReadFile(matches[0])
	require.NoError(t, err)
	_, err = tx.ExecContext(context.Background(), string(src))
	require.NoError(t, err, "migration %06d %s", v, dir)
}

// savepointAdmits reports whether stmt runs in tx. A refusal is made inside a
// savepoint, so the rest of tx still runs.
func savepointAdmits(t *testing.T, tx *sql.Tx, stmt string) bool {
	t.Helper()
	ctx := context.Background()
	_, err := tx.ExecContext(ctx, `SAVEPOINT admit`)
	require.NoError(t, err)
	_, err = tx.ExecContext(ctx, `DELETE FROM secret_key_check`)
	require.NoError(t, err)
	_, err = tx.ExecContext(ctx, stmt)
	_, rerr := tx.ExecContext(ctx, `ROLLBACK TO SAVEPOINT admit`)
	require.NoError(t, rerr)
	return err == nil
}
