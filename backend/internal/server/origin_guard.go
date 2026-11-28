package server

import (
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
)

// samlACSPath is the one route the guard does not cover: the identity
// provider's sign-in form posts the assertion there from its own origin, and
// the request is authenticated by the signed assertion, not by a cookie.
const samlACSPath = "/api/v1/auth/saml/acs"

const (
	// originSeenMax bounds what the guard remembers about refusals.
	originSeenMax = 32
	// originWarnEvery is the least time between two log records for one origin.
	originWarnEvery = time.Minute
	// originRecentFor and originRecentMax are what recentRefusals reports.
	originRecentFor = 24 * time.Hour
	originRecentMax = 5
	// originReceivedMax is how much of a caller's header the refusal repeats.
	originReceivedMax = 200
)

// originSeen is what the guard remembers about one refused origin.
type originSeen struct {
	Received string
	Count    int
	Last     time.Time
	logged   time.Time // when a WARN last named it
}

// originGuard refuses a request that a browser made on another site's behalf,
// before authentication, the same for every caller (DESIGN: API hardening ->
// One request policy -> 1).
//
// A signed-in browser's cookie is SameSite=Lax, which stops other sites and
// not other origins on the same site: a page on a sibling subdomain, or on
// another port of the same host, sends the cookie with a "simple" cross-origin
// POST (text/plain, a multipart form) and the server would run it.
//
// The rule, for every request it covers:
//   - an Origin header, if present, must be the origin of BASE_URL (any
//     method, any caller; "null" is refused);
//   - a method other than GET, HEAD and OPTIONS with no Origin but a
//     Sec-Fetch-Site must have it say same-origin or none;
//   - a request with neither passes: SDKs, curl, scripts, which cannot be made
//     to forge a browser's request in the first place.
//
// It is a value owned by Server, with its own memory of refusals, so there is
// no package state. It covers /api/ (buildRouter, which also runs it for an
// unrouted path, a 404 or a 405) and every route behind ProtectMCP. H6's
// /oauth/* and /.well-known/* sit outside it by design: they read no cookie
// and are called cross-origin by their clients.
type originGuard struct {
	policy   originPolicy
	expected string

	// now is the clock; tests move it.
	now func() time.Time

	mu   sync.Mutex
	seen map[string]originSeen
}

func newOriginGuard(baseURL string) *originGuard {
	p := newOriginPolicy(baseURL)
	expected := p.want
	if expected == "" {
		// No usable origin, so every request that carries one is refused; say
		// what BASE_URL was, as written, so the operator can see why.
		expected = baseURL
		if strings.TrimSpace(baseURL) == "" {
			expected = "(BASE_URL is not set)"
		}
		if u, err := url.Parse(baseURL); err == nil && u.Scheme != "" && u.Host != "" {
			expected = u.Scheme + "://" + u.Host
		}
	}
	return &originGuard{policy: p, expected: expected, now: time.Now, seen: map[string]originSeen{}}
}

func (g *originGuard) wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if received, refused := g.refuses(r); refused {
			g.note(received, r)
			Error(w, http.StatusForbidden, "origin_not_allowed", fmt.Sprintf(
				"This request came from %s, but this help desk is configured as %s. "+
					"If that is not the address in your browser, the administrator must set BASE_URL to it.",
				received, g.expected))
			return
		}
		next.ServeHTTP(w, r)
	})
}

// refuses reports whether r is refused and, if so, what to say it came from:
// the Origin it carried, or the Sec-Fetch-Site that gave it away.
func (g *originGuard) refuses(r *http.Request) (received string, refused bool) {
	if r.Method == http.MethodPost && r.URL.Path == samlACSPath {
		return "", false
	}
	if origin, present := r.Header["Origin"]; present {
		if g.policy.allows(r.Header) {
			return "", false
		}
		return sanitizeReceived(strings.Join(origin, ", ")), true
	}
	if !safeMethod(r.Method) {
		if site, present := r.Header["Sec-Fetch-Site"]; present {
			v := strings.Join(site, ", ")
			if v != "same-origin" && v != "none" {
				return sanitizeReceived("Sec-Fetch-Site: " + v), true
			}
		}
	}
	return "", false
}

func safeMethod(m string) bool {
	return m == http.MethodGet || m == http.MethodHead || m == http.MethodOptions
}

// sanitizeReceived makes what a caller sent fit to repeat in a message and a
// log line: no control characters, at most originReceivedMax bytes.
func sanitizeReceived(s string) string {
	s = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, s)
	if len(s) > originReceivedMax {
		s = s[:originReceivedMax]
	}
	return strings.ToValidUTF8(s, "")
}

// note counts a refusal and, at most once a minute per received value, logs it.
// The memory is bounded: at originSeenMax entries the one longest quiet goes.
func (g *originGuard) note(received string, r *http.Request) {
	now := g.now()
	g.mu.Lock()
	e, known := g.seen[received]
	if !known && len(g.seen) >= originSeenMax {
		oldest, first := "", true
		for k, v := range g.seen {
			if first || v.Last.Before(g.seen[oldest].Last) {
				oldest, first = k, false
			}
		}
		delete(g.seen, oldest)
	}
	e.Received, e.Count, e.Last = received, e.Count+1, now
	warn := e.logged.IsZero() || now.Sub(e.logged) >= originWarnEvery
	if warn {
		e.logged = now
	}
	g.seen[received] = e
	g.mu.Unlock()

	if warn {
		slog.Warn("origin refused",
			"received", received, "expected", g.expected,
			"method", r.Method, "path", r.URL.Path)
	}
}

// recentRefusals lists up to five origins refused in the last 24 hours, most
// refused first: what the administrator's security warning shows, so someone
// who can still sign in from the right address sees that others cannot. Kept
// in memory per process.
func (g *originGuard) recentRefusals(now time.Time) []originSeen {
	g.mu.Lock()
	var out []originSeen
	for _, e := range g.seen {
		if now.Sub(e.Last) <= originRecentFor {
			out = append(out, e)
		}
	}
	g.mu.Unlock()
	slices.SortFunc(out, func(a, b originSeen) int {
		if a.Count != b.Count {
			return b.Count - a.Count
		}
		return b.Last.Compare(a.Last)
	})
	if len(out) > originRecentMax {
		out = out[:originRecentMax]
	}
	return out
}
