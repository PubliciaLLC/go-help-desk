package database_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

// Migration 000089 down removes the column and its check, and up puts both back.
// On a database of its own: ALTER TABLE users locks the table.
func TestMigration089_DownThenUp(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	defer closeDB()
	ctx := context.Background()
	tx, err := db.SQL.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()

	count := func(query string) int {
		t.Helper()
		var n int
		require.NoError(t, tx.QueryRowContext(ctx, query).Scan(&n))
		return n
	}
	columns := func() int {
		return count(`SELECT count(*) FROM information_schema.columns
			WHERE table_schema = current_schema() AND table_name = 'users' AND column_name = 'domain_exempt'`)
	}
	checks := func() int {
		return count(`SELECT count(*) FROM pg_constraint
			WHERE conrelid = 'users'::regclass AND conname = 'users_domain_exempt_admin_only'`)
	}
	require.Equal(t, 1, columns(), "the migration has run in the test database")
	require.Equal(t, 1, checks())

	execMigrationFile(t, ctx, tx, "migrations/000089_admin_domain_exemption.down.sql", nil)
	require.Zero(t, columns(), "down drops the column")
	require.Zero(t, checks(), "and its check")

	execMigrationFile(t, ctx, tx, "migrations/000089_admin_domain_exemption.up.sql", nil)
	require.Equal(t, 1, columns())
	require.Equal(t, 1, checks())

	_, err = tx.ExecContext(ctx,
		`INSERT INTO users (id, email, display_name, role, domain_exempt) VALUES ($1, 'm89@example.com', 'm', 'staff', TRUE)`, uuid.New())
	require.ErrorContains(t, err, "users_domain_exempt_admin_only")
}
