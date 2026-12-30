package atreststore

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/atrest"
	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

// seedUnderOld stores one secret of each kind sealed under old, and one
// plaintext setting, so a rotation has every location to move. It returns the
// hook and account ids.
func seedUnderOld(t *testing.T, db *testutil.DB, old *atrest.Key) (hook, user uuid.UUID) {
	t.Helper()
	hook, user = uuid.New(), uuid.New()
	seedSealedSetting(t, db, old, "client-secret")
	sealedHook, err := old.Seal("webhook_configs.secret/"+hook.String(), "a-signing-secret-of-a-hook")
	require.NoError(t, err)
	insertWebhookSecret(t, db, hook, sealedHook)
	sealedTOTP, err := old.Seal("users.mfa_secret/"+user.String(), "JBSWY3DPEHPK3PXP")
	require.NoError(t, err)
	insertSealedTOTP(t, db, user, sealedTOTP, "JBSWY3DPEHPK3PXP")
	seedPlainSetting(t, db, "saml_key_pem", "key-pem")
	return hook, user
}

// assertUnder checks that every location opens under key to its plaintext.
func assertUnder(t *testing.T, db *testutil.DB, key *atrest.Key, hook, user uuid.UUID) {
	t.Helper()
	open := func(loc, stored string) string {
		got, err := key.Open(loc, stored)
		require.NoError(t, err, loc)
		return got
	}
	require.JSONEq(t, `"client-secret"`, open("settings/oidc_client_secret", storedSetting(t, db, "oidc_client_secret")))
	_, hookSecret := webhookRow(t, db, hook)
	require.Equal(t, "a-signing-secret-of-a-hook", open("webhook_configs.secret/"+hook.String(), hookSecret))
	totp, _ := storedTOTPSecret(t, db, user)
	require.Equal(t, "JBSWY3DPEHPK3PXP", open("users.mfa_secret/"+user.String(), totp))
	require.JSONEq(t, `"key-pem"`, open("settings/saml_key_pem", storedSetting(t, db, "saml_key_pem")))
}

func TestRotate_ReencryptsEveryLocationAndCanary(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	defer closeDB()
	ctx := context.Background()
	oldKey, newKey := mustKey(t, secretA), mustKey(t, secretB)
	_, err := Open(ctx, db.SQL, oldKey)
	require.NoError(t, err)
	hook, user := seedUnderOld(t, db, oldKey)

	rep, err := Rotate(ctx, db.SQL, oldKey, newKey, true)
	require.NoError(t, err)
	require.True(t, rep.Applied)
	require.False(t, rep.Current)
	require.Equal(t, 3, rep.Rotated, "the setting, the hook and the TOTP secret")
	require.Equal(t, 1, rep.Sealed, "the plaintext setting is sealed under the new key")
	require.Empty(t, rep.Unreadable)
	require.Equal(t, map[string]int{"settings/": 2, "webhook_configs.secret/": 1, "users.mfa_secret/": 1}, rep.ByLocation)

	assertUnder(t, db, newKey, hook, user)
	stored := storedSetting(t, db, "oidc_client_secret")
	_, err = oldKey.Open("settings/oidc_client_secret", stored)
	require.ErrorIs(t, err, atrest.ErrOtherKey, "the old key no longer opens it")

	var keyID, canary string
	require.NoError(t, db.SQL.QueryRow(`SELECT key_id, canary FROM secret_key_check`).Scan(&keyID, &canary))
	require.Equal(t, newKey.ID(), keyID)
	got, err := newKey.Open(canaryLocation, canary)
	require.NoError(t, err)
	require.Equal(t, canaryPlain, got)
	var rotatedAt *string
	require.NoError(t, db.SQL.QueryRow(`SELECT rotated_at::text FROM secret_key_check`).Scan(&rotatedAt))
	require.NotNil(t, rotatedAt, "the rotation time is recorded")
}

func TestRotate_ThenStartWithNewKeyIsClean(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	defer closeDB()
	ctx := context.Background()
	oldKey, newKey := mustKey(t, secretA), mustKey(t, secretB)
	_, err := Open(ctx, db.SQL, oldKey)
	require.NoError(t, err)
	hook, user := seedUnderOld(t, db, oldKey)
	_, err = Rotate(ctx, db.SQL, oldKey, newKey, true)
	require.NoError(t, err)

	rep, err := Open(ctx, db.SQL, newKey)
	require.NoError(t, err, "the server starts under the new secret")
	require.Empty(t, rep.Unreadable)
	require.Equal(t, 0, rep.Sealed)
	assertUnder(t, db, newKey, hook, user)
}

