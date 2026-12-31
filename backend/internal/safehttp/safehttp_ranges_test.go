package safehttp

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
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
		{"Teredo", "2001:0:c000:201:0:63bf:f5ff:fffa"},
		// Embedding variants of an internal v4 address.
		{"NAT64 embedding private", "64:ff9b::a00:5"},
		{"NAT64 embedding metadata", "64:ff9b::a9fe:a9fe"},
		{"IPv4-mapped CGNAT", "::ffff:100.100.100.200"},
		{"IPv4-mapped 0/8", "::ffff:0.0.0.1"},
		// Special-purpose ranges that are only reachable through a local route.
		{"local-use NAT64 embedding private", "64:ff9b:1::a00:1"},
		{"local-use NAT64 embedding metadata", "64:ff9b:1::a9fe:a9fe"},
		{"IPv4-compatible loopback", "::7f00:1"},
		{"IPv4-compatible private", "::a00:1"},
		{"IPv4-compatible metadata", "::a9fe:a9fe"},
		{"IPv4-translated loopback", "::ffff:0:7f00:1"},
		{"IPv4-translated metadata", "::ffff:0:a9fe:a9fe"},
		{"site-local", "fec0::1"},
		{"discard-only", "100::1"},
		{"documentation v6", "2001:db8::1"},
		{"IETF protocol assignments v4", "192.0.0.9"},
		{"TEST-NET-1", "192.0.2.1"},
		{"TEST-NET-2", "198.51.100.1"},
		{"TEST-NET-3", "203.0.113.1"},
		{"6to4 relay anycast", "192.88.99.1"},
		{"benchmarking high", "198.19.255.255"},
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
	for _, ip := range []string{
		"1.0.0.1", "2001:4860:4860::8888", "2003::1", "2001:db9::1",
		// Neighbours of the special-purpose ranges. 2001::/23 is not refused
		// as a whole: it holds globally reachable assignments.
		"2001:db7::1", "2001:1::1", "2001:3::1", "64:ff9b:2::1", "64:ff9b:0:1::1",
		"100:0:0:1::1", "::1:0:0", "::fffe:0:0:1", "::1:0:0:1", "192.0.1.1", "192.0.3.1", "198.51.99.1", "198.51.101.1",
		"203.0.112.1", "203.0.114.1", "192.88.98.1", "192.88.100.1", "198.20.0.1", "198.17.255.255",
	} {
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
		"http://[2001:0:c000:201:0:63bf:f5ff:fffa]/",
		"http://[::ffff:127.0.0.1]/",
		"http://[::ffff:7f00:1]/",
		"http://[64:ff9b::7f00:1]/",
		"http://[64:ff9b::a00:5]/",
		"http://[64:ff9b:1::a9fe:a9fe]/",
		"http://[::7f00:1]/",
		"http://[fec0::1]/",
		"http://[100::1]/",
		"http://[2001:db8::1]/",
		"http://192.0.2.1/",
		"http://198.51.100.1/",
		"http://203.0.113.1/",
		"http://192.88.99.1/",
		"ftp://example.com/",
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

// recordingGuard returns a guard whose resolver answers with ips whatever the
// name, and whose dial records the address it was asked for and connects to
// nothing, so a regression in the guard shows up as a test failure and not as
// a packet on a real network.
func recordingGuard(ips ...string) (guard, *[]string) {
	var dialed []string
	addrs := make([]net.IPAddr, 0, len(ips))
	for _, s := range ips {
		addrs = append(addrs, net.IPAddr{IP: net.ParseIP(s)})
	}
	return guard{
		lookup: func(context.Context, string) ([]net.IPAddr, error) { return addrs, nil },
		dial: func(_ context.Context, _, addr string) (net.Conn, error) {
			dialed = append(dialed, addr)
			return nil, errors.New("test dial: no connection made")
		},
	}, &dialed
}

// realLookupRecordingDial resolves with the system resolver, as in production,
// and dials nothing.
func realLookupRecordingDial() (guard, *[]string) {
	g, dialed := recordingGuard()
	g.lookup = net.DefaultResolver.LookupIPAddr
	return g, dialed
}

// The dialer is the boundary: the same literals, dialed. An IP literal is
// resolved without DNS, so these run offline, and each is refused by the guard
// itself (ErrBlockedAddress) before anything is dialed.
func TestGuardedDial_RefusesLiteralSpellings(t *testing.T) {
	for _, addr := range []string{
		"0.0.0.1:80", "[2002:7f00:1::]:80",
		// Teredo, documentation-style: server 192.0.2.1, client 10.0.0.5.
		"[2001:0:c000:201:0:63bf:f5ff:fffa]:80",
		"[::ffff:127.0.0.1]:80", "[64:ff9b::7f00:1]:80", "[64:ff9b:1::a00:1]:80", "[::7f00:1]:80",
	} {
		t.Run(addr, func(t *testing.T) {
			g, dialed := realLookupRecordingDial()
			_, err := g.guardedDial(t.Context(), "tcp", addr)
			require.ErrorIs(t, err, ErrBlockedAddress)
			require.Empty(t, *dialed, "nothing may be dialed for a refused address")
		})
	}
}

// Decimal, hex, octal and short forms are not IP literals to Go. What happens
// depends on the resolver: the pure-Go one finds no such name and the lookup
// fails; the macOS cgo one hands getaddrinfo the string, which turns it into
// 127.0.0.1, and the guard refuses that. Either way nothing internal is dialed:
// the dial happens only for an address that passes the guard.
func TestGuardedDial_NonLiteralNumericSpellingsNeverReachAnInternalAddress(t *testing.T) {
	for _, addr := range []string{"2130706433:80", "0x7f000001:80", "017700000001:80", "127.1:80", "0x7f.0.0.1:80"} {
		t.Run(addr, func(t *testing.T) {
			g, dialed := realLookupRecordingDial()
			_, err := g.guardedDial(t.Context(), "tcp", addr)
			require.Error(t, err)
			for _, d := range *dialed {
				host, _, splitErr := net.SplitHostPort(d)
				require.NoError(t, splitErr)
				require.NoError(t, checkIP(net.ParseIP(host)), "dialed %s, an address the guard must refuse", d)
			}
		})
	}
}

// The dialer is the boundary, not ValidateURL: a name that passes validation
// can resolve elsewhere by the time it is used, and a redirect never goes
// through validation at all.
func TestGuardedDial_RefusesLoopback(t *testing.T) {
	g, dialed := realLookupRecordingDial()
	_, err := g.guardedDial(t.Context(), "tcp", "127.0.0.1:9")
	require.ErrorIs(t, err, ErrBlockedAddress)
	require.Contains(t, err.Error(), "loopback")
	require.Empty(t, *dialed)
}

// A hostname that resolves to a private address is refused at connect time:
// "localhost" is the name that always does, offline.
func TestGuardedDial_RefusesANameThatResolvesToLoopback(t *testing.T) {
	g, dialed := realLookupRecordingDial()
	_, err := g.guardedDial(t.Context(), "tcp", "localhost:9")
	require.ErrorIs(t, err, ErrBlockedAddress)
	require.Empty(t, *dialed)
}

// Every address a name resolves to is checked, not the first: a name with one
// public and one private record is refused whichever comes first, v4 or v6,
// and nothing is dialed.
func TestGuardedDial_EveryResolvedAddressIsChecked(t *testing.T) {
	for _, ips := range [][]string{
		{"93.184.216.34", "10.0.0.5"},
		{"10.0.0.5", "93.184.216.34"},
		{"93.184.216.34", "fd00::1"},
		{"fd00::1", "93.184.216.34"},
		{"2606:2800:220:1:248:1893:25c8:1946", "169.254.169.254"},
		{"93.184.216.34", "93.184.216.35", "127.0.0.1"},
	} {
		t.Run(strings.Join(ips, ","), func(t *testing.T) {
			g, dialed := recordingGuard(ips...)
			_, err := g.guardedDial(t.Context(), "tcp", "hook.example.test:443")
			require.ErrorIs(t, err, ErrBlockedAddress)
			require.Empty(t, *dialed, "a name with a private record must not be dialed at all")
		})
	}
}

// Rebinding: the dialer resolves once and dials the address it vetted, as a
// literal. Dialing the name would resolve it a second time, and a resolver
// that alternates public and private answers would get through.
func TestGuardedDial_DialsTheVettedAddressNotTheName(t *testing.T) {
	for _, tc := range []struct {
		ips  []string
		want []string
	}{
		{[]string{"93.184.216.34"}, []string{"93.184.216.34:443"}},
		{[]string{"2606:2800:220:1:248:1893:25c8:1946"}, []string{"[2606:2800:220:1:248:1893:25c8:1946]:443"}},
		{[]string{"93.184.216.34", "93.184.216.35"}, []string{"93.184.216.34:443", "93.184.216.35:443"}},
	} {
		t.Run(tc.want[0], func(t *testing.T) {
			g, dialed := recordingGuard(tc.ips...)
			_, err := g.guardedDial(t.Context(), "tcp", "hook.example.test:443")
			require.Error(t, err, "the recording dial connects to nothing")
			require.NotErrorIs(t, err, ErrBlockedAddress)
			require.Equal(t, tc.want, *dialed)
		})
	}
}

func TestGuardedDial_TriesTheNextAddressWhenOneFails(t *testing.T) {
	g, dialed := recordingGuard("93.184.216.34", "93.184.216.35")
	client, server := net.Pipe()
	defer func() { _, _ = client.Close(), server.Close() }()
	record := g.dial
	g.dial = func(ctx context.Context, network, addr string) (net.Conn, error) {
		_, err := record(ctx, network, addr)
		if addr == "93.184.216.35:443" {
			return client, nil
		}
		return nil, err
	}
	conn, err := g.guardedDial(t.Context(), "tcp", "hook.example.test:443")
	require.NoError(t, err)
	require.Equal(t, client, conn)
	require.Equal(t, []string{"93.184.216.34:443", "93.184.216.35:443"}, *dialed)
}

func TestGuardedDial_ReturnsTheFirstErrorWhenNoneConnects(t *testing.T) {
	g, _ := recordingGuard("93.184.216.34", "93.184.216.35")
	first, second := errors.New("first"), errors.New("second")
	g.dial = func(_ context.Context, _, addr string) (net.Conn, error) {
		if addr == "93.184.216.34:443" {
			return nil, first
		}
		return nil, second
	}
	_, err := g.guardedDial(t.Context(), "tcp", "hook.example.test:443")
	require.Equal(t, first, err)
}

// A silent address must not use up the whole request: each attempt has a share
// of the dial time.
func TestGuardedDial_EachAttemptHasItsOwnLimit(t *testing.T) {
	for _, tc := range []struct {
		ips  []string
		want time.Duration
	}{
		{[]string{"93.184.216.34"}, 10 * time.Second},
		{[]string{"93.184.216.34", "93.184.216.35"}, 5 * time.Second},
	} {
		t.Run(tc.want.String(), func(t *testing.T) {
			g, _ := recordingGuard(tc.ips...)
			attempts := 0
			g.dial = func(ctx context.Context, _, _ string) (net.Conn, error) {
				attempts++
				deadline, ok := ctx.Deadline()
				require.True(t, ok, "each attempt needs a deadline")
				require.InDelta(t, tc.want, time.Until(deadline), float64(time.Second))
				return nil, errors.New("test dial: no connection made")
			}
			_, err := g.guardedDial(t.Context(), "tcp", "hook.example.test:443")
			require.Error(t, err)
			require.Equal(t, len(tc.ips), attempts)
		})
	}
}

func TestGuardedDial_AnEmptyAnswerIsAnError(t *testing.T) {
	g, dialed := recordingGuard()
	_, err := g.guardedDial(t.Context(), "tcp", "hook.example.test:443")
	require.Error(t, err)
	require.Empty(t, *dialed)
}

// A redirect to an internal address is not followed at all: the 3xx is
// returned as the response, so the client never dials the Location.
func TestClient_DoesNotFollowRedirects(t *testing.T) {
	c := Client(2 * time.Second)
	require.NotNil(t, c.CheckRedirect)
	err := c.CheckRedirect(&http.Request{}, []*http.Request{{}})
	require.True(t, errors.Is(err, http.ErrUseLastResponse), "redirects must not be followed")
}

// The guard vets the address the transport dials. Through a proxy that would
// be the proxy's, not the target's, so the client must ignore HTTP_PROXY,
// HTTPS_PROXY and NO_PROXY. A request to a name resolving to a public address
// must dial that address, whatever the environment says.
func TestClient_IgnoresProxyEnvironment(t *testing.T) {
	proxy, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer func() { _ = proxy.Close() }()
	var proxied atomic.Bool
	go func() {
		if c, err := proxy.Accept(); err == nil {
			proxied.Store(true)
			_ = c.Close()
		}
	}()
	for _, k := range []string{"HTTP_PROXY", "HTTPS_PROXY", "http_proxy", "https_proxy"} {
		t.Setenv(k, "http://"+proxy.Addr().String())
	}
	t.Setenv("NO_PROXY", "")
	t.Setenv("no_proxy", "")

	g, dialed := recordingGuard("93.184.216.34")
	c := newClient(2*time.Second, g)
	require.Nil(t, c.Transport.(*http.Transport).Proxy, "a proxy would move the dial from the target to the proxy")

	for _, u := range []string{"http://hook.example.test/h", "https://hook.example.test/h"} {
		req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, u, nil)
		_, err = c.Do(req)
		require.Error(t, err, "the recording dial connects to nothing")
	}
	require.Equal(t, []string{"93.184.216.34:80", "93.184.216.34:443"}, *dialed)
	require.False(t, proxied.Load(), "the proxy named in the environment received a connection")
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
