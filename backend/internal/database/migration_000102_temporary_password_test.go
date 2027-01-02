package database_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
	"github.com/stretchr/testify/require"
)

const (
	up102   = "migrations/000102_temporary_password.up.sql"
	down102 = "migrations/000102_temporary_password.down.sql"
)

// Migration 000102: users.temporary_password_expires_at goes up, down and up
// again, is NULL for the accounts that already exist, and can only be set beside
// a password that must be changed.
func TestMigration102_TemporaryPassword(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	defer closeDB()
	ctx := context.Background()
	tx, err := db.SQL.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()

	execMigrationFile(t, ctx, tx, down102, nil)
	existing := uuid.New()
	seedLink(t, tx, existing, "", "")
	execMigrationFile(t, ctx, tx, up102, nil)
	execMigrationFile(t, ctx, tx, down102, nil)
	var columns int
	require.NoError(t, tx.QueryRow(`SELECT count(*) FROM information_schema.columns
		WHERE table_name = 'users' AND column_name = 'temporary_password_expires_at'`).Scan(&columns))
	require.Zero(t, columns, "down drops the column")
	execMigrationFile(t, ctx, tx, up102, nil)

	var unset bool
	require.NoError(t, tx.QueryRow(`SELECT temporary_password_expires_at IS NULL FROM users WHERE id = $1`, existing).Scan(&unset))
	require.True(t, unset)

	for name, set := range map[string]string{
		"with no password":                 "password_hash = '', must_change_password = true",
		"with a password that may be kept": "password_hash = 'x', must_change_password = false",
	} {
		t.Run(name, func(t *testing.T) {
			requireRefusedBy(t, ctx, tx, "users_temporary_password_check",
				`UPDATE users SET temporary_password_expires_at = now(), `+set+` WHERE id = $1`, existing)
		})
	}
	_, err = tx.ExecContext(ctx, `UPDATE users SET temporary_password_expires_at = now(), password_hash = 'x', must_change_password = true WHERE id = $1`, existing)
	require.NoError(t, err)
}
