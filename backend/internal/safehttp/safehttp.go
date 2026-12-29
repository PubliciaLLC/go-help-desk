// Package safehttp makes outbound requests to addresses an operator supplies
// without handing the caller a way to reach the network the server sits on.
//
// Webhook targets are fetched by the server from a URL someone typed into an
// admin form. Without a guard that is a request forgery primitive: the app container can reach the database, the
// antivirus daemon, the Docker host and cloud metadata endpoints, none of which
// are reachable from outside.
//
// SAML metadata and OIDC issuer fetches are not guarded, on purpose: identity
// providers are often internal (AR-04, ADR-0027).
//
// The check lives in the dialer rather than in URL parsing on purpose. Checking
// the string catches "http://127.0.0.1" and nothing else: a DNS name that
// resolves to a private address defeats it, so does a redirect to one, and so
// does a name that resolves differently on the second lookup than the first
// (DNS rebinding). Vetting the IP at the moment of connection catches all
// three, because every one of them has to dial eventually.
package safehttp

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"time"
)

// ErrBlockedAddress is wrapped by every refusal to dial an internal address,
// so callers can tell it apart from an ordinary network failure.
var ErrBlockedAddress = errors.New("refusing to connect")

// Client returns an HTTP client that refuses to connect to private, loopback,
// link-local or otherwise internal addresses.
func Client(timeout time.Duration) *http.Client {
	return newClient(timeout, newGuard(net.DefaultResolver.LookupIPAddr))
}

// newClient is Client with the guard supplied, so a test can substitute the
// resolver and the dial without touching the network.
func newClient(timeout time.Duration, g guard) *http.Client {
	return &http.Client{
		Timeout: timeout,
		// A redirect is the receiver saying "not here", not "accepted". Following
		// it turns a POST into a bodyless GET whose 200 is then recorded as a
		// delivery. Return the 3xx itself so it is recorded with its real code.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		// No Proxy, on purpose: the guard vets the address the transport dials,
		// and with a proxy that is the proxy's, not the target's. HTTP_PROXY and
		// friends must stay ignored; a test pins it.
		Transport: &http.Transport{
			DialContext:           g.guardedDial,
			TLSHandshakeTimeout:   timeout,
			ResponseHeaderTimeout: timeout,
		},
	}
}

// guard resolves a name, vets every address it resolves to, and dials them in
// turn until one connects. The resolver and the dial are fields so a test can answer a lookup with
// a chosen set of addresses and see what would have been dialed.
type guard struct {
	lookup func(ctx context.Context, host string) ([]net.IPAddr, error)
	dial   func(ctx context.Context, network, addr string) (net.Conn, error)
}

// dialTimeout bounds connecting to a target, shared between its addresses.
const dialTimeout = 10 * time.Second

// newGuard returns a guard that resolves with lookup and dials for real.
func newGuard(lookup func(ctx context.Context, host string) ([]net.IPAddr, error)) guard {
	d := net.Dialer{Timeout: dialTimeout}
	return guard{lookup: lookup, dial: d.DialContext}
}

func (g guard) guardedDial(ctx context.Context, network, addr string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, fmt.Errorf("parsing address %q: %w", addr, err)
	}
	ips, err := g.lookup(ctx, host)
	if err != nil {
		return nil, fmt.Errorf("resolving %q: %w", host, err)
	}
	for _, ip := range ips {
		if err := checkIP(ip.IP); err != nil {
			return nil, err
		}
	}
	if len(ips) == 0 {
		return nil, fmt.Errorf("%q resolved to no addresses", host)
	}
	// Each attempt has its own limit, or one silent address would use the whole
	// request timeout. The floor keeps a long address list from leaving too
	// little time to connect.
	perAttempt := max(2*time.Second, dialTimeout/time.Duration(len(ips)))
	var firstErr error
	for _, ip := range ips {
		// Dial the address that was vetted, not the name. Re-resolving here is
		// what would leave a rebinding window open.
		attempt, cancel := context.WithTimeout(ctx, perAttempt)
		conn, err := g.dial(attempt, network, net.JoinHostPort(ip.IP.String(), port))
		cancel() // an open connection is not tied to the dial's context
		if err == nil {
			return conn, nil
		}
		// The first error, as Go's own dialer reports it.
		if firstErr == nil {
			firstErr = err
		}
		if ctx.Err() != nil {
			break
		}
	}
	return nil, firstErr
}

