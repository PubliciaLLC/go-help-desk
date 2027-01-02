package atreststore

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

// The key that sealed the database is lost: the check row and the secrets are
// under lost, and the operator adopts current.
func TestAdopt_DiscardsOnlyUnreadable(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	defer closeDB()
	ctx := context.Background()
	lost, current := mustKey(t, secretA), mustKey(t, secretB)
	_, err := Open(ctx, db.SQL, lost)
	require.NoError(t, err)

	// Unreadable under current: sealed under lost.
	seedSealedNamed(t, db, lost, "oidc_client_secret", "client-secret")
	seedSealedNamed(t, db, lost, "attachment_reputation_virustotal_key", "vt-key")
	seedRawSetting(t, db, "attachment_reputation_virustotal_enabled", "true")
	hookLost, userLost := uuid.New(), uuid.New()
	sealedHook, err := lost.Seal("webhook_configs.secret/"+hookLost.String(), "lost-signing-secret")
	require.NoError(t, err)
	insertWebhookSecret(t, db, hookLost, sealedHook)
	sealedTOTP, err := lost.Seal("users.mfa_secret/"+userLost.String(), "JBSWY3DPEHPK3PXP")
	require.NoError(t, err)
	insertSealedTOTP(t, db, userLost, sealedTOTP, "JBSWY3DPEHPK3PXP")

	// Readable under current: must be left alone.
	seedSealedNamed(t, db, current, "saml_key_pem", "key-pem")
	hookNow, userNow := uuid.New(), uuid.New()
	sealedHookNow, err := current.Seal("webhook_configs.secret/"+hookNow.String(), "current-signing-secret")
	require.NoError(t, err)
	insertWebhookSecret(t, db, hookNow, sealedHookNow)
	sealedTOTPNow, err := current.Seal("users.mfa_secret/"+userNow.String(), "KRSXG5CTMVRXEZLU")
	require.NoError(t, err)
	insertSealedTOTP(t, db, userNow, sealedTOTPNow, "KRSXG5CTMVRXEZLU")
	seedPlainSetting(t, db, "site_name", "Acme Desk")
	samlBefore := storedSetting(t, db, "saml_key_pem")

	rep, err := Adopt(ctx, db.SQL, current, true)
	require.NoError(t, err)
	require.True(t, rep.Applied)
	require.ElementsMatch(t, []string{
		"settings/oidc_client_secret",
		"settings/attachment_reputation_virustotal_key",
		"webhook_configs.secret/" + hookLost.String(),
		"users.mfa_secret/" + userLost.String(),
	}, rep.Discarded)
	require.Equal(t, 0, rep.Sealed)

	require.Equal(t, "", storedSetting(t, db, "oidc_client_secret"), "cleared")
	require.Equal(t, "", storedSetting(t, db, "attachment_reputation_virustotal_key"), "cleared")
	// A provider with no key is switched off, so it is never "enabled with no key".
	var vtEnabled string
	require.NoError(t, db.SQL.QueryRow(`SELECT value::text FROM settings WHERE key = 'attachment_reputation_virustotal_enabled'`).Scan(&vtEnabled))
	require.Equal(t, "false", vtEnabled)

	enabled, secret := webhookRow(t, db, hookLost)
	require.False(t, enabled, "a hook whose secret is lost is disabled")
	require.Equal(t, "", secret, "and never sent unsigned")
	enabledNow, secretNow := webhookRow(t, db, hookNow)
	require.True(t, enabledNow)
	require.Equal(t, sealedHookNow, secretNow)

	mfa, fp := storedTOTPSecret(t, db, userLost)
	require.Equal(t, "", mfa)
	require.Equal(t, "", fp, "the fingerprint is cleared with the secret")
	var mfaEnabled bool
	require.NoError(t, db.SQL.QueryRow(`SELECT mfa_enabled FROM users WHERE id = $1`, userLost).Scan(&mfaEnabled))
	require.False(t, mfaEnabled)
	mfaNow, _ := storedTOTPSecret(t, db, userNow)
	require.Equal(t, sealedTOTPNow, mfaNow)

	require.Equal(t, samlBefore, storedSetting(t, db, "saml_key_pem"), "readable secrets are not touched")
	require.Equal(t, "Acme Desk", storedSetting(t, db, "site_name"))

	_, err = Open(ctx, db.SQL, current)
	require.NoError(t, err, "after adoption the current key starts the server cleanly")
}

