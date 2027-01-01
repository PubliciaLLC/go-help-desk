package database_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

const (
	migration096Up   = "migrations/000096_smtp_stale_rows.up.sql"
	migration096Down = "migrations/000096_smtp_stale_rows.down.sql"
)

// Migration 000096 removes the seven smtp_* rows that v1.2.0's generic settings
// write could store (#872). Those rows were never read by any release, and the
// outgoing-mail reader now reads them: a stored smtp_enabled=false would switch
// an environment install off, a string port would fail every send, and an
// unvalidated smtp_host would become the sending server. The test seeds those
// rows, with a row the migration must not touch, and runs the up file twice.
func TestMigration096_SMTPStaleRowsRemoved(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	defer closeDB()
	ctx := context.Background()
	tx, err := db.SQL.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()

	count := func(pattern string) int {
		var n int
		require.NoError(t, tx.QueryRowContext(ctx, `SELECT count(*) FROM settings WHERE key LIKE $1`, pattern).Scan(&n))
		return n
	}
	for _, kv := range [][2]string{
		{"smtp_host", `"stale.example.com"`},
		{"smtp_port", `"587"`},
		{"smtp_user", `"u"`},
		{"smtp_from", `"h@example.com"`},
		{"smtp_security", `"none"`},
		{"smtp_password", `"stale"`},
		{"smtp_enabled", `false`},
		{"m096_keep_me", `"kept"`},
	} {
		_, err := tx.ExecContext(ctx, `INSERT INTO settings (key, value) VALUES ($1, $2::jsonb)
			ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value`, kv[0], kv[1])
		require.NoError(t, err, kv[0])
	}
	require.Equal(t, 7, count("smtp\\_%"), "the stale rows are seeded")

	execMigrationFile(t, ctx, tx, migration096Up, nil)
	require.Zero(t, count("smtp\\_%"), "the seven rows are gone")
	var kept int
	require.NoError(t, tx.QueryRowContext(ctx, `SELECT count(*) FROM settings WHERE key = 'm096_keep_me'`).Scan(&kept))
	require.Equal(t, 1, kept, "no other row is touched")

	execMigrationFile(t, ctx, tx, migration096Up, nil)
	require.Zero(t, count("smtp\\_%"), "running it again changes nothing")

	execMigrationFile(t, ctx, tx, migration096Down, nil)
	require.Zero(t, count("smtp\\_%"), "down is a no-op: the rows cannot be restored")
}
