package database_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

const (
	migration092Up   = "migrations/000092_ticket_links_target_index.up.sql"
	migration092Down = "migrations/000092_ticket_links_target_index.down.sql"
)

// Migration 000092 indexes ticket_links by target, which ticket_links_unique
// (it leads with the source) does not serve. Down, up, verbatim, inside a
// transaction that is rolled back, on a database of its own for the reason
// TestMigration068_TicketsDoneAtIndex gives (#682).
func TestMigration092_TicketLinksTargetIndex(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	defer closeDB()
	ctx := context.Background()
	tx, err := db.SQL.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()

	exists := func() bool {
		var ok bool
		require.NoError(t, tx.QueryRowContext(ctx, `SELECT to_regclass('ticket_links_target_idx') IS NOT NULL`).Scan(&ok))
		return ok
	}
	require.True(t, exists(), "the migration has run in the test database")

	execMigrationFile(t, ctx, tx, migration092Down, nil)
	require.False(t, exists(), "down drops the index")
	execMigrationFile(t, ctx, tx, migration092Down, nil) // IF EXISTS: harmless on a database without it

	execMigrationFile(t, ctx, tx, migration092Up, nil)
	require.True(t, exists(), "up creates the index")
}
