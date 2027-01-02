package database_test

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/atrest"
	"github.com/publiciallc/go-help-desk/backend/internal/database/authstore"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

const webhookAtRestSecret = "webhook-at-rest-test-session-secret-32"

// webhookAtRestKey is the key the store tests seal with. The secret is a
// constant of the right length, so deriving it cannot fail.
func webhookAtRestKey() *atrest.Key {
	k, err := atrest.DeriveKey(webhookAtRestSecret)
	if err != nil {
		panic(err)
	}
	return k
}

// rawWebhookSecret is the secret column as the database holds it, read on the
// same transaction the store wrote through.
func rawWebhookSecret(t *testing.T, tx *sql.Tx, id uuid.UUID) string {
	t.Helper()
	var s string
	require.NoError(t, tx.QueryRow(`SELECT secret FROM webhook_configs WHERE id = $1`, id).Scan(&s))
	return s
}

func newSecretHook(t *testing.T, as *authstore.Store, secret string) authstore.WebhookConfig {
	t.Helper()
	wh := authstore.WebhookConfig{
		ID: uuid.New(), URL: "https://example.com/h", Events: []string{"*"}, Enabled: true,
		Secret: secret, CreatedAt: time.Now().UTC().Truncate(time.Millisecond),
	}
	require.NoError(t, as.CreateWebhook(context.Background(), wh))
	return wh
}

// The signing secret is stored sealed, bound to its hook, and read back as the
// plaintext the dispatcher signs with.
func TestWebhookSecret_StoredSealed(t *testing.T) {
	db, closeDB := testutil.NewDB(t)
	defer closeDB()
	q, tx, rollback := testutil.TxQueriesTx(t, db)
	defer rollback()
	ctx := context.Background()
	testutil.UseSecretsKey(t, tx, webhookAtRestKey())
	as := authstore.New(q).WithKey(webhookAtRestKey())
	const plain = "a-signing-secret-of-sixteen-plus"

	wh := newSecretHook(t, as, plain)

	raw := rawWebhookSecret(t, tx, wh.ID)
	require.True(t, atrest.IsSealed(raw), "the column holds an envelope, not the secret")
	require.NotContains(t, raw, plain)

	got, err := as.GetWebhook(ctx, wh.ID)
	require.NoError(t, err)
	require.Equal(t, plain, got.Secret)
	require.False(t, got.SecretUnreadable)
	require.False(t, got.Paused)
}

// A hook with no secret stores the empty string and needs no key.
func TestWebhookSecret_EmptyStaysEmpty(t *testing.T) {
	db, closeDB := testutil.NewDB(t)
	defer closeDB()
	q, tx, rollback := testutil.TxQueriesTx(t, db)
	defer rollback()
	as := authstore.New(q) // no key

	wh := newSecretHook(t, as, "")

	require.Equal(t, "", rawWebhookSecret(t, tx, wh.ID))
}

// A store with no key refuses a secret rather than storing it in clear.
func TestWebhookSecret_NoKeyRefusesSecretWrite(t *testing.T) {
	db, closeDB := testutil.NewDB(t)
	defer closeDB()
	q, tx, rollback := testutil.TxQueriesTx(t, db)
	defer rollback()
	ctx := context.Background()
	wh := authstore.WebhookConfig{
		ID: uuid.New(), URL: "https://example.com/h", Events: []string{"*"}, Enabled: true,
		Secret: "a-signing-secret-of-sixteen-plus", CreatedAt: time.Now().UTC(),
	}

	err := authstore.New(q).CreateWebhook(ctx, wh)
	require.ErrorIs(t, err, admin.ErrSecretKeyMissing)

	var n int
	require.NoError(t, tx.QueryRow(`SELECT count(*) FROM webhook_configs WHERE id = $1`, wh.ID).Scan(&n))
	require.Equal(t, 0, n, "nothing was written")
}

