package user_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

func TestAdmitsDomain(t *testing.T) {
	list := []string{"corp.example"}
	cases := []struct {
		name  string
		who   user.User
		addr  string
		allow []string
		want  bool
	}{
		{"empty list admits all", user.User{Role: user.RoleUser}, "a@other.example", nil, true},
		{"administrator off the list is refused", user.User{Role: user.RoleAdmin}, "a@other.example", list, false},
		{"exempt administrator off the list is admitted", user.User{Role: user.RoleAdmin, DomainExempt: true}, "a@other.example", list, true},
		{"the flag on a staff account does nothing", user.User{Role: user.RoleStaff, DomainExempt: true}, "a@other.example", list, false},
		{"nobody off the list is refused", user.User{}, "a@other.example", list, false},
		{"exempt administrator on the list is admitted", user.User{Role: user.RoleAdmin, DomainExempt: true}, "a@corp.example", list, true},
		{"non-exempt administrator on the list is admitted", user.User{Role: user.RoleAdmin}, "a@corp.example", list, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, user.AdmitsDomain(tc.who, tc.addr, tc.allow))
		})
	}
}

func exemptAdmin(email string, exempt bool) user.User {
	u := seedUser(email, "Break Glass", user.RoleAdmin)
	u.DomainExempt = exempt
	return u
}

// A known subject is judged by its own row: an exempt administrator signs in
// from off the list, on both providers, and the address and name are synced.
func TestSyncKnownIdentity_ExemptAdministrator(t *testing.T) {
	list := []string{"corp.example"}
	type signIn func(svc *user.Service, email string) (user.User, error)
	providers := map[string]struct {
		seed   func(u *user.User)
		signIn signIn
	}{
		"saml": {
			seed: func(u *user.User) { u.SAMLProvider, u.SAMLSubject = testIDP, "sub-ex" },
			signIn: func(svc *user.Service, email string) (user.User, error) {
				return svc.UpsertSAMLUser(context.Background(), testIDP, "sub-ex", email, "New Name", list)
			},
		},
		"oidc": {
			seed: func(u *user.User) { u.OIDCProvider, u.OIDCSubject = testIDP, "sub-ex" },
			signIn: func(svc *user.Service, email string) (user.User, error) {
				return svc.UpsertOIDCUser(context.Background(), testIDP, "sub-ex", email, "New Name", list)
			},
		},
	}
	for name, p := range providers {
		t.Run(name+"/exempt signs in and is synced", func(t *testing.T) {
			u := exemptAdmin("admin@elsewhere.example", true)
			p.seed(&u)
			store := newFakeUserStore()
			store.seed(u)
			got, err := p.signIn(user.NewService(store, testCeiling), "renamed@elsewhere.example")
			require.NoError(t, err)
			require.Equal(t, "renamed@elsewhere.example", got.Email)
			require.Equal(t, "New Name", got.DisplayName)
		})
		t.Run(name+"/not exempt is refused", func(t *testing.T) {
			u := exemptAdmin("admin@elsewhere.example", false)
			p.seed(&u)
			store := newFakeUserStore()
			store.seed(u)
			_, err := p.signIn(user.NewService(store, testCeiling), "admin@elsewhere.example")
			require.ErrorIs(t, err, user.ErrDomainNotAllowed)
		})
		t.Run(name+"/exempt but disabled is still refused", func(t *testing.T) {
			u := exemptAdmin("admin@elsewhere.example", true)
			u.Disabled = true
			p.seed(&u)
			store := newFakeUserStore()
			store.seed(u)
			_, err := p.signIn(user.NewService(store, testCeiling), "admin@elsewhere.example")
			require.ErrorIs(t, err, user.ErrUserDisabled)
		})
	}
}

// relinkStore lets the SAML relink succeed, which the plain fake does not (the
// store side of a relink is tested against Postgres).
type relinkStore struct{ *fakeUserStore }

func (r relinkStore) RelinkSAMLSubject(_ context.Context, id uuid.UUID, provider, subject, _ string) (user.User, bool, error) {
	u := r.byID[id]
	u.SAMLProvider, u.SAMLSubject = provider, subject
	return u, true, nil
}

// An administrator promoted from a SAML-provisioned account, whose NameID
// changed, is relinked by address; the list is asked of the holder's row.
func TestUpsertSAMLUser_RelinkExemptAdministrator(t *testing.T) {
	list := []string{"corp.example"}
	for _, tc := range []struct {
		name    string
		exempt  bool
		wantErr error
	}{
		{"exempt", true, nil},
		{"not exempt", false, user.ErrDomainNotAllowed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			u := exemptAdmin("admin@elsewhere.example", tc.exempt)
			u.SAMLProvider, u.SAMLSubject = testIDP, "old-name-id"
			store := newFakeUserStore()
			store.seed(u)
			svc := user.NewService(relinkStore{store}, testCeiling)
			got, err := svc.UpsertSAMLUser(context.Background(), testIDP, "new-name-id", "admin@elsewhere.example", "Break Glass", list)
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
				return
			}
			require.NoError(t, err)
			require.Equal(t, "new-name-id", got.SAMLSubject)
		})
	}
}

func TestSetDomainExemption(t *testing.T) {
	ctx := context.Background()
	actor := uuid.New()
	setup := func() (*fakeUserStore, *user.Service, user.User, user.User) {
		store := newFakeUserStore()
		adminU := seedUser("a@x.example", "A", user.RoleAdmin)
		staffU := seedUser("s@x.example", "S", user.RoleStaff)
		store.seed(adminU)
		store.seed(staffU)
		return store, user.NewService(store, testCeiling), adminU, staffU
	}

	t.Run("own account", func(t *testing.T) {
		store, svc, adminU, _ := setup()
		require.ErrorIs(t, svc.SetDomainExemption(ctx, adminU.ID, true, adminU.ID), user.ErrOwnAccount)
		require.Empty(t, store.exemptionCalls, "refused before the store is asked")
	})
	t.Run("not an administrator", func(t *testing.T) {
		_, svc, _, staffU := setup()
		require.ErrorIs(t, svc.SetDomainExemption(ctx, staffU.ID, true, actor), user.ErrExemptNeedsAdmin)
		require.ErrorIs(t, svc.SetDomainExemption(ctx, staffU.ID, false, actor), user.ErrValidation)
	})
	t.Run("deleted", func(t *testing.T) {
		store, svc, adminU, _ := setup()
		now := adminU.CreatedAt
		adminU.DeletedAt = &now
		store.seed(adminU)
		err := svc.SetDomainExemption(ctx, adminU.ID, true, actor)
		require.Error(t, err)
		require.ErrorIs(t, err, user.ErrNotFound)
	})
	t.Run("a change, then the same value again", func(t *testing.T) {
		store, svc, adminU, _ := setup()
		require.NoError(t, svc.SetDomainExemption(ctx, adminU.ID, true, actor))
		require.True(t, store.byID[adminU.ID].DomainExempt)
		require.NoError(t, svc.SetDomainExemption(ctx, adminU.ID, true, actor), "already held: a no-op, not an error")
		require.NoError(t, svc.SetDomainExemption(ctx, adminU.ID, false, actor))
		require.False(t, store.byID[adminU.ID].DomainExempt)
		require.Len(t, store.exemptionCalls, 3)
	})
}
