package middleware_test

import (
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	authmw "github.com/publiciallc/go-help-desk/backend/internal/middleware"
)

// seenBy runs a request through ClientAddress and returns what ClientAddr reads
// behind it.
func seenBy(trusted []netip.Prefix, remote string, xff ...string) string {
	req := httptest.NewRequest(http.MethodPost, "/", nil)
	req.RemoteAddr = remote
	for _, v := range xff {
		req.Header.Add("X-Forwarded-For", v)
	}
	var got string
	authmw.ClientAddress(trusted)(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		got = authmw.ClientAddr(r)
	})).ServeHTTP(httptest.NewRecorder(), req)
	return got
}

func prefixes(s ...string) []netip.Prefix {
	var out []netip.Prefix
	for _, v := range s {
		out = append(out, netip.MustParsePrefix(v))
	}
	return out
}

func TestClientAddress(t *testing.T) {
	proxies := prefixes("10.0.0.1/32", "10.1.0.0/16")
	cases := []struct {
		name    string
		trusted []netip.Prefix
		remote  string
		xff     []string
		want    string
	}{
		{"no trusted list: the header is ignored", nil, "10.0.0.1:5555", []string{"1.2.3.4"}, "10.0.0.1"},
		{"a caller that is not a proxy cannot name its address", proxies, "192.0.2.9:1", []string{"1.2.3.4"}, "192.0.2.9"},
		{"a trusted proxy: the client behind it", proxies, "10.0.0.1:5555", []string{"1.2.3.4"}, "1.2.3.4"},
		{"right-most untrusted entry wins over a spoofed left one", proxies, "10.0.0.1:5555", []string{"6.6.6.6, 1.2.3.4"}, "1.2.3.4"},
		{"trusted hops are skipped from the right", proxies, "10.0.0.1:5555", []string{"1.2.3.4, 10.1.2.3"}, "1.2.3.4"},
		{"all trusted: the connecting address", proxies, "10.0.0.1:5555", []string{"10.1.0.7, 10.1.0.8"}, "10.0.0.1"},
		{"no header at all", proxies, "10.0.0.1:5555", nil, "10.0.0.1"},
		{
			// Header.Values joins every line: a client that sends its own first line
			// cannot hide behind the proxy's appended last one.
			"two header lines with a spoofed first line", proxies, "10.0.0.1:5555",
			[]string{"6.6.6.6", "1.2.3.4"}, "1.2.3.4",
		},
		{"an IPv4-mapped connecting address matches an IPv4 range", proxies, "[::ffff:10.0.0.1]:5555", []string{"1.2.3.4"}, "1.2.3.4"},
		{"an IPv4-mapped entry is unmapped", proxies, "10.0.0.1:5555", []string{"::ffff:1.2.3.4"}, "1.2.3.4"},
		{"a garbage entry stops the walk", proxies, "10.0.0.1:5555", []string{"1.2.3.4, not-an-address"}, "10.0.0.1"},
		{"a garbage entry left of the client is never reached", proxies, "10.0.0.1:5555", []string{"junk, 1.2.3.4"}, "1.2.3.4"},
		{"an empty entry stops the walk", proxies, "10.0.0.1:5555", []string{"1.2.3.4,"}, "10.0.0.1"},
		{"IPv6 client", prefixes("fd00::/8"), "[fd00::1]:5555", []string{"2001:db8::7"}, "2001:db8::7"},
		{"a zone on a trusted entry does not defeat the match", prefixes("fd00::/8"), "[fd00::1]:5555", []string{"2001:db8::7, fd00::9%eth0"}, "2001:db8::7"},
		// Some proxies write a port or brackets after the address (Azure
		// Application Gateway, IIS ARR); they are removed, not mistaken for junk.
		{"an entry with a port", proxies, "10.0.0.1:5555", []string{"1.2.3.4:5678"}, "1.2.3.4"},
		{"an IPv6 entry with brackets and a port", prefixes("fd00::/8"), "[fd00::1]:5555", []string{"[2001:db8::7]:443"}, "2001:db8::7"},
		{"an IPv6 entry with brackets only", prefixes("fd00::/8"), "[fd00::1]:5555", []string{"[2001:db8::7]"}, "2001:db8::7"},
		{"a mapped entry with a port is unmapped", proxies, "10.0.0.1:5555", []string{"[::ffff:1.2.3.4]:80"}, "1.2.3.4"},
		{"a trusted hop with a port is skipped", proxies, "10.0.0.1:5555", []string{"1.2.3.4, 10.1.2.3:99"}, "1.2.3.4"},
		{"a port that is not a number stops the walk", proxies, "10.0.0.1:5555", []string{"1.2.3.4, 5.6.7.8:abc"}, "10.0.0.1"},
		{"brackets around an IPv4 address are junk", proxies, "10.0.0.1:5555", []string{"1.2.3.4, [5.6.7.8]"}, "10.0.0.1"},
		// One client, one spelling, whichever way its address was found.
		{"a mapped connecting address is unmapped, no proxies", nil, "[::ffff:1.2.3.4]:5555", nil, "1.2.3.4"},
		{"a mapped connecting address is unmapped, not a proxy", proxies, "[::ffff:192.0.2.9]:1", []string{"6.6.6.6"}, "192.0.2.9"},
		{"a mapped connecting address is unmapped, all trusted", proxies, "[::ffff:10.0.0.1]:5555", []string{"10.1.0.7"}, "10.0.0.1"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, seenBy(tc.trusted, tc.remote, tc.xff...))
		})
	}
}

// Behind a proxy list, two clients have two addresses; without it they would
// share the proxy's.
func TestClientAddress_OnlyXForwardedFor(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/", nil)
	req.RemoteAddr = "10.0.0.1:5555"
	req.Header.Set("X-Real-IP", "5.6.7.8")
	req.Header.Set("Forwarded", "for=9.9.9.9")
	req.Header.Set("True-Client-IP", "7.7.7.7")
	var got string
	authmw.ClientAddress(prefixes("10.0.0.1/32"))(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		got = authmw.ClientAddr(r)
	})).ServeHTTP(httptest.NewRecorder(), req)
	require.Equal(t, "10.0.0.1", got)
}
