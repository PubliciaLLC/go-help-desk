package server_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/atrest"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
)

// harnessAtRestKey is the key the harness seals secrets under: the key its
// SESSION_SECRET derives, as main does.
func harnessAtRestKey(t *testing.T) *atrest.Key {
	t.Helper()
	k, err := atrest.DeriveKey("test-session-secret-32-bytes-long!")
	require.NoError(t, err)
	return k
}

// damageSecret makes a stored secret unreadable the way a damaged or foreign
// row would: an envelope under a key id that is not this server's.
func damageSecret(t *testing.T, h *harness, key string) {
	t.Helper()
	_, err := h.tx.ExecContext(context.Background(),
		`UPDATE settings SET value = $2::jsonb WHERE key = $1`, key,
		`"enc:v1:0000000000000000:AAAAAAAAAAAAAAAAAAAAAAAA"`)
	require.NoError(t, err)
}

// A secret the server cannot open is reported as not set, as the dump's
// "<key>_set" flag says, and not as a value.
func TestSettingsDump_UnreadableSecretIsNotSet(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	require.NoError(t, h.adminSvc.SetRaw(ctx, admin.KeyOIDCClientSecret, []byte(`"oidc-sekrit"`)))

	before := settingsDump(t, adminSession(t, h))
	require.JSONEq(t, `true`, string(before[admin.KeyOIDCClientSecret+"_set"]))

	damageSecret(t, h, admin.KeyOIDCClientSecret)

	got := settingsDump(t, adminSession(t, h))
	require.JSONEq(t, `false`, string(got[admin.KeyOIDCClientSecret+"_set"]))
	for k, v := range got {
		require.NotContains(t, string(v), "enc:v1:", "%s", k)
		require.NotContains(t, string(v), "oidc-sekrit", "%s", k)
	}
}

// OIDC with an unreadable client secret is not configured, and the client
// secret reads as empty, so sign-in does not start with a value it cannot use.
func TestOIDC_UnreadableSecretIsNotConfigured(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	require.NoError(t, h.adminSvc.SetRaw(ctx, admin.KeyOIDCIssuerURL, []byte(`"https://idp.example.test"`)))
	require.NoError(t, h.adminSvc.SetRaw(ctx, admin.KeyOIDCClientID, []byte(`"help-desk"`)))
	require.NoError(t, h.adminSvc.SetRaw(ctx, admin.KeyOIDCClientSecret, []byte(`"oidc-sekrit"`)))
	require.True(t, h.adminSvc.OIDCConfigured(ctx))

	damageSecret(t, h, admin.KeyOIDCClientSecret)

	require.False(t, h.adminSvc.OIDCConfigured(ctx))
	cfg := oidcSettings(t, h.adminSvc, ctx)
	require.Empty(t, cfg.ClientSecret)
	require.Equal(t, "help-desk", cfg.ClientID, "the readable settings still read")
}
