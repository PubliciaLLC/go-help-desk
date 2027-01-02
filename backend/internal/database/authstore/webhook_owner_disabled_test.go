package authstore_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/auditstore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/authstore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/userstore"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

// C-03: disabling an account deletes its keys, and a webhook whose key is gone
// is paused by the rule that already exists (a missing key is the same as a
// revoked one). Nothing is built for it; this pins that the two meet, and that
// enabling the account again does not bring the hook back: the key it was tied
// to does not come back either.
func TestWebhook_PausedWhenOwnerDisabled(t *testing.T) {
	db, closeDB := testutil.NewDB(t)
	defer closeDB()
	q, tx, rollback := testutil.TxQueriesTx(t, db)
	testutil.UseSecretsKey(t, tx, testAtRestKey())
	defer rollback()
	ctx := context.Background()
	as, us := authstore.New(q).WithKey(testAtRestKey()), userstore.New(q)
	svc := user.NewService(us, auth.KeyCeiling, user.WithAuditStore(auditstore.New(q)), user.WithBcryptCost(4))

	seed(t, us, user.RoleAdmin) // so disabling the owner is not the last-admin refusal
	owner := seed(t, us, user.RoleStaff)
	future := time.Now().UTC().Add(24 * time.Hour)
	key := auth.APIKey{ID: uuid.New(), Name: "k", HashedToken: "h-" + uuid.NewString(), UserID: owner.ID,
		Scopes: []string{"webhooks:write"}, ExpiresAt: &future, CreatedAt: time.Now().UTC()}
	require.NoError(t, as.CreateAPIKey(ctx, key, user.RoleStaff))
	hook := authstore.WebhookConfig{ID: uuid.New(), URL: "https://example.com/h", Events: []string{"ticket.created"},
		Secret: "s", Enabled: true, CreatedAt: time.Now().UTC(), APIKeyID: &key.ID}
	require.NoError(t, as.CreateWebhook(ctx, hook))

	got, err := as.GetWebhook(ctx, hook.ID)
	require.NoError(t, err)
	require.False(t, got.Paused, "fires while its key is live")

	require.NoError(t, svc.Disable(ctx, owner.ID, nil))
	got, err = as.GetWebhook(ctx, hook.ID)
	require.NoError(t, err)
	require.NotNil(t, got.APIKeyID, "the link is not forgotten when the key is")
	require.True(t, got.Paused, "the key went with the disable, so the hook is paused")

	require.NoError(t, svc.Enable(ctx, owner.ID))
	got, err = as.GetWebhook(ctx, hook.ID)
	require.NoError(t, err)
	require.True(t, got.Paused, "enabling the account revives neither the key nor the hook")
}
