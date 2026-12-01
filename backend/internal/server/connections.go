package server

import (
	"context"
	"encoding/json"
	"log/slog"
	"math"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/connection"
	authmw "github.com/publiciallc/go-help-desk/backend/internal/middleware"
	"github.com/publiciallc/go-help-desk/backend/internal/ratelimit"
)

// This file is what every OAuth endpoint under /oauth and /.well-known shares
// (H6, MCP connections): the connection service, the five rate limits, the
// question "are connections on right now", and the OAuth-shaped error. The
// endpoints themselves are in oauth_*.go.

// WithConnections gives the Server the connection service: OAuth clients,
// authorization requests and the connections people approve. Without it
// connections are off (connectionsEffective is false) whatever the settings say,
// so a Server built without one answers as if the feature did not exist.
func WithConnections(svc *connection.Service) Option {
	return func(s *Server) {
		s.connections = svc
	}
}

// The budgets of the OAuth endpoints. Fixed, except the token endpoint's, which
// is OAUTH_RATE_LIMIT_PER_MINUTE.
const (
	// oauthRegisterPerHour is per address AND client name: one app re-registering
	// in a loop is told to stop long before it can fill the table.
	oauthRegisterPerHour = 20
	// oauthRegisterAddrPerHour is per address whatever the name, so varying the
	// name is not a way round the first.
	oauthRegisterAddrPerHour = 200
	oauthAuthorizePerMinute  = 60
	oauthRevokePerMinute     = 600
	// connectPagePerMinute is per address, for the consent page's two public
	// routes together (request and deny). The page sends one of each, so a
	// person never meets it; something trying handles does.
	connectPagePerMinute = 60
)

// buildOAuthLimiters makes the OAuth endpoints' five limiters and the consent
// page's one, counting in the shared store.
// New calls it after the options, because the store is one of them.
//
// Each endpoint has a bucket of its own (the limiter name keeps the keys
// apart), so a flood of one cannot starve another, and none of them shares a
// budget with sign-in: an app refreshing in the background must not lock
// someone out of their own account, or the other way round.
func (s *Server) buildOAuthLimiters() {
	s.oauthRegisterLimiter = ratelimit.New(s.rateStore, "oauth-register", oauthRegisterPerHour, time.Hour)
	s.oauthRegisterAddrLimiter = ratelimit.New(s.rateStore, "oauth-register-addr", oauthRegisterAddrPerHour, time.Hour)
	s.oauthAuthorizeLimiter = ratelimit.New(s.rateStore, "oauth-authorize", oauthAuthorizePerMinute, time.Minute)
	s.oauthTokenLimiter = ratelimit.New(s.rateStore, "oauth-token", s.cfg.OAuthRateLimitPerMinute, time.Minute)
	s.oauthRevokeLimiter = ratelimit.New(s.rateStore, "oauth-revoke", oauthRevokePerMinute, time.Minute)
	s.connectPageLimiter = ratelimit.New(s.rateStore, "connect-page", connectPagePerMinute, time.Minute)
}

// connectionsEffective reports whether connections are on right now: the
// administrator's switch is on, BASE_URL is usable, MCP itself is on, and a
// connection service is wired. Any one failing is "turned off" in DESIGN's
// sense: authorize sends the browser to the unavailable page, metadata,
// register and token answer 404, and revoke keeps working.
//
// It reads the setting on every call, so a switch flipped by an administrator
// takes effect on the next request with no restart.
func (s *Server) connectionsEffective(ctx context.Context) bool {
	if s.connections == nil {
		return false
	}
	if ok, _ := usableBaseURL(s.cfg.BaseURL); !ok {
		return false
	}
	return s.adminSvc.MCPConnectionsEnabled(ctx) && s.mcpOn(ctx)
}

// connectionsNeedHTTPS is the security warning mcp_connections_need_https: the
// switch is on and BASE_URL is no longer usable. It asks the setting alone, not
// connectionsEffective: that is also false while MCP itself is off or the
// service is not wired, which are not an address problem.
func (s *Server) connectionsNeedHTTPS(ctx context.Context) bool {
	if ok, _ := usableBaseURL(s.cfg.BaseURL); ok {
		return false
	}
	return s.adminSvc.MCPConnectionsEnabled(ctx)
}

// mcpOn is whether the MCP endpoint is on: the mcp_enabled setting, which is on
// when absent. It is not the mcpEnabled middleware (that one answers the 404 on
// /mcp itself); this is the question connections ask, because a connection is a
// credential for /mcp and means nothing while /mcp is off.
//
// A setting that cannot be read is neither on nor a decision to turn it off.
// Connections treat it as off, since "could not check" must never open the
// surface that mints credentials, and log it at error level once per call: the
// caller is told nothing of the cause.
func (s *Server) mcpOn(ctx context.Context) bool {
	on, err := s.adminSvc.MCPEnabled(ctx)
	if err != nil {
		slog.ErrorContext(ctx, "reading mcp_enabled failed; MCP connections are treated as off", "error", err)
		return false
	}
	return on
}

// usableBaseURL says whether BASE_URL can be the issuer of an OAuth server: https
// (or http on a loopback host, for development), and no path other than "/". A
// path would put the metadata at a root a proxy may route elsewhere, and would
// issue tokens for an /mcp the client never connected to. reason is for the
// administrator, who is told why the switch is disabled; it is empty when ok.
func usableBaseURL(raw string) (ok bool, reason string) {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return false, "BASE_URL is not a web address: it must look like https://help.example.com"
	}
	if _, valid := canonicalOrigin(u.Scheme + "://" + u.Host); !valid || u.User != nil {
		return false, "BASE_URL is not a valid address: check the host and the port"
	}
	if (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return false, "BASE_URL must be the address of the help desk alone, with no path, query or fragment"
	}
	if u.Scheme == "http" && !loopbackHost(u.Hostname()) {
		return false, "BASE_URL must use https: plain http is accepted only for localhost"
	}
	return true, ""
}

func loopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	a, err := netip.ParseAddr(host)
	return err == nil && a.IsLoopback()
}

// oauthLimitKey is who a request counts as for the OAuth rate limits: the
// transport address, with an IPv6 address reduced to its /64 (one subscriber
// owns a whole /64, so a per-address key would give an attacker 2^64 identities).
// An IPv4-mapped IPv6 address counts as the IPv4 address.
//
// The empty key, for an address that is not an IP address, is one bucket for
// everyone it covers: that limits them together and never lets them past.
//
// It reads authmw.ClientAddr: the address the ClientAddress middleware (installed
// outermost on OAuthHandler) decided, which is the connecting address, or the
// visitor behind a proxy listed in TRUSTED_PROXIES, and never a forwarding header
// a client chose. Without TRUSTED_PROXIES behind a reverse proxy that is the
// proxy's address, so the limits become instance-wide (LogConnectionsNotice says
// so at startup).
//
// A method because it notices that case: see noteUnlistedProxy.
func (s *Server) oauthLimitKey(r *http.Request) string {
	a, err := netip.ParseAddr(authmw.ClientAddr(r))
	if err != nil {
		return ""
	}
	a = a.WithZone("").Unmap()
	s.noteUnlistedProxy(a)
	if a.Is4() {
		return a.String()
	}
	return netip.PrefixFrom(a, 64).Masked().String()
}

// noteUnlistedProxy remembers, for the security warning trusted_proxies_unset,
// that an OAuth request came from a private or loopback address while no
// TRUSTED_PROXIES are listed and BASE_URL names a real host: the shape of a
// reverse proxy nobody told the server about, in which case every OAuth limit
// and pending-request cap counts the proxy and not the visitor (R-12). A
// per-process flag that stays set until restart; a field on the Server, so there
// is no global state, and one write is enough, so it is a plain atomic.
func (s *Server) noteUnlistedProxy(a netip.Addr) {
	if len(s.cfg.TrustedProxies) > 0 || !(a.IsPrivate() || a.IsLoopback()) {
		return
	}
	// A development machine: BASE_URL is loopback, and so is everyone.
	if u, err := url.Parse(s.cfg.BaseURL); err != nil || loopbackHost(u.Hostname()) {
		return
	}
	s.trustedProxiesUnset.Store(true)
}

// oauthAllow counts one attempt against key and reports whether the request may
// go on. When it may not it has written the answer: 429 temporarily_unavailable
// with Retry-After, or, when the count itself could not be taken, 500
// server_error. A fault refuses: these limits guard the endpoints that mint
// credentials, so "could not check" is not "go ahead".
//
// It is separate from allowOrRefuse because that writes the house JSON envelope,
// and an OAuth client reads RFC 6749's.
func oauthAllow(ctx context.Context, w http.ResponseWriter, l *ratelimit.Limiter, key string) bool {
	t, err := l.Take(ctx, key)
	if err != nil {
		// Logged here, at the boundary. The cause may name the database, so
		// the client hears only server_error.
		slog.ErrorContext(ctx, "oauth rate limit could not be checked; refusing", "error", err)
		oauthError(w, http.StatusInternalServerError, "server_error", "")
		return false
	}
	if !t.Allowed {
		secs := max(1, int(math.Ceil(t.RetryAfter.Seconds())))
		w.Header().Set("Retry-After", strconv.Itoa(secs))
		oauthError(w, http.StatusTooManyRequests, "temporarily_unavailable", "too many requests; try again later")
		return false
	}
	return true
}

// oauthError writes an error as RFC 6749 section 5.2 shapes it:
// {"error": code, "error_description": desc}, uncacheable. desc is fixed text and
// must never hold a token, code, verifier, handle or hash; leave it empty to
// send none.
func oauthError(w http.ResponseWriter, status int, code, desc string) {
	body := map[string]string{"error": code}
	if desc != "" {
		body["error_description"] = desc
	}
	h := w.Header()
	h.Set("Content-Type", "application/json")
	h.Set("Cache-Control", "no-store")
	h.Set("Pragma", "no-cache")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		slog.Warn("oauth error body could not be written", "error", err)
	}
}

// LogConnectionsNotice writes the one startup line about MCP connections, when
// they are effective (the switch is on and BASE_URL is usable); otherwise it
// writes nothing.
//
// Every OAuth rate limit and the pending-request caps are keyed by the visitor's
// address as ClientAddress decides it. With TRUSTED_PROXIES empty that is the
// connecting address, which behind a reverse proxy is the proxy's, so the limits
// are instance-wide; the line says so, so an operator who sees it knows what
// the limits count and what to set. With proxies listed, the visitor is found
// behind them and the line says that instead.
func (s *Server) LogConnectionsNotice(ctx context.Context, log *slog.Logger) {
	if !s.connectionsEffective(ctx) {
		return
	}
	if len(s.cfg.TrustedProxies) == 0 {
		log.InfoContext(ctx, "MCP connections are on: their rate limits and pending-request caps are keyed by the connecting address, "+
			"which behind a reverse proxy is the proxy's address, so they are shared by every user; "+
			"set TRUSTED_PROXIES to your proxies so each visitor is counted by their own address")
		return
	}
	log.InfoContext(ctx, "MCP connections are on: their rate limits and pending-request caps are keyed by the visitor's address, "+
		"found through the proxies listed in TRUSTED_PROXIES")
}
