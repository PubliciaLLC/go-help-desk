package admin_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
)

// IsSecretKey is the policy the store seals by: exactly the write-only rows.
func TestIsSecretKey(t *testing.T) {
	cases := []struct {
		name string
		key  string
		want bool
	}{
		{name: "saml key is a secret", key: admin.KeySAMLKeyPEM, want: true},
		{name: "oidc client secret is a secret", key: admin.KeyOIDCClientSecret, want: true},
		{name: "virustotal key is a secret", key: admin.KeyAttachmentReputationVirusTotalKey, want: true},
		{name: "saml certificate is not a secret", key: admin.KeySAMLCertPEM, want: false},
		{name: "site name is not a secret", key: admin.KeySiteName, want: false},
		{name: "unknown key is not a secret", key: "no_such_setting", want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, admin.IsSecretKey(tc.key))
		})
	}
}

// Every write-only setting is a secret, and no other is: the store seals by
// this predicate, so a new secret(...) row is sealed with no code change.
func TestIsSecretKey_MatchesSecretKeys(t *testing.T) {
	secrets := admin.SecretKeys()
	require.NotEmpty(t, secrets)
	for _, k := range secrets {
		require.True(t, admin.IsSecretKey(k), "%s", k)
	}
	for _, k := range admin.KnownKeys() {
		if !contains(secrets, k) {
			require.False(t, admin.IsSecretKey(k), "%s", k)
		}
	}
}

func contains(xs []string, x string) bool {
	for _, v := range xs {
		if v == x {
			return true
		}
	}
	return false
}
