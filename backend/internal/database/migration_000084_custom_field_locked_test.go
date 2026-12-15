package database_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

const (
	migration084Up   = "migrations/000084_custom_field_locked.up.sql"
	migration084Down = "migrations/000084_custom_field_locked.down.sql"
)

// Migration 000084 adds custom_field_defs.locked_once_resolved (#603, B2). Every
// field that exists stays what it was: editable by staff at any time.
func TestMigration084_DefaultKeepsBehaviour(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	defer closeDB()
	ctx := context.Background()
	tx, err := db.SQL.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()

	var def string
	require.NoError(t, tx.QueryRowContext(ctx, `SELECT column_default || ' ' || is_nullable FROM information_schema.columns
		WHERE table_name = 'custom_field_defs' AND column_name = 'locked_once_resolved'`).Scan(&def))
	require.Equal(t, "false NO", def, "NOT NULL DEFAULT false")

	// A row written the way 1.2.0 and the 1.3.0 beta wrote it, without the column.
	var locked bool
	require.NoError(t, tx.QueryRowContext(ctx, `INSERT INTO custom_field_defs (name, field_type) VALUES ('Serial', 'text') RETURNING locked_once_resolved`).Scan(&locked))
	require.False(t, locked, "a field created without the flag is not locked")
}

// The down migration drops the column. Losing a lock shows nobody anything they
// could not read before (a lock only narrows who may change a value), so it does
// not refuse, unlike 000083's. It must go down and up again cleanly.
func TestMigration084_DownDropsItAndUpRestoresIt(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	defer closeDB()
	ctx := context.Background()
	tx, err := db.SQL.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()

	_, err = tx.ExecContext(ctx, `INSERT INTO custom_field_defs (name, field_type, locked_once_resolved) VALUES ('Serial', 'text', true), ('Cause', 'text', false)`)
	require.NoError(t, err)

	execMigrationFile(t, ctx, tx, migration084Down, nil)
	var n int
	require.NoError(t, tx.QueryRowContext(ctx, `SELECT count(*) FROM information_schema.columns
		WHERE table_name = 'custom_field_defs' AND column_name = 'locked_once_resolved'`).Scan(&n))
	require.Zero(t, n)
	require.NoError(t, tx.QueryRowContext(ctx, `SELECT count(*) FROM custom_field_defs`).Scan(&n))
	require.Equal(t, 2, n, "no field is lost")

	execMigrationFile(t, ctx, tx, migration084Up, nil)
	require.NoError(t, tx.QueryRowContext(ctx, `SELECT count(*) FROM custom_field_defs WHERE NOT locked_once_resolved`).Scan(&n))
	require.Equal(t, 2, n, "every field is back to the default")
}