// An edit seals the new secret; the plaintext read back is the new one.
func TestWebhookSecret_UpdateReseals(t *testing.T) {
	db, closeDB := testutil.NewDB(t)
	defer closeDB()
	q, tx, rollback := testutil.TxQueriesTx(t, db)
	defer rollback()
	ctx := context.Background()
	testutil.UseSecretsKey(t, tx, webhookAtRestKey())
	as := authstore.New(q).WithKey(webhookAtRestKey())
	wh := newSecretHook(t, as, "the-first-signing-secret-here")

	wh.Secret = "the-second-signing-secret-here"
	require.NoError(t, as.UpdateWebhook(ctx, wh))

	require.True(t, atrest.IsSealed(rawWebhookSecret(t, tx, wh.ID)))
	got, err := as.GetWebhook(ctx, wh.ID)
	require.NoError(t, err)
	require.Equal(t, "the-second-signing-secret-here", got.Secret)
}

// Re-saving a hook with the same secret keeps the plaintext, but the stored
// envelope changes (a fresh nonce), so the audit must compare plaintexts.
func TestWebhookAudit_ResaveWithoutSecretChangeIsNotSigChanged(t *testing.T) {
	db, closeDB := testutil.NewDB(t)
	defer closeDB()
	q, tx, rollback := testutil.TxQueriesTx(t, db)
	defer rollback()
	ctx := context.Background()
	testutil.UseSecretsKey(t, tx, webhookAtRestKey())
	as := authstore.New(q).WithKey(webhookAtRestKey())
	const plain = "the-same-signing-secret-again"
	wh := newSecretHook(t, as, plain)
	before := rawWebhookSecret(t, tx, wh.ID)

	got, err := as.GetWebhook(ctx, wh.ID)
	require.NoError(t, err)
	require.NoError(t, as.UpdateWebhook(ctx, got))

	require.NotEqual(t, before, rawWebhookSecret(t, tx, wh.ID), "a new nonce each seal")
	again, err := as.GetWebhook(ctx, wh.ID)
	require.NoError(t, err)
	require.Equal(t, plain, again.Secret, "the plaintext the audit compares is unchanged")
}

// A sealed secret moved to another hook does not open: each value is bound to
// its own row. Both hooks are then paused, and neither is ever sent unsigned.
func TestWebhookSecret_SwappedBetweenHooksPausesBoth(t *testing.T) {
	db, closeDB := testutil.NewDB(t)
	defer closeDB()
	q, tx, rollback := testutil.TxQueriesTx(t, db)
	defer rollback()
	ctx := context.Background()
	testutil.UseSecretsKey(t, tx, webhookAtRestKey())
	as := authstore.New(q).WithKey(webhookAtRestKey())
	a := newSecretHook(t, as, "signing-secret-of-hook-a-here")
	b := newSecretHook(t, as, "signing-secret-of-hook-b-here")

	sa, sb := rawWebhookSecret(t, tx, a.ID), rawWebhookSecret(t, tx, b.ID)
	_, err := tx.Exec(`UPDATE webhook_configs SET secret = CASE id WHEN $1 THEN $3 WHEN $2 THEN $4 END
		WHERE id IN ($1, $2)`, a.ID, b.ID, sb, sa)
	require.NoError(t, err)

	for _, id := range []uuid.UUID{a.ID, b.ID} {
		got, err := as.GetWebhook(ctx, id)
		require.NoError(t, err)
		require.True(t, got.SecretUnreadable)
		require.True(t, got.Paused)
		require.Equal(t, authstore.SecretUnreadableReason, got.PausedReason)
		require.Empty(t, got.Secret, "an unreadable secret is never handed out")
	}
}

// An unreadable secret is paused in the listing the dispatcher reads too.
func TestWebhookSecret_UnreadableIsPausedInTheDispatchListing(t *testing.T) {
	db, closeDB := testutil.NewDB(t)
	defer closeDB()
	q, tx, rollback := testutil.TxQueriesTx(t, db)
	defer rollback()
	ctx := context.Background()
	testutil.UseSecretsKey(t, tx, webhookAtRestKey())
	as := authstore.New(q).WithKey(webhookAtRestKey())
	wh := newSecretHook(t, as, "a-signing-secret-that-will-break")

	_, err := tx.Exec(`UPDATE webhook_configs SET secret = $2 WHERE id = $1`, wh.ID, "enc:v1:0000000000000000:AAAA")
	require.NoError(t, err)

	hooks, err := as.ListEnabledWebhooks(ctx)
	require.NoError(t, err)
	require.Len(t, hooks, 1)
	require.True(t, hooks[0].Paused)
	require.Equal(t, "", hooks[0].Secret)
	require.True(t, hooks[0].SecretUnreadable)
}
