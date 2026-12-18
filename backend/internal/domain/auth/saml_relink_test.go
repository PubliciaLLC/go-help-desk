package auth_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
)

// The window is derived, not chosen: the pre-login row lives PreLoginWindow
// until the password, and the longest second step (enrolling a factor) gets
// MFAEnrolWindow.
func TestSAMLRelinkWindow(t *testing.T) {
	require.Equal(t, auth.PreLoginWindow+auth.MFAEnrolWindow, auth.SAMLRelinkWindow)
}

// What counts as a local proof for a SAML relink: the person signed in with a
// password, an authenticator code or a passkey, never with the identity
// provider.
func TestProvedLocally(t *testing.T) {
	cases := []struct {
		proved string
		want   bool
	}{
		{"password", true},
		{"totp:0123456789abcdef", true},
		{"passkey:5d1c0c8e-0000-0000-0000-000000000000", true},
		{"sso", false},
		{"", false},
		{"none", false},
		{"anything else", false},
	}
	for _, tc := range cases {
		t.Run(tc.proved, func(t *testing.T) {
			require.Equal(t, tc.want, auth.ProvedLocally(auth.SessionData{ProvedWith: tc.proved}))
		})
	}
}
