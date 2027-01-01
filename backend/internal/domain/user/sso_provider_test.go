package user_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/stretchr/testify/require"
)

// A subject names a person only at the provider that issued it: the same subject
// from another one is not that account.
func TestSSOLink_BelongsToItsProvider(t *testing.T) {
	ctx := context.Background()
	svcWith := func(u user.User) *user.Service {
		store := newFakeUserStore()
		store.seed(u)
		return user.NewService(store, testCeiling)
	}
	for _, proto := range []string{"oidc", "saml"} {
		t.Run(proto, func(t *testing.T) {
			signIn := func(svc *user.Service, provider, email string) (user.User, error) {
				if proto == "saml" {
					return svc.UpsertSAMLUser(ctx, provider, "shared-subject", email, "Name", nil)
				}
				return svc.UpsertOIDCUser(ctx, provider, "shared-subject", email, "Name", nil)
			}
			linked := func(role user.Role) user.User {
				u := seedUser("linked@example.com", "Linked", role)
				if proto == "saml" {
					u.SAMLProvider, u.SAMLSubject = "https://old.test", "shared-subject"
				} else {
					u.OIDCProvider, u.OIDCSubject = "https://old.test", "shared-subject"
				}
				return u
			}

			t.Run("its own provider signs in", func(t *testing.T) {
				u := linked(user.RoleAdmin)
				got, err := signIn(svcWith(u), "https://old.test", "linked@example.com")
				require.NoError(t, err)
				require.Equal(t, u.ID, got.ID)
			})
			t.Run("another provider, another address: a new person", func(t *testing.T) {
				u := linked(user.RoleAdmin)
				got, err := signIn(svcWith(u), "https://new.test", "someone@example.com")
				require.NoError(t, err)
				require.NotEqual(t, u.ID, got.ID)
				require.Equal(t, user.RoleUser, got.Role)
			})
			for _, role := range []user.Role{user.RoleUser, user.RoleStaff, user.RoleAdmin} {
				t.Run("another provider, the same address, "+string(role)+": refused until the link is cleared", func(t *testing.T) {
					_, err := signIn(svcWith(linked(role)), "https://new.test", "linked@example.com")
					require.ErrorIs(t, err, user.ErrAccountLinkRefused)
				})
			}
			t.Run("another provider, an administrator with a password: refused, not asked to confirm", func(t *testing.T) {
				u := linked(user.RoleAdmin)
				u.PasswordHash = "hash"
				_, err := signIn(svcWith(u), "https://new.test", "linked@example.com")
				require.ErrorIs(t, err, user.ErrAccountLinkRefused)
			})
		})
	}
}

// keep_links_from moves a link only when its subject is free at the new name.
// One that stays behind is not a way in afterwards.
func TestStrandedAdmins_ALinkThatStaysIsNoWayIn(t *testing.T) {
	for _, proto := range []string{"saml", "oidc"} {
		t.Run(proto, func(t *testing.T) {
			u := seedUser("sole@example.com", "Sole", user.RoleAdmin)
			u.PasswordHash = ""
			p := user.SSOProviders{OIDC: "https://new.test", OIDCKept: "https://old.test"}
			if proto == "saml" {
				u.SAMLProvider, u.SAMLSubject = "https://old.test", "subject"
				p = user.SSOProviders{SAML: "https://new.test", SAMLKept: "https://old.test"}
			} else {
				u.OIDCProvider, u.OIDCSubject = "https://old.test", "subject"
			}
			require.Empty(t, user.StrandedAdmins([]user.User{u}, p, nil), "its link moves with the save")

			if proto == "saml" {
				p.SAMLStays = []uuid.UUID{u.ID}
			} else {
				p.OIDCStays = []uuid.UUID{u.ID}
			}
			require.Len(t, user.StrandedAdmins([]user.User{u}, p, nil), 1)
		})
	}
}
