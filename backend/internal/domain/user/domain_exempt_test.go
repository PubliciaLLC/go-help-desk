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
			seed: func(u *user.User) { u.SAMLSubject = "sub-ex" },
			signIn: func(svc *user.Service, email string) (user.User, error) {
				return svc.UpsertSAMLUser(context.Background(), "sub-ex", email, "New Name", list)
			},
		},
		"oidc": {
			seed: func(u *user.User) { u.OIDCSubject = "sub-ex" },
			signIn: func(svc *user.Service, email string) (user.User, error) {
				return svc.UpsertOIDCUser(context.Background(), "sub-ex", email, "New Name", list)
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

func (r relinkStore) RelinkSAMLSubject(_ context.Context, id uuid.UUID, subject, _ string) (user.User, bool, error) {
	u := r.byID[id]
	u.SAMLSubject = subject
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
			u.SAMLSubject = "old-name-id"
			store := newFakeUserStore()
			store.seed(u)
			svc := user.NewService(relinkStore{store}, testCeiling)
			got, err := svc.UpsertSAMLUser(context.Background(), "new-name-id", "admin@elsewhere.example", "Break Glass", list)
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
				return
			}
			require.NoError(t, err)
			require.Equal(t, "new-name-id", got.SAMLSubject)
		})
	}
}
