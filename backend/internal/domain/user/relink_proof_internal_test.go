package user

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// An administrator who has a password must prove it before an identity
// provider moves their account to a new NameID. MFA is not this function's
// concern: whether a second step is owed is decided by the local sign-in.
func TestRelinkNeedsLocalProof(t *testing.T) {
	cases := []struct {
		name string
		who  User
		want bool
	}{
		{"administrator with a password", User{Role: RoleAdmin, PasswordHash: "x"}, true},
		{"administrator with no password (SAML-only)", User{Role: RoleAdmin}, false},
		{"staff with a password", User{Role: RoleStaff, PasswordHash: "x"}, false},
		{"user with a password", User{Role: RoleUser, PasswordHash: "x"}, false},
		{"administrator with a password and MFA", User{Role: RoleAdmin, PasswordHash: "x", MFAEnabled: true}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, relinkNeedsLocalProof(tc.who))
		})
	}
}

func TestPendingSAMLRelinkExpired(t *testing.T) {
	until := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	p := PendingSAMLRelink{Until: until}
	require.False(t, p.Expired(until.Add(-time.Nanosecond)), "just before Until")
	require.True(t, p.Expired(until), "at Until")
	require.True(t, p.Expired(until.Add(time.Second)), "after Until")
}
