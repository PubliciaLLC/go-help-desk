package user_test

import (
	"testing"

	"github.com/google/uuid"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/stretchr/testify/require"
)

func admin(passwordHash, samlSubject, oidcSubject string) user.User {
	return user.User{
		ID:           uuid.New(),
		Email:        "admin@example.com",
		DisplayName:  "Admin",
		Role:         user.RoleAdmin,
		PasswordHash: passwordHash,
		SAMLSubject:  samlSubject, SAMLProvider: testIDP,
		OIDCSubject: oidcSubject, OIDCProvider: testIDP,
	}
}

func TestStrandedAdmins(t *testing.T) {
	cases := []struct {
		name          string
		admins        []user.User
		samlReachable bool
		oidcReachable bool
		wantStranded  int
	}{
		{
			name:          "no admins",
			admins:        nil,
			samlReachable: true,
			oidcReachable: true,
			wantStranded:  0,
		},
		{
			name:          "local admin unaffected by either provider",
			admins:        []user.User{admin("hash", "", "")},
			samlReachable: false,
			oidcReachable: false,
			wantStranded:  0,
		},
		{
			// The exact case #300 measured: a passwordless OIDC-only
			// administrator, and OIDC is the change being made.
			name:          "OIDC-only admin stranded when OIDC becomes unreachable",
			admins:        []user.User{admin("", "", "sub-123")},
			samlReachable: false,
			oidcReachable: false,
			wantStranded:  1,
		},
		{
			name:          "OIDC-only admin fine while OIDC stays reachable",
			admins:        []user.User{admin("", "", "sub-123")},
			samlReachable: false,
			oidcReachable: true,
			wantStranded:  0,
		},
		{
			// A SAML subject is not a channel through OIDC — the two
			// providers are not interchangeable for a given account.
			name:          "SAML-only admin stranded by disabling OIDC, since SAML was never their channel",
			admins:        []user.User{admin("", "saml-sub", "")},
			samlReachable: false,
			oidcReachable: false,
			wantStranded:  1,
		},
		{
			name:          "SAML-only admin fine while SAML stays reachable",
			admins:        []user.User{admin("", "saml-sub", "")},
			samlReachable: true,
			oidcReachable: false,
			wantStranded:  0,
		},
		{
			name:          "admin with both subjects needs only one provider reachable",
			admins:        []user.User{admin("", "saml-sub", "oidc-sub")},
			samlReachable: false,
			oidcReachable: true,
			wantStranded:  0,
		},
		{
			name:          "admin with both subjects stranded only when both providers go dark",
			admins:        []user.User{admin("", "saml-sub", "oidc-sub")},
			samlReachable: false,
			oidcReachable: false,
			wantStranded:  1,
		},
		{
			// Mixed instance: one admin has a password (unaffected), one
			// does not (stranded) — the partial case #300's option 2/3
			// distinguishes from the total-lockout case.
			name: "one of two admins stranded",
			admins: []user.User{
				admin("hash", "", ""),
				admin("", "", "sub-123"),
			},
			samlReachable: false,
			oidcReachable: false,
			wantStranded:  1,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := user.StrandedAdmins(tc.admins, providersUp(tc.samlReachable, tc.oidcReachable), nil)
			require.Len(t, got, tc.wantStranded)
		})
	}
}

func adminAt(email, passwordHash, samlSubject, oidcSubject string, exempt bool) user.User {
	u := admin(passwordHash, samlSubject, oidcSubject)
	u.Email = email
	u.DomainExempt = exempt
	return u
}

// The allowed-domain list is asked of every SSO sign-in, so a subject is a way
// in only when the list admits the account or the account is exempt. A password
// is never judged by the list. An empty list changes nothing.
func TestStrandedAdmins_CountsTheDomainList(t *testing.T) {
	list := []string{"corp.example"}
	cases := []struct {
		name   string
		admins []user.User
		list   []string
		want   int
	}{
		{"SSO-only admin off the list is stranded though the provider is reachable",
			[]user.User{adminAt("a@other.example", "", "", "sub", false)}, list, 1},
		{"exempt SSO-only admin off the list is not stranded",
			[]user.User{adminAt("a@other.example", "", "", "sub", true)}, list, 0},
		{"SSO-only admin on the list is not stranded",
			[]user.User{adminAt("a@corp.example", "", "", "sub", false)}, list, 0},
		{"a password is never judged by the list",
			[]user.User{adminAt("a@other.example", "hash", "", "sub", false)}, list, 0},
		{"an empty list changes nothing",
			[]user.User{adminAt("a@other.example", "", "saml", "", false)}, nil, 0},
		{"SAML subject off the list is stranded too",
			[]user.User{adminAt("a@other.example", "", "saml", "", false)}, list, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.Len(t, user.StrandedAdmins(tc.admins, providersUp(true, true), tc.list), tc.want)
		})
	}
}

// DomainExcludedAdmins is who a list takes single sign-on from: administrators
// with a subject, not exempt, whose address the list refuses.
func TestDomainExcludedAdmins(t *testing.T) {
	list := []string{"corp.example"}
	off := adminAt("off@other.example", "", "", "sub-1", false)
	offSAML := adminAt("off-saml@other.example", "hash", "saml-1", "", false)
	exempt := adminAt("exempt@other.example", "", "", "sub-2", true)
	noSubject := adminAt("local@other.example", "hash", "", "", false)
	on := adminAt("on@corp.example", "", "", "sub-3", false)
	staff := adminAt("staff@other.example", "", "", "sub-4", false)
	staff.Role = user.RoleStaff

	got := user.DomainExcludedAdmins([]user.User{off, offSAML, exempt, noSubject, on, staff}, list)
	require.Equal(t, []user.User{off, offSAML}, got)
	require.Empty(t, user.DomainExcludedAdmins([]user.User{off, offSAML}, nil), "an empty list is unrestricted")
}

// providersUp is the test provider for each protocol that answers.
func providersUp(saml, oidc bool) (p user.SSOProviders) {
	if saml {
		p.SAML = testIDP
	}
	if oidc {
		p.OIDC = testIDP
	}
	return p
}

// A link is a way in only through the provider it was made with, or one that
// takes over its name in the same save.
func TestStrandedAdmins_ALinkBelongsToItsProvider(t *testing.T) {
	const other = "https://other.test"
	for _, tc := range []struct {
		name string
		p    user.SSOProviders
		want int
	}{
		{"its own provider", user.SSOProviders{SAML: testIDP, OIDC: testIDP}, 0},
		{"another provider", user.SSOProviders{SAML: other, OIDC: other}, 2},
		{"another provider, links kept", user.SSOProviders{SAML: other, OIDC: other, SAMLKept: testIDP, OIDCKept: testIDP}, 0},
		{"links kept, provider not answering", user.SSOProviders{SAMLKept: testIDP, OIDCKept: testIDP}, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			admins := []user.User{admin("", "saml-sub", ""), admin("", "", "oidc-sub")}
			require.Len(t, user.StrandedAdmins(admins, tc.p, nil), tc.want)
		})
	}
}

// An administrator who may still choose a first password cannot sign in yet:
// that needs a mailed link, which the guards do not count on.
func TestStrandedAdmins_APendingFirstPasswordIsNotAWayIn(t *testing.T) {
	pending := admin("", "", "")
	pending.FirstPasswordAllowed = true
	got := user.StrandedAdmins([]user.User{pending}, user.SSOProviders{}, nil)
	if len(got) != 1 {
		t.Fatalf("stranded = %d, want 1", len(got))
	}
}
