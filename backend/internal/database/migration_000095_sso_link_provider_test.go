package database_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"testing"

	"github.com/google/uuid"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
	"github.com/stretchr/testify/require"
)

// Migration 000095 gives every existing link the provider configured now, and the
// name it gives a SAML link is the one the server looks for when it loads that
// metadata (user.SAMLMetadataSource).
func TestMigration095_ExistingLinksBelongToTheConfiguredProvider(t *testing.T) {
	const (
		up   = "migrations/000095_sso_link_provider.up.sql"
		down = "migrations/000095_sso_link_provider.down.sql"
		xml  = "<EntityDescriptor entityID=\"https://idp.test\">\n\t<é/></EntityDescriptor>"
		url  = "https://idp.test/metadata"
	)
	for _, tc := range []struct {
		name               string
		settings           map[string]string
		wantSAML, wantOIDC string
	}{
		{"URL and issuer", map[string]string{"saml_metadata_url": url, "saml_metadata_xml": "", "oidc_issuer_url": testIDP}, user.SAMLMetadataSource(url, ""), testIDP},
		{"pasted XML", map[string]string{"saml_metadata_url": "", "saml_metadata_xml": xml}, user.SAMLMetadataSource("", xml), "unrecorded"},
		{"nothing configured", map[string]string{"saml_metadata_url": "", "oidc_issuer_url": ""}, "unrecorded", "unrecorded"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, closeDB := testutil.NewIsolatedDB(t)
			defer closeDB()
			ctx := context.Background()
			tx, err := db.SQL.BeginTx(ctx, nil)
			require.NoError(t, err)
			defer func() { _ = tx.Rollback() }()
			execMigrationFile(t, ctx, tx, down096, nil)
			execMigrationFile(t, ctx, tx, down, nil)
			_, err = tx.ExecContext(ctx, `DELETE FROM settings WHERE key IN ('saml_metadata_url', 'saml_metadata_xml', 'oidc_issuer_url')`)
			require.NoError(t, err)
			for k, v := range tc.settings {
				raw, err := json.Marshal(v)
				require.NoError(t, err)
				_, err = tx.ExecContext(ctx, `INSERT INTO settings (key, value) VALUES ($1, $2::jsonb)`, k, string(raw))
				require.NoError(t, err)
			}
			linked, local := uuid.New(), uuid.New()
			seedLink(t, tx, linked, "s", "o")
			seedLink(t, tx, local, "", "")

			execMigrationFile(t, ctx, tx, up, nil)

			saml, oidc := providersOf(t, tx, linked)
			require.Equal(t, tc.wantSAML, saml)
			require.Equal(t, tc.wantOIDC, oidc)
			saml, oidc = providersOf(t, tx, local)
			require.Empty(t, saml+oidc, "an account with no link has no provider")
		})
	}
}

// One subject at two providers is two people; the older schema has room for one,
// so going back keeps the link changed last instead of failing.
func TestMigration095_DownWithOneSubjectAtTwoProviders(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	defer closeDB()
	ctx := context.Background()
	tx, err := db.SQL.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()
	execMigrationFile(t, ctx, tx, down096, nil)
	older, newer := uuid.New(), uuid.New()
	for i, id := range []uuid.UUID{older, newer} {
		seedLink(t, tx, id, "", "")
		_, err := tx.ExecContext(ctx, `UPDATE users SET saml_provider = $2, saml_subject = 's', oidc_provider = $2, oidc_subject = 'o',
			updated_at = now() + make_interval(days => $3) WHERE id = $1`, id, id.String(), i)
		require.NoError(t, err, "one subject at two providers is allowed")
	}
	execMigrationFile(t, ctx, tx, "migrations/000095_sso_link_provider.down.sql", nil)
	for id, want := range map[uuid.UUID]string{older: "", newer: "so"} {
		var got string
		require.NoError(t, tx.QueryRowContext(ctx, `SELECT saml_subject || oidc_subject FROM users WHERE id = $1`, id).Scan(&got))
		require.Equal(t, want, got)
	}
}

func seedLink(t *testing.T, tx *sql.Tx, id uuid.UUID, saml, oidc string) {
	t.Helper()
	_, err := tx.Exec(`INSERT INTO users (id, email, display_name, role, saml_subject, oidc_subject)
		VALUES ($1, $2, 'N', 'user', $3, $4)`, id, id.String()+"@test.local", saml, oidc)
	require.NoError(t, err)
}

func providersOf(t *testing.T, tx *sql.Tx, id uuid.UUID) (saml, oidc string) {
	t.Helper()
	require.NoError(t, tx.QueryRow(`SELECT saml_provider, oidc_provider FROM users WHERE id = $1`, id).Scan(&saml, &oidc))
	return saml, oidc
}
