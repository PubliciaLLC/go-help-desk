package user_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// The Service decides what the store is told about an account's MCP
// connections: who asked, why they end, and whether the person's own
// password change ends them at all. The store does the deleting, in the same
// statement and transaction as the change, against a real database in
// userstore's tests; here the fake records what it was asked.

func TestSetPassword_PassesTheDisconnectAppsBoxToTheStore(t *testing.T) {
	for _, box := range []bool{true, false} {
		store := newFakeUserStore()
		target := seedActiveUser(store)
		svc := user.NewService(store, testCeiling)

		_, err := svc.SetPassword(context.Background(), target.ID, "a-new-long-passphrase", proofOf(target), box)
		require.NoError(t, err)

		require.Equal(t, []bool{box}, store.passwordDisconnects, "the box is the store's flag, not decided here")
	}
}

func TestRecoveryWrites_TellTheStoreWhoAskedAndWhy(t *testing.T) {
	store := newFakeUserStore()
	target := seedActiveUser(store)
	actor := uuid.New()
	svc := user.NewService(store, testCeiling)

	require.NoError(t, svc.AdminSetPassword(context.Background(), target.ID, "a-new-long-passphrase", &actor))
	require.NoError(t, svc.ResetMFA(context.Background(), target.ID, &actor))

	require.Equal(t, []lifecycleCall{
		{"AdminSetPassword", &actor, ""},
		{"ClearFactors", &actor, user.ConnReasonMFAReset},
	}, store.lifecycleCalls)
}

// An administrator removing another person's passkey is a recovery and asks the
// store to end that person's connections, naming themselves; the owner removing
// their own is not, and does not.
func TestPasskeyRemoval_AdminEndsConnectionsOwnDoesNot(t *testing.T) {
	store := newFakeUserStore()
	target := seedActiveUser(store)
	store.passkeys[target.ID] = 2
	actor := uuid.New()
	svc := user.NewService(store, testCeiling)

	require.NoError(t, svc.AdminRemovePasskey(context.Background(), target.ID, uuid.New(), &actor))
	_, err := svc.RemoveOwnPasskey(context.Background(), target.ID, uuid.New(), "my-session", 0, false, false, user.FactorChangeEnds{})
	require.NoError(t, err)

	require.Equal(t, []lifecycleCall{
		{`RemovePasskey keep="" end=true`, &actor, ""},
		{`RemovePasskey keep="my-session" end=false`, nil, ""},
	}, store.lifecycleCalls)
}
