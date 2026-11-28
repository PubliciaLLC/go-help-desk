package middleware

import (
	"context"
	"net"
	"net/http"
	"net/netip"
	"strings"
)

type clientAddrKey struct{}

// ClientAddr is the client's address, with the port stripped.
//
// Behind ClientAddress it is the address that middleware decided on once for
// the request. Without it (a handler called directly) it is the transport
// address. Either way it is the key for the endpoints where no account exists
// yet: signup, the guest forms, forgot-password.
//
// It is NEVER read from X-Forwarded-For here. That header is attacker
// controlled unless a trusted proxy is known to rewrite it, and honouring it
// would let one client mint a fresh identity per request. ClientAddress is the
// one place that reads it, and only from a proxy the operator listed
// (TRUSTED_PROXIES).
func ClientAddr(r *http.Request) string {
	if a, ok := r.Context().Value(clientAddrKey{}).(string); ok {
		return a
	}
	return transportAddr(r)
}

// transportAddr is RemoteAddr without its port.
func transportAddr(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// ClientAddress decides, once per request, which address ClientAddr reports.
//
// With no trusted proxies that is the connecting address and nothing else is
// read. When the connecting address is one of trusted, the client is behind it
// and is found in X-Forwarded-For: every line of the header, joined in order
// and split on commas, read from the right; entries that are themselves
// trusted proxies are skipped, and the first one that is not is the client. An
// entry that is not an address stops the walk and the connecting address is
// the client, because nothing to its left can be believed. A client that sends
// an X-Forwarded-For of its own gets it appended to by the proxy, so what it
// wrote sits on the left and is never reached.
//
// Addresses are unmapped first, so ::ffff:10.0.0.1 is 10.0.0.1 and an IPv4
// range matches it. Only X-Forwarded-For is read.
func ClientAddress(trusted []netip.Prefix) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			addr := clientFor(trusted, r)
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), clientAddrKey{}, addr)))
		})
	}
}

func clientFor(trusted []netip.Prefix, r *http.Request) string {
	conn := transportAddr(r)
	if len(trusted) == 0 {
		return conn
	}
	if a, ok := parseAddr(conn); !ok || !isTrusted(trusted, a) {
		return conn
	}
	entries := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
	for i := len(entries) - 1; i >= 0; i-- {
		a, ok := parseAddr(strings.TrimSpace(entries[i]))
		if !ok {
			return conn
		}
		if !isTrusted(trusted, a) {
			return a.String()
		}
	}
	return conn
}

// parseAddr is netip.ParseAddr, unmapped and without a zone: a prefix never
// contains an address that carries one.
func parseAddr(s string) (netip.Addr, bool) {
	a, err := netip.ParseAddr(s)
	if err != nil {
		return netip.Addr{}, false
	}
	return a.Unmap().WithZone(""), true
}

func isTrusted(trusted []netip.Prefix, a netip.Addr) bool {
	for _, p := range trusted {
		if p.Contains(a) {
			return true
		}
	}
	return false
}