func TestRotate_SecondRunIsANoOp(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	defer closeDB()
	ctx := context.Background()
	oldKey, newKey := mustKey(t, secretA), mustKey(t, secretB)
	_, err := Open(ctx, db.SQL, oldKey)
	require.NoError(t, err)
	seedUnderOld(t, db, oldKey)
	_, err = Rotate(ctx, db.SQL, oldKey, newKey, true)
	require.NoError(t, err)
	before := storedSecrets(t, db)

	rep, err := Rotate(ctx, db.SQL, oldKey, newKey, true)
	require.NoError(t, err)
	require.True(t, rep.Current, "the check row already names the new key")
	require.False(t, rep.Applied)
	require.Equal(t, before, storedSecrets(t, db), "a second run changes nothing, rotated_at included")
}

// A failure partway through leaves every row as it was: the rotation is one
// transaction, so a rerun starts from a consistent state. Mutation: commit per
// row, and the rows written before the failure stay.
func TestRotate_FailureMidwayChangesNothing(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	defer closeDB()
	ctx := context.Background()
	oldKey, newKey := mustKey(t, secretA), mustKey(t, secretB)
	_, err := Open(ctx, db.SQL, oldKey)
	require.NoError(t, err)
	hook, user := seedUnderOld(t, db, oldKey)
	before := storedSecrets(t, db)

	_, err = rotate(ctx, db.SQL, oldKey, newKey, allLocations(), true, failAt(2))
	require.ErrorIs(t, err, errInjected)
	require.Equal(t, before, storedSecrets(t, db), "a failed rotation changes nothing")

	rep, err := Rotate(ctx, db.SQL, oldKey, newKey, true)
	require.NoError(t, err, "the rerun completes")
	require.Equal(t, 3, rep.Rotated)
	assertUnder(t, db, newKey, hook, user)
}

func TestRotate_RefusesWhenNeitherKeyOpens(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	defer closeDB()
	ctx := context.Background()
	stored, wrongOld, newKey := mustKey(t, secretA), mustKey(t, secretB), mustKey(t, "fedcba9876543210fedcba9876543210-third-secret")
	_, err := Open(ctx, db.SQL, stored)
	require.NoError(t, err)
	seedUnderOld(t, db, stored)
	before := storedSecrets(t, db)

	_, err = Rotate(ctx, db.SQL, wrongOld, newKey, true)
	require.ErrorIs(t, err, ErrNeitherKey)
	require.Equal(t, before, storedSecrets(t, db))
}

func TestRotate_RefusesWithoutACheckRow(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	defer closeDB()
	ctx := context.Background()
	_, err := Rotate(ctx, db.SQL, mustKey(t, secretA), mustKey(t, secretB), true)
	require.ErrorIs(t, err, ErrNoCheck)
}

func TestRotate_WithoutConfirmChangesNothing(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	defer closeDB()
	ctx := context.Background()
	oldKey, newKey := mustKey(t, secretA), mustKey(t, secretB)
	_, err := Open(ctx, db.SQL, oldKey)
	require.NoError(t, err)
	seedUnderOld(t, db, oldKey)
	before := storedSecrets(t, db)

	rep, err := Rotate(ctx, db.SQL, oldKey, newKey, false)
	require.NoError(t, err)
	require.False(t, rep.Applied)
	require.Equal(t, 3, rep.Rotated, "the report says what it would do")
	require.Equal(t, before, storedSecrets(t, db))
}

// A server holds the old key in memory. Rotating under it would strand what it
// writes next, so the command refuses while one is connected.
func TestRotate_RefusesWhileAServerIsConnected(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	defer closeDB()
	ctx := context.Background()
	oldKey, newKey := mustKey(t, secretA), mustKey(t, secretB)
	_, err := Open(ctx, db.SQL, oldKey)
	require.NoError(t, err)
	seedUnderOld(t, db, oldKey)
	before := storedSecrets(t, db)

	conn, err := db.SQL.Conn(ctx)
	require.NoError(t, err)
	defer func() {
		_, _ = conn.ExecContext(ctx, "SET application_name = 'go-help-desk-test'")
		require.NoError(t, conn.Close())
	}()
	_, err = conn.ExecContext(ctx, "SET application_name = 'go-help-desk'")
	require.NoError(t, err)

	_, err = Rotate(ctx, db.SQL, oldKey, newKey, true)
	require.ErrorIs(t, err, ErrServerConnected)
	require.Equal(t, before, storedSecrets(t, db))
}

// A rotation reseals the stored outgoing-mail password under the new key.
func TestRotate_ReencryptsTheSMTPPassword(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	defer closeDB()
	ctx := context.Background()
	oldKey, newKey := mustKey(t, secretA), mustKey(t, secretB)
	_, err := Open(ctx, db.SQL, oldKey)
	require.NoError(t, err)
	seedSealedNamed(t, db, oldKey, "smtp_password", "smtp-pw")

	rep, err := Rotate(ctx, db.SQL, oldKey, newKey, true)
	require.NoError(t, err)
	require.True(t, rep.Applied)
	got, err := newKey.Open("settings/smtp_password", storedSetting(t, db, "smtp_password"))
	require.NoError(t, err)
	require.JSONEq(t, `"smtp-pw"`, got)
}
