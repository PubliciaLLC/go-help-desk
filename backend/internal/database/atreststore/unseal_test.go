package atreststore

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

// Rollback: every sealed value goes back to plaintext, and the check row goes.
func TestUnseal_LeavesPlaintextAndNoCanary(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	defer closeDB()
	ctx := context.Background()
	key := mustKey(t, secretA)
	_, err := Open(ctx, db.SQL, key)
	require.NoError(t, err)
	seedSealedSetting(t, db, key, "client-secret")
	hook, user := uuid.New(), uuid.New()
	sealedHook, err := key.Seal("webhook_configs.secret/"+hook.String(), "a-signing-secret-of-a-hook")
	require.NoError(t, err)
	insertWebhookSecret(t, db, hook, sealedHook)
	sealedTOTP, err := key.Seal("users.mfa_secret/"+user.String(), "JBSWY3DPEHPK3PXP")
	require.NoError(t, err)
	insertSealedTOTP(t, db, user, sealedTOTP, "JBSWY3DPEHPK3PXP")

	rep, err := Unseal(ctx, db.SQL, key, true)
	require.NoError(t, err)
	require.True(t, rep.Applied)
	require.Equal(t, 3, rep.Unsealed)

	require.Equal(t, "client-secret", storedSetting(t, db, "oidc_client_secret"))
	_, secret := webhookRow(t, db, hook)
	require.Equal(t, "a-signing-secret-of-a-hook", secret)
	mfa, _ := storedTOTPSecret(t, db, user)
	require.Equal(t, "JBSWY3DPEHPK3PXP", mfa)

	// The check row stays, as the unseal marker: no key, no canary. It is what
	// keeps a start from sealing these values again.
	var keyID, canary string
	require.NoError(t, db.SQL.QueryRow(`SELECT key_id, canary FROM secret_key_check`).Scan(&keyID, &canary))
	require.Empty(t, keyID)
	require.Empty(t, canary)
}

// A value that does not open stops the unseal: restoring half the values would
// let a rollback run with silently broken secrets.
func TestUnseal_RefusesIfAnythingUnreadable(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	defer closeDB()
	ctx := context.Background()
	key, other := mustKey(t, secretA), mustKey(t, secretB)
	_, err := Open(ctx, db.SQL, key)
	require.NoError(t, err)
	seedSealedSetting(t, db, key, "client-secret")
	hook := uuid.New()
	sealedOther, err := other.Seal("webhook_configs.secret/"+hook.String(), "sealed-elsewhere")
	require.NoError(t, err)
	insertWebhookSecret(t, db, hook, sealedOther)
	before := storedSecrets(t, db)

	_, err = Unseal(ctx, db.SQL, key, true)
	require.ErrorIs(t, err, ErrUnreadableSecrets)
	require.Contains(t, err.Error(), "webhook_configs.secret/"+hook.String(), "it lists what cannot be opened")
	require.Contains(t, err.Error(), "through the admin API", "the refusal says the operator must fix the value first")
	require.Equal(t, before, storedSecrets(t, db), "nothing is restored")
}

func TestUnseal_WithoutConfirmChangesNothing(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	defer closeDB()
	ctx := context.Background()
	key := mustKey(t, secretA)
	_, err := Open(ctx, db.SQL, key)
	require.NoError(t, err)
	seedSealedSetting(t, db, key, "client-secret")
	before := storedSecrets(t, db)

	rep, err := Unseal(ctx, db.SQL, key, false)
	require.NoError(t, err)
	require.False(t, rep.Applied)
	require.Equal(t, 1, rep.Unsealed)
	require.Equal(t, before, storedSecrets(t, db))
}

// A server holds the key it started under. Unsealing under it would write
// plaintext the running server then reads as sealed, so unseal refuses while one
// is connected, dry run too.
func TestUnseal_RefusesWhileAServerIsConnected(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	defer closeDB()
	ctx := context.Background()
	key := mustKey(t, secretA)
	_, err := Open(ctx, db.SQL, key)
	require.NoError(t, err)
	seedSealedSetting(t, db, key, "client-secret")
	before := storedSecrets(t, db)

	conn, err := db.SQL.Conn(ctx)
	require.NoError(t, err)
	defer func() {
		_, _ = conn.ExecContext(ctx, "SET application_name = 'go-help-desk-test'")
		require.NoError(t, conn.Close())
	}()
	_, err = conn.ExecContext(ctx, "SET application_name = 'go-help-desk'")
	require.NoError(t, err)

	_, err = Unseal(ctx, db.SQL, key, true)
	require.ErrorIs(t, err, ErrServerConnected)
	_, err = Unseal(ctx, db.SQL, key, false)
	require.ErrorIs(t, err, ErrServerConnected, "a dry run is fenced too")
	require.Equal(t, before, storedSecrets(t, db))
}
