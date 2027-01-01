package user_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// The last-administrator guard counts the administrators who can sign in. Every
// case removes "target" while "other" is the only other active administrator.
func TestLastAdministrator_CountsOnlyThoseWhoCanSignIn(t *testing.T) {
	const pw, saml, oidc = "hash", "saml-sub", "oidc-sub"
	cases := []struct {
		name          string
		target, other user.User
		samlUp        bool
		oidcUp        bool
		domains       []string
		refused       bool
	}{
		{name: "other has a password", target: admin(pw, "", ""), other: admin(pw, "", "")},
		{name: "other has nothing", target: admin(pw, "", ""), other: admin("", "", ""), refused: true},
		{name: "other has SAML and it is up", target: admin(pw, "", ""), other: admin("", saml, ""), samlUp: true},
		{name: "other has SAML and only OIDC is up", target: admin(pw, "", ""), other: admin("", saml, ""), oidcUp: true, refused: true},
		{name: "other has OIDC and it is up", target: admin(pw, "", ""), other: admin("", "", oidc), oidcUp: true},
		{name: "other has OIDC and only SAML is up", target: admin(pw, "", ""), other: admin("", "", oidc), samlUp: true, refused: true},
		{name: "other is off the allowed-domain list", target: admin(pw, "", ""), other: admin("", saml, ""), samlUp: true,
			domains: []string{"corp.example"}, refused: true},
		{name: "a password is not judged by the list", target: admin(pw, "", ""), other: admin(pw, "", ""), domains: []string{"corp.example"}},
		// Removing somebody who cannot sign in takes no way in away.
		{name: "target cannot sign in, other can", target: admin("", "", ""), other: admin(pw, "", "")},
		{name: "neither can sign in", target: admin("", saml, ""), other: admin("", saml, "")},
	}
	for _, tc := range cases {
		for name, remove := range removals() {
			t.Run(tc.name+"/"+name, func(t *testing.T) {
				store := newFakeUserStore()
				tc.target.Email, tc.other.Email = "target@example.com", "other@example.com"
				store.seed(tc.target)
				store.seed(tc.other)
				svc := user.NewService(store, testCeiling)
				svc.SetSSOReach(func(context.Context) (user.SSOProviders, []string, error) {
					return providersUp(tc.samlUp, tc.oidcUp), tc.domains, nil
				})

				check := svc.CheckNotLastAdmin(context.Background(), tc.target.ID)
				err := remove(svc, tc.target.ID)
				if tc.refused {
					require.ErrorIs(t, check, user.ErrLastAdmin)
					require.ErrorIs(t, err, user.ErrLastAdmin)
					return
				}
				require.NoError(t, check)
				require.NoError(t, err)
			})
		}
	}
}

// Disabling, demoting or deleting a person who is not an administrator does not
// read the single sign-on settings, so a fault there cannot stop it.
func TestLastAdministrator_OthersDoNotDependOnTheSSOSettings(t *testing.T) {
	fault := errors.New("settings unreadable")
	for name, remove := range removals() {
		t.Run(name, func(t *testing.T) {
			store := newFakeUserStore()
			root := admin("hash", "", "")
			root.Email = "root@example.com"
			person := user.User{ID: uuid.New(), Email: "person@example.com", Role: user.RoleStaff}
			store.seed(root)
			store.seed(person)
			svc := user.NewService(store, testCeiling)
			svc.SetSSOReach(func(context.Context) (user.SSOProviders, []string, error) { return user.SSOProviders{}, nil, fault })

			require.NoError(t, remove(svc, person.ID))
			require.ErrorIs(t, remove(svc, root.ID), fault, "for an administrator a failed read is a fault, not a guess")
		})
	}
}

func removals() map[string]func(*user.Service, uuid.UUID) error {
	ctx := context.Background()
	return map[string]func(*user.Service, uuid.UUID) error{
		"disable": func(s *user.Service, id uuid.UUID) error { return s.Disable(ctx, id, nil) },
		"delete":  func(s *user.Service, id uuid.UUID) error { return s.SoftDelete(ctx, id, nil) },
		"demote":  func(s *user.Service, id uuid.UUID) error { return s.SetRole(ctx, id, user.RoleUser, nil) },
	}
}
