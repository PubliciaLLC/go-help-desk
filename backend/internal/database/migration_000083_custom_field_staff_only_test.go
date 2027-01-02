package database_test

import (
	"context"
	"os"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

const (
	migration083Up   = "migrations/000083_custom_field_staff_only.up.sql"
	migration083Down = "migrations/000083_custom_field_staff_only.down.sql"
)

// Migration 000083 adds custom_field_defs.staff_only (#603, B1). Every field
// that exists stays what it was: readable by its requester.
func TestMigration083_DefaultKeepsBehaviour(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	defer closeDB()
	ctx := context.Background()
	tx, err := db.SQL.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()

	var def string
	require.NoError(t, tx.QueryRowContext(ctx, `SELECT column_default || ' ' || is_nullable FROM information_schema.columns
		WHERE table_name = 'custom_field_defs' AND column_name = 'staff_only'`).Scan(&def))
	require.Equal(t, "false NO", def, "NOT NULL DEFAULT false")

	// A row written the way 1.2.0 and the 1.3.0 beta wrote it, without the column.
	var staffOnly bool
	require.NoError(t, tx.QueryRowContext(ctx, `INSERT INTO custom_field_defs (name, field_type) VALUES ('Serial', 'text') RETURNING staff_only`).Scan(&staffOnly))
	require.False(t, staffOnly, "a field created without the flag is for the requester and staff")
}

// The down migration drops the column, which would show every staff-only value
// to the requester of the older release. It refuses while any field is staff
// only, and says what to do.
func TestMigration083_DownRefusesWithStaffOnly(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	defer closeDB()
	ctx := context.Background()
	tx, err := db.SQL.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()

	_, err = tx.ExecContext(ctx, `INSERT INTO custom_field_defs (name, field_type, staff_only) VALUES ('Root cause', 'text', true), ('Serial', 'text', false)`)
	require.NoError(t, err)

	// The down file is one string, as golang-migrate runs it. Its RAISE aborts
	// the transaction, so it runs inside a savepoint that is rolled back.
	b, err := os.ReadFile(migration083Down)
	require.NoError(t, err)
	_, err = tx.ExecContext(ctx, `SAVEPOINT down`)
	require.NoError(t, err)
	_, err = tx.ExecContext(ctx, string(b))
	require.Error(t, err)
	require.Contains(t, err.Error(), "staff only", "the refusal says why")
	require.Contains(t, err.Error(), "Custom Fields", "and where to clear it")
	// No field here holds a value, and it still refuses: deleting values is not
	// a way out, so the message must not offer it as one. The order it names is
	// the only one that works: delete first (if they must stay hidden), then clear.
	require.Contains(t, err.Error(), "then clear Who sees it", "the way out is clearing the flag, after any deletion")
	require.NotContains(t, err.Error(), "or delete their values", "deleting values alone is not accepted")
	_, err = tx.ExecContext(ctx, `ROLLBACK TO SAVEPOINT down`)
	require.NoError(t, err)

	var n int
	require.NoError(t, tx.QueryRowContext(ctx, `SELECT count(*) FROM information_schema.columns
		WHERE table_name = 'custom_field_defs' AND column_name = 'staff_only'`).Scan(&n))
	require.Equal(t, 1, n, "the refusal dropped nothing")

	t.Run("once no field is staff only it goes down, and up again", func(t *testing.T) {
		_, err := tx.ExecContext(ctx, `UPDATE custom_field_defs SET staff_only = false`)
		require.NoError(t, err)
		execMigrationFile(t, ctx, tx, migration083Down, nil)
		require.NoError(t, tx.QueryRowContext(ctx, `SELECT count(*) FROM information_schema.columns
			WHERE table_name = 'custom_field_defs' AND column_name = 'staff_only'`).Scan(&n))
		require.Zero(t, n)
		execMigrationFile(t, ctx, tx, migration083Up, nil)
		require.NoError(t, tx.QueryRowContext(ctx, `SELECT count(*) FROM custom_field_defs WHERE NOT staff_only`).Scan(&n))
		require.Equal(t, 2, n, "every field is back to the default")
	})
}
