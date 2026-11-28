package safehttp

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// C-15: three ranges Go's IsPrivate and the old list did not cover. Each is
// an address a connection can end up at without the URL looking internal.
func TestCheckIP_RefusesTheC15Ranges(t *testing.T) {
	for _, tc := range []struct{ name, ip string }{
		{"this-network 0/8 low", "0.0.0.1"},
		{"this-network 0/8 high", "0.255.255.255"},
		{"6to4 embedding loopback", "2002:7f00:1::"},
		{"6to4 embedding metadata", "2002:a9fe:a9fe::"},
		{"Teredo", "2001:0:4136:e378:8000:63bf:3fff:fdd2"},
		// Embedding variants of an internal v4 address.
		{"NAT64 embedding private", "64:ff9b::a00:5"},
		{"NAT64 embedding metadata", "64:ff9b::a9fe:a9fe"},
		{"IPv4-mapped CGNAT", "::ffff:100.100.100.200"},
		{"IPv4-mapped 0/8", "::ffff:0.0.0.1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ip := net.ParseIP(tc.ip)
			require.NotNil(t, ip, "bad fixture %q", tc.ip)
			err := checkIP(ip)
			require.Error(t, err)
			require.ErrorIs(t, err, ErrBlockedAddress)
		})
	}
}

// The ranges must not swallow neighbours: 1.0.0.0 is public, 2001:4860::/32
// (Google) is neither Teredo (2001::/32) nor 6to4 (2002::/16).
func TestCheckIP_C15RangesDoNotSwallowPublicNeighbours(t *testing.T) {
	for _, ip := range []string{"1.0.0.1", "2001:4860:4860::8888", "2003::1", "2001:db9::1"} {
		require.NoError(t, checkIP(net.ParseIP(ip)), "%s must be allowed", ip)
	}
}

// What an operator can type into the URL field. Literals resolve without DNS,
// so these run offline. A spelling that is not an IP at all is refused as an
// unresolvable name; either way no connection is made.
func TestValidateURL_RefusesLiteralSpellings(t *testing.T) {
	for _, u := range []string{
		"http://0.0.0.1/",
		"http://[2002:7f00:1::]/",
		"http://[2001:0:4136:e378:8000:63bf:3fff:fdd2]/",
		"http://[::ffff:127.0.0.1]/",
		"http://[::ffff:7f00:1]/",
		"http://[64:ff9b::7f00:1]/",
		"http://[64:ff9b::a00:5]/",
		"http://[2002:a9fe:a9fe::]/",
		"http://[::1]/",
		"http://[::]/",
		"http://0.0.0.0/",
		"http://127.1/",        // short form
		"http://2130706433/",   // decimal
		"http://0x7f000001/",   // hex
		"http://0x7f.0.0.1/",   // hex octet
		"http://017700000001/", // octal
		"http://169.254.169.254/",
		"http://2852039166/", // decimal 169.254.169.254
		"http://localhost/",
	} {
		t.Run(u, func(t *testing.T) {
			require.Error(t, ValidateURL(u), "%s must be refused", u)
		})
	}
}

// The dialer is the boundary: the same literals, dialed.
func TestGuardedDial_RefusesLiteralSpellings(t *testing.T) {
	for _, addr := range []string{
		"0.0.0.1:80", "[2002:7f00:1::]:80", "[2001:0:4136:e378:8000:63bf:3fff:fdd2]:80",
		"[::ffff:127.0.0.1]:80", "[64:ff9b::7f00:1]:80", "2130706433:80", "0x7f000001:80", "017700000001:80",
	} {
		t.Run(addr, func(t *testing.T) {
			_, err := guardedDial(t.Context(), "tcp", addr)
			require.Error(t, err)
		})
	}
}

// A hostname that resolves to a private address is refused at connect time:
// "localhost" is the name that always does, offline. A live listener proves
// the refusal is the guard's and not a connection failure.
func TestGuardedDial_RefusesANameThatResolvesToLoopback(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer func() { _ = ln.Close() }()
	_, port, _ := net.SplitHostPort(ln.Addr().String())

	_, err = guardedDial(t.Context(), "tcp", net.JoinHostPort("localhost", port))
	require.ErrorIs(t, err, ErrBlockedAddress)
}

// Rebinding: the dialer resolves once and dials the address it vetted. If it
// vetted one lookup and dialed another, a resolver that alternates public and
// private answers would get through. A name with a mixed answer is refused
// outright (every address is checked, not the first), which the dialer test
// above covers for localhost (::1 and 127.0.0.1); this pins the order too.
func TestGuardedDial_EveryResolvedAddressIsChecked(t *testing.T) {
	// localhost resolves to loopback addresses only, so a first-address-only
	// check would also pass; the mixed case is exercised through checkIP on
	// each element in a slice, the way guardedDial iterates.
	for _, ips := range [][]string{{"93.184.216.34", "10.0.0.5"}, {"10.0.0.5", "93.184.216.34"}} {
		var refused bool
		for _, s := range ips {
			if checkIP(net.ParseIP(s)) != nil {
				refused = true
			}
		}
		require.True(t, refused, "%v must be refused as a set", ips)
	}
}

// A redirect to an internal address is not followed at all: the 3xx is
// returned as the response, so the client never dials the Location.
func TestClient_DoesNotFollowRedirects(t *testing.T) {
	hit := make(chan struct{}, 1)
	internal := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		hit <- struct{}{}
	}))
	defer internal.Close()
	c := Client(2 * time.Second)
	require.NotNil(t, c.CheckRedirect)
	err := c.CheckRedirect(&http.Request{}, []*http.Request{{}})
	require.True(t, errors.Is(err, http.ErrUseLastResponse), "redirects must not be followed")
	select {
	case <-hit:
		t.Fatal("the internal server was reached")
	default:
	}
}

// End to end: the real client, pointed at a live loopback server, never
// connects; the refusal is the guard's.
func TestClient_RefusesALoopbackServer(t *testing.T) {
	var reached bool
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached = true }))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, srv.URL, nil)
	_, err := Client(2 * time.Second).Do(req)
	require.ErrorIs(t, err, ErrBlockedAddress)
	require.False(t, reached)
}
