package user

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// TestLinkRefusal is the takeover rule in one table (DESIGN: SSO, who may be
// linked): may the account that holds an address be bound to a new subject of
// the provider that is signing in? One expected answer a row, for both
// providers, so a rule added for one is added for both.
func TestLinkRefusal(t *testing.T) {
	gone := time.Now()
	cases := []struct {
		name   string
		holder User
		want   error
	}{
		{"an active user", User{Role: RoleUser}, nil},
		{"an active staff member", User{Role: RoleStaff}, nil},
		{"an active staff member with a password and a second factor", User{Role: RoleStaff, PasswordHash: "x", MFAEnabled: true}, nil},
		{"a disabled account", User{Role: RoleStaff, Disabled: true}, ErrUserDisabled},
		{"a disabled administrator", User{Role: RoleAdmin, Disabled: true}, ErrUserDisabled},
		{"an administrator", User{Role: RoleAdmin}, ErrAccountLinkRefused},
		{"a service account is not a person", User{Role: RoleStaff, ServiceAccount: true}, ErrEmailTaken},
		{"a deleted account keeps its address", User{Role: RoleStaff, DeletedAt: &gone}, ErrEmailTaken},
		{"a deleted administrator keeps its address", User{Role: RoleAdmin, DeletedAt: &gone}, ErrEmailTaken},
	}
	for _, p := range []idp{idpOIDC, idpSAML} {
		for _, tc := range cases {
			t.Run(p.String()+"/"+tc.name, func(t *testing.T) {
				requireRefusal(t, tc.want, linkRefusal(tc.holder, p, "new-subject"))
			})
		}
	}

	t.Run("the other provider's subject, and only that", func(t *testing.T) {
		requireRefusal(t, ErrAccountLinkRefused, linkRefusal(User{Role: RoleUser, SAMLSubject: "s"}, idpOIDC, "new-subject"))
		requireRefusal(t, ErrAccountLinkRefused, linkRefusal(User{Role: RoleUser, OIDCSubject: "o"}, idpSAML, "new-subject"))
	})
	t.Run("another subject of the same provider", func(t *testing.T) {
		requireRefusal(t, ErrAccountLinkRefused, linkRefusal(User{Role: RoleUser, OIDCSubject: "old"}, idpOIDC, "new-subject"))
		requireRefusal(t, ErrAccountLinkRefused, linkRefusal(User{Role: RoleUser, SAMLSubject: "old"}, idpSAML, "new-subject"))
	})
	t.Run("this very subject is not a new subject", func(t *testing.T) {
		// A link is only asked for a subject no account holds, so an account that
		// holds it is the same sign-in decided twice: not linked again.
		requireRefusal(t, ErrAccountLinkRefused, linkRefusal(User{Role: RoleUser, OIDCSubject: "new-subject"}, idpOIDC, "new-subject"))
		requireRefusal(t, ErrAccountLinkRefused, linkRefusal(User{Role: RoleUser, SAMLSubject: "new-subject"}, idpSAML, "new-subject"))
	})
}

// TestRecreatesAfterDelete is the recreate rule in one table (DESIGN: SSO,
// a deleted account): may a sign-in of provider p whose address a deleted
// account holds make a new account and retire the old row's address? Only when
// that account is a person p itself created, so a deleted local account, a
// deleted account of the other provider and a service account keep their
// address. One answer a row, for both providers.
func TestRecreatesAfterDelete(t *testing.T) {
	gone := time.Now()
	cases := []struct {
		name   string
		holder func(p idp) User
		want   bool
	}{
		{"a deleted account this provider created", func(p idp) User { return withSubject(User{DeletedAt: &gone}, p, "old") }, true},
		{"a deleted administrator this provider created", func(p idp) User { return withSubject(User{Role: RoleAdmin, DeletedAt: &gone}, p, "old") }, true},
		{"a deleted account bound to both providers", func(p idp) User {
			return withSubject(withSubject(User{DeletedAt: &gone}, p, "old"), p.other(), "other")
		}, true},
		{"a deleted account only the other provider created", func(p idp) User { return withSubject(User{DeletedAt: &gone}, p.other(), "other") }, false},
		{"a deleted local account", func(idp) User { return User{DeletedAt: &gone} }, false},
		{"a deleted service account", func(p idp) User {
			return withSubject(User{ServiceAccount: true, DeletedAt: &gone}, p, "old")
		}, false},
		{"a live account this provider created", func(p idp) User { return withSubject(User{}, p, "old") }, false},
		{"a live local account", func(idp) User { return User{} }, false},
	}
	for _, p := range []idp{idpOIDC, idpSAML} {
		for _, tc := range cases {
			t.Run(p.String()+"/"+tc.name, func(t *testing.T) {
				require.Equal(t, tc.want, recreatesAfterDelete(tc.holder(p), p))
			})
		}
	}
}

func withSubject(u User, p idp, subject string) User {
	if p == idpSAML {
		u.SAMLSubject = subject
	} else {
		u.OIDCSubject = subject
	}
	return u
}

func requireRefusal(t *testing.T, want, got error) {
	t.Helper()
	if want == nil {
		require.NoError(t, got)
		return
	}
	require.ErrorIs(t, got, want)
}