func TestAdopt_RefusesWhenKeyAlreadyOpens(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	defer closeDB()
	ctx := context.Background()
	key := mustKey(t, secretA)
	_, err := Open(ctx, db.SQL, key)
	require.NoError(t, err)
	seedSealedSetting(t, db, key, "client-secret")
	before := storedSecrets(t, db)

	_, err = Adopt(ctx, db.SQL, key, true)
	require.ErrorIs(t, err, ErrNothingToAdopt)
	require.Equal(t, before, storedSecrets(t, db))
}

func TestAdopt_WithoutConfirmListsAndChangesNothing(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	defer closeDB()
	ctx := context.Background()
	lost, current := mustKey(t, secretA), mustKey(t, secretB)
	_, err := Open(ctx, db.SQL, lost)
	require.NoError(t, err)
	seedSealedSetting(t, db, lost, "client-secret")
	before := storedSecrets(t, db)

	rep, err := Adopt(ctx, db.SQL, current, false)
	require.NoError(t, err)
	require.False(t, rep.Applied)
	require.Equal(t, []string{"settings/oidc_client_secret"}, rep.Discarded)
	require.Equal(t, before, storedSecrets(t, db))
}

// A hook with no signing secret was never signed, so a lost key cannot have
// broken it: adoption must leave it enabled and unchanged, while the signed hook
// whose secret is lost is disabled and cleared.
func TestAdopt_NeverDisablesAnUnsignedHook(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	defer closeDB()
	ctx := context.Background()
	lost, current := mustKey(t, secretA), mustKey(t, secretB)
	_, err := Open(ctx, db.SQL, lost)
	require.NoError(t, err)

	signedLost, unsigned := uuid.New(), uuid.New()
	sealed, err := lost.Seal("webhook_configs.secret/"+signedLost.String(), "lost-signing-secret")
	require.NoError(t, err)
	insertWebhookSecret(t, db, signedLost, sealed)
	insertWebhookSecret(t, db, unsigned, "")

	rep, err := Adopt(ctx, db.SQL, current, true)
	require.NoError(t, err)
	require.True(t, rep.Applied)
	require.Equal(t, []string{"webhook_configs.secret/" + signedLost.String()}, rep.Discarded)

	enabled, secret := webhookRow(t, db, signedLost)
	require.False(t, enabled, "a hook whose signing secret is lost is disabled")
	require.Equal(t, "", secret)

	enabled, secret = webhookRow(t, db, unsigned)
	require.True(t, enabled, "an unsigned hook is never disabled")
	require.Equal(t, "", secret, "an unsigned hook is left unchanged")
}

// A server holds the key it started under. Adopting a key under it would strand
// what it writes next, so adoption refuses while one is connected, dry run too.
func TestAdopt_RefusesWhileAServerIsConnected(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	defer closeDB()
	ctx := context.Background()
	lost, current := mustKey(t, secretA), mustKey(t, secretB)
	_, err := Open(ctx, db.SQL, lost)
	require.NoError(t, err)
	seedSealedSetting(t, db, lost, "client-secret")
	before := storedSecrets(t, db)

	conn, err := db.SQL.Conn(ctx)
	require.NoError(t, err)
	defer func() {
		_, _ = conn.ExecContext(ctx, "SET application_name = 'go-help-desk-test'")
		require.NoError(t, conn.Close())
	}()
	_, err = conn.ExecContext(ctx, "SET application_name = 'go-help-desk'")
	require.NoError(t, err)

	_, err = Adopt(ctx, db.SQL, current, true)
	require.ErrorIs(t, err, ErrServerConnected)
	_, err = Adopt(ctx, db.SQL, current, false)
	require.ErrorIs(t, err, ErrServerConnected, "a dry run is fenced too")
	require.Equal(t, before, storedSecrets(t, db))
}

// The outgoing-mail password is a secret like the others: adoption clears it
// when the key cannot open it, so sends fail visibly rather than going out
// without it, and the Send email switch is a flag, never a key, and is kept.
func TestAdopt_ClearsAnUnreadableSMTPPasswordAndKeepsTheSwitch(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	defer closeDB()
	ctx := context.Background()
	lost, current := mustKey(t, secretA), mustKey(t, secretB)
	_, err := Open(ctx, db.SQL, lost)
	require.NoError(t, err)
	seedSealedNamed(t, db, lost, "smtp_password", "smtp-pw")
	seedRawSetting(t, db, "smtp_enabled", "false")

	rep, err := Adopt(ctx, db.SQL, current, true)
	require.NoError(t, err)
	require.True(t, rep.Applied)
	require.Contains(t, rep.Discarded, "settings/smtp_password")
	require.Equal(t, "", storedSetting(t, db, "smtp_password"), "cleared")
	require.Equal(t, "false", storedSettingJSON(t, db, "smtp_enabled"), "the switch is left as it was")
}
