package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	authmw "github.com/publiciallc/go-help-desk/backend/internal/middleware"
)

func TestTrustedNetworks_Check(t *testing.T) {
	for _, ok := range []string{`[]`, `["10.0.0.0/8"]`, `["192.0.2.7","2001:db8:1::/48","fd00::/8","::ffff:10.1.0.0/112"]`} {
		require.NoError(t, trustedNetworks("trusted_networks", json.RawMessage(ok)), ok)
	}
	for _, bad := range []string{
		`null`, `"10.0.0.0/8"`, `[1]`, `[""]`, `["office"]`, `["10.0.0.0/33"]`,
		`["0.0.0.0/0"]`, `["::/0"]`, `["0.0.0.0/1"]`, `["::ffff:0.0.0.0/96"]`, `["2000::/3"]`, `["2001::/16"]`, `["fc00::/6"]`,
		`["10.0.0.1"` + strings.Repeat(`,"10.0.0.1"`, 50) + `]`,
	} {
		require.Error(t, trustedNetworks("trusted_networks", json.RawMessage(bad)), bad)
	}
}

func TestInNetworks(t *testing.T) {
	list := []string{"10.1.0.0/16", "2001:db8:1::/48", "not an entry"}
	for _, a := range []string{"10.1.2.3", "::ffff:10.1.2.3", "2001:db8:1::9"} {
		require.True(t, inNetworks(list, a), a)
	}
	for _, a := range []string{"10.2.0.1", "2001:db8:2::9", "", "unknown"} {
		require.False(t, inNetworks(list, a), a)
	}
}

// Only a client's own address may be exempt: never a listed proxy's, nor one that
// forwards for others without being listed.
func TestAddrIsClient(t *testing.T) {
	proxies := []netip.Prefix{netip.MustParsePrefix("10.0.0.2/32")}
	for _, tc := range []struct {
		name, conn, header, value string
		want                      bool
	}{
		{"direct", "10.0.0.9:1", "", "", true},
		{"through the listed proxy", "10.0.0.2:1", "X-Forwarded-For", "10.0.0.9", true},
		{"the listed proxy names nobody", "10.0.0.2:1", "", "", false},
		{"the listed proxy names itself", "10.0.0.2:1", "X-Forwarded-For", "10.0.0.2", false},
		{"the listed proxy sends nonsense", "10.0.0.2:1", "X-Forwarded-For", "x", false},
		{"an unlisted proxy", "10.0.0.3:1", "X-Forwarded-For", "10.0.0.9", false},
		{"an unlisted proxy, X-Real-IP", "10.0.0.3:1", "X-Real-IP", "10.0.0.9", false},
		{"an unlisted proxy, Forwarded", "10.0.0.3:1", "Forwarded", "for=10.0.0.9", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest("GET", "/", nil)
			r.RemoteAddr = tc.conn
			if tc.header != "" {
				r.Header.Set(tc.header, tc.value)
			}
			var got bool
			authmw.ClientAddress(proxies)(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
				got = authmw.AddrIsClient(proxies, r)
			})).ServeHTTP(httptest.NewRecorder(), r)
			require.Equal(t, tc.want, got)
		})
	}
}