// extraInternalRanges are internal in practice but not covered by IsPrivate.
var extraInternalRanges = func() []*net.IPNet {
	cidrs := []string{
		"100.64.0.0/10", // carrier-grade NAT; Alibaba/Tencent metadata lives here
		"192.0.0.0/24",  // IETF protocol assignments
		"198.18.0.0/15", // benchmarking
		"240.0.0.0/4",   // reserved
		"64:ff9b::/96",  // NAT64, which maps straight onto IPv4 space
		"0.0.0.0/8",     // "this network": 0.0.0.1 and its neighbours are not routable but some stacks send them to the local host
		"2002::/16",     // 6to4: embeds an IPv4 address (2002:7f00:1:: is 127.0.0.1) that a relay may deliver
		"2001::/32",     // Teredo: tunnels IPv4 and embeds server and client addresses
		// Not routable on the public Internet, so reachable only through a local
		// route (a lab, a docker network, a tunnel) or an operator-run translator.
		"64:ff9b:1::/48",  // local-use NAT64 (RFC 8215): operators map it to any IPv4 address, private ones included
		"::/96",           // IPv4-compatible (deprecated): ::7f00:1 was 127.0.0.1 on a host with an automatic sit0 route
		"fec0::/10",       // site-local (deprecated): some stacks still treat it as internal
		"100::/64",        // discard-only (RFC 6666)
		"2001:db8::/32",   // documentation
		"192.0.2.0/24",    // TEST-NET-1
		"198.51.100.0/24", // TEST-NET-2
		"203.0.113.0/24",  // TEST-NET-3
		"192.88.99.0/24",  // deprecated 6to4 relay anycast
	}
	out := make([]*net.IPNet, 0, len(cidrs))
	for _, c := range cidrs {
		_, n, err := net.ParseCIDR(c)
		if err != nil {
			panic("safehttp: bad built-in CIDR " + c) // a constant list; a typo is a build-time bug
		}
		out = append(out, n)
	}
	return out
}()

func inExtraInternalRange(ip net.IP) bool {
	for _, n := range extraInternalRanges {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

func checkIP(ip net.IP) error {
	switch {
	case ip.IsLoopback():
		return fmt.Errorf("%w to loopback address %s", ErrBlockedAddress, ip)
	case ip.IsPrivate():
		return fmt.Errorf("%w to private address %s", ErrBlockedAddress, ip)
	case ip.IsLinkLocalUnicast(), ip.IsLinkLocalMulticast():
		// 169.254.169.254 is the cloud metadata endpoint on every major
		// provider, and it hands out credentials to anyone who asks.
		return fmt.Errorf("%w to link-local address %s", ErrBlockedAddress, ip)
	// Before the ranges: 0.0.0.0 is inside 0.0.0.0/8 but keeps its own message.
	case ip.IsUnspecified():
		return fmt.Errorf("%w to unspecified address %s", ErrBlockedAddress, ip)
	case inExtraInternalRange(ip):
		// net.IP.IsPrivate covers only RFC1918 and IPv6 ULA. The ranges below
		// are not "private" by that definition but are just as internal in
		// practice — 100.64.0.0/10 is carrier-grade NAT, and 100.100.100.200
		// is the metadata endpoint on Alibaba and Tencent clouds, which the
		// link-local check does not catch.
		return fmt.Errorf("%w to internal address %s", ErrBlockedAddress, ip)
	case ip.IsMulticast(), ip.IsInterfaceLocalMulticast():
		return fmt.Errorf("%w to multicast address %s", ErrBlockedAddress, ip)
	}
	// IPv6 unique-local (fc00::/7) is the v6 equivalent of a private range and
	// IsPrivate covers it, but IPv4-mapped v6 addresses arrive as 16 bytes and
	// have to be unwrapped first or every check above silently misses.
	if v4 := ip.To4(); v4 != nil && !ip.Equal(v4) {
		return checkIP(v4)
	}
	return nil
}

// ValidateURL rejects a URL the guarded client would refuse to dial, so an
// operator finds out when they save the form rather than from a delivery that
// quietly never arrives.
//
// It is a convenience, not the boundary: the dialer is the boundary, because a
// name that passes here can resolve somewhere else by the time it is used.
func ValidateURL(raw string) error {
	// Bounded here for callers that have no context of their own: the system
	// resolver can otherwise hold the caller for as long as it likes.
	ctx, cancel := context.WithTimeout(context.Background(), validateLookupTimeout)
	defer cancel()
	return ValidateURLContext(ctx, raw)
}

// validateLookupTimeout bounds the lookup ValidateURL makes for a caller that
// supplies no context.
const validateLookupTimeout = 10 * time.Second

// ValidateURLContext is ValidateURL with the name lookup tied to ctx, so a
// request that is cancelled or times out stops waiting on DNS.
func ValidateURLContext(ctx context.Context, raw string) error {
	u, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("invalid URL: %w", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return fmt.Errorf("URL scheme must be http or https, got %q", u.Scheme)
	}
	if u.Hostname() == "" {
		return fmt.Errorf("URL has no host")
	}
	ips, err := net.DefaultResolver.LookupIPAddr(ctx, u.Hostname())
	if err != nil {
		return fmt.Errorf("resolving %q: %w", u.Hostname(), err)
	}
	for _, ip := range ips {
		if err := checkIP(ip.IP); err != nil {
			return err
		}
	}
	return nil
}
