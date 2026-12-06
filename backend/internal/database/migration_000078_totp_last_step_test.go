package database_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

const (
	migration078Up   = "migrations/000078_totp_last_step.up.sql"
	migration078Down = "migrations/000078_totp_last_step.down.sql"
)

// Migration 000078 adds users.totp_last_step (S-21): a nullable bigint with no
// default, so an existing account reads NULL (no code accepted yet). The down
// migration removes it, and the up migration can run again after it.
//
// Run in a database of its own, in a transaction that is rolled back.
func TestMigration078_TOTPLastStep(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	defer closeDB()
	ctx := context.Background()
	tx, err := db.SQL.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()

	column := func() (exists bool, dataType, nullable string) {
		t.Helper()
		err := tx.QueryRowContext(ctx, `
			SELECT true, data_type, is_nullable
			FROM information_schema.columns
			WHERE table_name = 'users' AND column_name = 'totp_last_step'`).Scan(&exists, &dataType, &nullable)
		if err != nil {
			return false, "", ""
		}
		return exists, dataType, nullable
	}

	exists, dataType, nullable := column()
	require.True(t, exists, "totp_last_step exists after the migration")
	require.Equal(t, "bigint", dataType)
	require.Equal(t, "YES", nullable, "nullable: an account with no accepted code holds NULL")

	userID := uuid.New()
	_, err = tx.ExecContext(ctx, `INSERT INTO users (id, email, display_name, role) VALUES ($1, 't@example.com', 'T', 'user')`, userID)
	require.NoError(t, err)
	var step *int64
	require.NoError(t, tx.QueryRowContext(ctx, `SELECT totp_last_step FROM users WHERE id = $1`, userID).Scan(&step))
	require.Nil(t, step, "a new account has no last step")

	execMigrationFile(t, ctx, tx, migration078Down, nil)
	exists, _, _ = column()
	require.False(t, exists, "the down migration removes the column")

	execMigrationFile(t, ctx, tx, migration078Down, nil) // IF EXISTS: a repeat is harmless
	execMigrationFile(t, ctx, tx, migration078Up, nil)
	exists, dataType, nullable = column()
	require.True(t, exists, "the up migration adds the column again")
	require.Equal(t, "bigint", dataType)
	require.Equal(t, "YES", nullable)
}
