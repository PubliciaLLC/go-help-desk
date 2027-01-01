package database_test

import (
	"context"
	"database/sql"
	"testing"

	"github.com/google/uuid"
	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
	"github.com/stretchr/testify/require"
)

const (
	up096   = "migrations/000096_sso_link_needs_provider.up.sql"
	down096 = "migrations/000096_sso_link_needs_provider.down.sql"
)

// Migration 000096: a link without a provider is named, even where the name is
// already taken for that subject, and from then on the database refuses one.
func TestMigration096_ALinkAlwaysHasAProvider(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	defer closeDB()
	ctx := context.Background()
	tx, err := db.SQL.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()
	execMigrationFile(t, ctx, tx, down096, nil)

	bare, placed, clash, local := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	seedLink(t, tx, bare, "a", "b")
	seedLink(t, tx, placed, "", "")
	_, err = tx.ExecContext(ctx, `UPDATE users SET saml_provider = 'unrecorded', saml_subject = 'c',
		oidc_provider = 'unrecorded', oidc_subject = 'd' WHERE id = $1`, placed)
	require.NoError(t, err)
	seedLink(t, tx, clash, "c", "d")
	seedLink(t, tx, local, "", "")

	execMigrationFile(t, ctx, tx, up096, nil)

	saml, oidc := providersOf(t, tx, bare)
	require.Equal(t, []string{"unrecorded", "unrecorded"}, []string{saml, oidc})
	saml, oidc = providersOf(t, tx, clash)
	require.Equal(t, []string{"unrecorded:" + clash.String(), "unrecorded:" + clash.String()}, []string{saml, oidc})
	saml, oidc = providersOf(t, tx, local)
	require.Empty(t, saml+oidc, "an account with no link needs no provider")

	for constraint, set := range map[string]string{
		"users_saml_subject_has_provider": "saml_subject = 's'",
		"users_oidc_subject_has_provider": "oidc_subject = 's'",
	} {
		requireRefusedBy(t, ctx, tx, constraint, `UPDATE users SET `+set+` WHERE id = $1`, local)
	}
}

// requireRefusedBy runs a write inside a savepoint and requires that constraint refused it.
func requireRefusedBy(t *testing.T, ctx context.Context, tx *sql.Tx, constraint, query string, args ...any) {
	t.Helper()
	_, err := tx.ExecContext(ctx, `SAVEPOINT refused`)
	require.NoError(t, err)
	_, err = tx.ExecContext(ctx, query, args...)
	require.ErrorContains(t, err, constraint)
	_, err = tx.ExecContext(ctx, `ROLLBACK TO SAVEPOINT refused`)
	require.NoError(t, err)
}
