package database_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

const (
	migration085Up   = "migrations/000085_custom_field_required_to_resolve.up.sql"
	migration085Down = "migrations/000085_custom_field_required_to_resolve.down.sql"
)

// Migration 000085 adds custom_field_assignments.required_to_resolve (#603, B3).
// Every place that exists stays what it was: nothing gates a resolve.
func TestMigration085_DefaultKeepsBehaviour(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	defer closeDB()
	ctx := context.Background()
	tx, err := db.SQL.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()

	var def string
	require.NoError(t, tx.QueryRowContext(ctx, `SELECT column_default || ' ' || is_nullable FROM information_schema.columns
		WHERE table_name = 'custom_field_assignments' AND column_name = 'required_to_resolve'`).Scan(&def))
	require.Equal(t, "false NO", def, "NOT NULL DEFAULT false")

	// An attachment written the way 1.2.0 and the 1.3.0 beta wrote it, without the column.
	var fieldID, catID string
	require.NoError(t, tx.QueryRowContext(ctx, `INSERT INTO custom_field_defs (name, field_type) VALUES ('Cause', 'text') RETURNING id`).Scan(&fieldID))
	require.NoError(t, tx.QueryRowContext(ctx, `INSERT INTO categories (name) VALUES ('Hardware') RETURNING id`).Scan(&catID))
	var gate bool
	require.NoError(t, tx.QueryRowContext(ctx, `INSERT INTO custom_field_assignments (field_def_id, scope_type, scope_id) VALUES ($1, 'category', $2) RETURNING required_to_resolve`,
		fieldID, catID).Scan(&gate))
	require.False(t, gate, "a place created without the flag does not gate a resolve")
}

// The down migration drops the column. Losing a gate lets a ticket be resolved
// without a value and shows nobody anything they could not read before, so it
// does not refuse, unlike 000083's. It must go down and up again cleanly.
func TestMigration085_DownDropsItAndUpRestoresIt(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	defer closeDB()
	ctx := context.Background()
	tx, err := db.SQL.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()

	var fieldID, catID string
	require.NoError(t, tx.QueryRowContext(ctx, `INSERT INTO custom_field_defs (name, field_type) VALUES ('Cause', 'text') RETURNING id`).Scan(&fieldID))
	require.NoError(t, tx.QueryRowContext(ctx, `INSERT INTO categories (name) VALUES ('Hardware') RETURNING id`).Scan(&catID))
	_, err = tx.ExecContext(ctx, `INSERT INTO custom_field_assignments (field_def_id, scope_type, scope_id, required_to_resolve) VALUES ($1, 'category', $2, true)`, fieldID, catID)
	require.NoError(t, err)

	execMigrationFile(t, ctx, tx, migration085Down, nil)
	var n int
	require.NoError(t, tx.QueryRowContext(ctx, `SELECT count(*) FROM information_schema.columns
		WHERE table_name = 'custom_field_assignments' AND column_name = 'required_to_resolve'`).Scan(&n))
	require.Zero(t, n)
	require.NoError(t, tx.QueryRowContext(ctx, `SELECT count(*) FROM custom_field_assignments`).Scan(&n))
	require.Equal(t, 1, n, "no place is lost")

	execMigrationFile(t, ctx, tx, migration085Up, nil)
	require.NoError(t, tx.QueryRowContext(ctx, `SELECT count(*) FROM custom_field_assignments WHERE NOT required_to_resolve`).Scan(&n))
	require.Equal(t, 1, n, "every place is back to the default")
}
