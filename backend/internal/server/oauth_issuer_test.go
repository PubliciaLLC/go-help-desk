package server

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// The issuer is the origin of BASE_URL with its default port dropped and no
// trailing slash (DESIGN, MCP connections, Endpoints). canonicalOrigin, which
// the MCP origin check uses, writes the port always; the issuer is not that.
func TestIssuer(t *testing.T) {
	cases := []struct {
		name    string
		baseURL string
		want    string
		wantOK  bool
	}{
		{"https default port absent", "https://help.example.com", "https://help.example.com", true},
		{"https default port written is dropped", "https://help.example.com:443", "https://help.example.com", true},
		{"https explicit port kept", "https://help.example.com:8443", "https://help.example.com:8443", true},
		{"trailing slash dropped", "https://help.example.com/", "https://help.example.com", true},
		{"default port and trailing slash", "https://help.example.com:443/", "https://help.example.com", true},
		{"host is lower-cased", "https://Help.Example.COM", "https://help.example.com", true},
		{"loopback http keeps its port", "http://localhost:8080", "http://localhost:8080", true},
		{"loopback http default port dropped", "http://localhost:80", "http://localhost", true},
		{"loopback ipv4", "http://127.0.0.1:8080/", "http://127.0.0.1:8080", true},
		{"loopback ipv6 keeps its brackets", "http://[::1]:8080", "http://[::1]:8080", true},
		{"https on port 80 is not a default", "https://help.example.com:80", "https://help.example.com:80", true},
		{"http on port 443 is not a default", "http://localhost:443", "http://localhost:443", true},
		{"path is not usable", "https://help.example.com/desk", "", false},
		{"query is not usable", "https://help.example.com/?a=b", "", false},
		{"plain http on a public host is not usable", "http://help.example.com", "", false},
		{"not a web address", "ftp://help.example.com", "", false},
		{"empty", "", "", false},
		{"garbage", "::::", "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := Issuer(tc.baseURL)
			require.Equal(t, tc.wantOK, ok)
			require.Equal(t, tc.want, got)
		})
	}
}

// canonicalOrigin keeps the port, and must: the origin guard compares
// "https://x.com" and "https://x.com:443" as equal because both become the
// second. The issuer helper is a separate function so that does not change.
func TestIssuer_DoesNotChangeCanonicalOrigin(t *testing.T) {
	got, ok := canonicalOrigin("https://help.example.com")
	require.True(t, ok)
	require.Equal(t, "https://help.example.com:443", got)
}
