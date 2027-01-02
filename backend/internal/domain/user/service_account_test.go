package user_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// A service user is the identity an OAuth client acts as. It never signs in,
// so every path that would give it a way in is refused with ErrServiceAccount
// before anything is written (#420). The database CHECK is the backstop; these
// are the answers a caller can act on.
func seedServiceUser(store *fakeUserStore) user.User {
	u := user.User{
		ID:             uuid.New(),
		Email:          "oauth-x@service-account.invalid",
		DisplayName:    "Nagios",
		Role:           user.RoleStaff,
		ServiceAccount: true,
	}
	store.seed(u)
	return u
}

func TestServiceAccount_RefusedEveryWayIn(t *testing.T) {
	ctx := context.Background()
	store := newFakeUserStore()
	svc := user.NewService(store, testCeiling)
	u := seedServiceUser(store)

	t.Run("set password", func(t *testing.T) {
		_, err := svc.SetPassword(ctx, u.ID, "a-long-enough-passphrase", proofOf(u), false)
		require.ErrorIs(t, err, user.ErrServiceAccount)
	})
	t.Run("generate MFA secret", func(t *testing.T) {
		_, _, err := svc.GenerateMFASecret(ctx, u.ID, "Help Desk", false)
		require.ErrorIs(t, err, user.ErrServiceAccount)
	})
	t.Run("administrator resets the password", func(t *testing.T) {
		au := &fakeAuditStore{}
		svc := user.NewService(store, testCeiling, user.WithAuditStore(au))
		require.ErrorIs(t, svc.AdminSetPassword(ctx, u.ID, "a-long-enough-passphrase", nil), user.ErrServiceAccount)
		require.Empty(t, au.entries, "a refused reset is not recorded as done")
	})
	t.Run("administrator resets MFA", func(t *testing.T) {
		au := &fakeAuditStore{}
		svc := user.NewService(store, testCeiling, user.WithAuditStore(au))
		require.ErrorIs(t, svc.ResetMFA(ctx, u.ID, nil), user.ErrServiceAccount)
		require.Empty(t, au.entries)
	})
	require.Zero(t, store.updates, "nothing may have been written")
}

// An OIDC login whose address matches a service user's must not adopt it. The
// store's login lookup already does not return service users; this is the rule
// itself, so that it still holds if a lookup ever does.
//
// The answer is the one the real sign-in has always given, for both providers:
// the address is taken (email_taken), because a service account is not a person
// and nothing about it can be linked. It used to be ErrAccountLinkRefused here
// only because the fake handed the account back from a lookup the real store
// answers with a miss and a create that fails on the address. Both providers now
// look the holder up the same way (linkRefusal), so the rule itself gives it.
func TestServiceAccount_OIDCDoesNotAdoptByEmail(t *testing.T) {
	store := newFakeUserStore()
	svc := user.NewService(store, testCeiling)
	u := seedServiceUser(store)

	_, err := svc.UpsertOIDCUser(context.Background(), testIDP, "sub-1", u.Email, "Mallory", nil)
	require.ErrorIs(t, err, user.ErrEmailTaken)
	require.Zero(t, store.updates)
}
