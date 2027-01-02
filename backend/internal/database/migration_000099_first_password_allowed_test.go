package database_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
	"github.com/stretchr/testify/require"
)

const (
	up099   = "migrations/000099_first_password_allowed.up.sql"
	down099 = "migrations/000099_first_password_allowed.down.sql"
)

// Migration 000099: users.first_password_allowed goes up, down and up again, is
// off for the accounts that already exist, and can only be on for an account
// with no password and no single sign-on link that is not a service account.
func TestMigration099_FirstPasswordAllowed(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	defer closeDB()
	ctx := context.Background()
	tx, err := db.SQL.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()

	execMigrationFile(t, ctx, tx, down099, nil)
	existing := uuid.New()
	seedLink(t, tx, existing, "", "")
	execMigrationFile(t, ctx, tx, up099, nil)
	execMigrationFile(t, ctx, tx, down099, nil)
	var columns int
	require.NoError(t, tx.QueryRow(`SELECT count(*) FROM information_schema.columns
		WHERE table_name = 'users' AND column_name = 'first_password_allowed'`).Scan(&columns))
	require.Zero(t, columns, "down drops the column")
	execMigrationFile(t, ctx, tx, up099, nil)

	var allowed bool
	require.NoError(t, tx.QueryRow(`SELECT first_password_allowed FROM users WHERE id = $1`, existing).Scan(&allowed))
	require.False(t, allowed, "no existing account is given the permission")

	_, err = tx.ExecContext(ctx, `UPDATE users SET first_password_allowed = true WHERE id = $1`, existing)
	require.NoError(t, err, "no password, no link, a person: allowed")
	_, err = tx.ExecContext(ctx, `UPDATE users SET first_password_allowed = false WHERE id = $1`, existing)
	require.NoError(t, err)

	for name, set := range map[string]string{
		"with a password":      "password_hash = 'x'",
		"with a SAML link":     "saml_subject = 's', saml_provider = 'p'",
		"with an OIDC link":    "oidc_subject = 'o', oidc_provider = 'p'",
		"as a service account": "service_account = true",
	} {
		t.Run(name, func(t *testing.T) {
			// A service account also needs a role other than admin; the seeded
			// one is a requester, so only this constraint can refuse.
			requireRefusedBy(t, ctx, tx, "users_first_password_allowed_check",
				`UPDATE users SET first_password_allowed = true, `+set+` WHERE id = $1`, existing)
		})
	}
}
