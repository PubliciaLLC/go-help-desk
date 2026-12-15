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

// samlACSPath and samlSLOPath are the two routes the guard does not cover. The
// identity provider's sign-in form posts the assertion to the first from its
// own origin, and the request is authenticated by the signed assertion, not by
// a cookie. The second is a landing for single-logout requests that reads
// nothing and answers a constant redirect.
const (
	samlACSPath = "/api/v1/auth/saml/acs"
	samlSLOPath = "/api/v1/auth/saml/slo"
)

const (
	// originSeenMax bounds what the guard remembers about refusals.
	originSeenMax = 32
	// originWarnEvery is the least time between two log records for one origin.
	originWarnEvery = time.Minute
	// originRecentFor and originRecentMax are what recentRefusals reports.
	originRecentFor = 24 * time.Hour
	originRecentMax = 5
	// originReceivedMax is how much of a caller's header the refusal repeats,
	// and the longest value the guard will remember.
	originReceivedMax = 200
	// loggedMax bounds the record of which values have had a WARN this minute.
	loggedMax = 64
)

// originKind says what an originSeen entry holds, so a page can word it:
// an origin is something the caller claimed to be, a fetch site is what the
// browser's own Sec-Fetch-Site header said. Neither is verified.
type originKind string

const (
	originKindOrigin    originKind = "origin"
	originKindFetchSite originKind = "fetch_site"
)

// originSeen is what the guard remembers about one refused origin.
type originSeen struct {
	Received string
	Kind     originKind
	Count    int
	Last     time.Time
}

// refusal is why a request was refused. text is what the message and the log
// repeat, as the caller sent it; key is what the guard remembers it as, and
// is "" for a value that is not worth remembering: anything that is not an
// origin a browser could have sent (a stranger can put any text in an Origin
// header, and an administrator's page must not repeat it as if it were a
// finding).
type refusal struct {
	text string
	key  string
	kind originKind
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
// unrouted path, a 404 or a 405) and every route behind ProtectMCP. The OAuth
// /oauth/* and /.well-known/* sit outside it by design: they read no cookie
// and are called cross-origin by their clients.
type originGuard struct {
	policy   originPolicy
	expected string

	// now is the clock; tests move it.
	now func() time.Time

	mu     sync.Mutex
	seen   map[string]originSeen
	logged map[string]time.Time // text -> when a WARN last named it
}

func newOriginGuard(baseURL string) *originGuard {
	p := newOriginPolicy(baseURL)
	expected := showOrigin(p.want)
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
	return &originGuard{policy: p, expected: expected, now: time.Now, seen: map[string]originSeen{}, logged: map[string]time.Time{}}
}

// accepted is the origin the guard lets browsers sign in from, as an operator
// would write BASE_URL (no default port), or "" when BASE_URL has none.
func (g *originGuard) accepted() string { return showOrigin(g.policy.want) }

// showOrigin is a canonical origin ("scheme://host:port", the port always
// present) as a person writes it: the default port for the scheme dropped.
// Comparison stays on the canonical form; this is only for display, so that a
// message does not suggest BASE_URL=https://host:443.
func showOrigin(canonical string) string {
	if strings.HasPrefix(canonical, "https://") {
		return strings.TrimSuffix(canonical, ":443")
	}
	return strings.TrimSuffix(canonical, ":80")
}

func (g *originGuard) wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if ref, refused := g.refuses(r); refused {
			received := ref.text
			g.note(ref, r)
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
func (g *originGuard) refuses(r *http.Request) (ref refusal, refused bool) {
	if r.Method == http.MethodPost && (r.URL.Path == samlACSPath || r.URL.Path == samlSLOPath) {
		return refusal{}, false
	}
	if origin, present := r.Header["Origin"]; present {
		if g.policy.allows(r.Header) {
			return refusal{}, false
		}
		raw := strings.Join(origin, ", ")
		ref = refusal{text: sanitizeReceived(raw)}
		// One Origin line that is an origin; two lines or anything else is
		// text, repeated back and not remembered.
		if len(origin) == 1 && len(raw) <= originReceivedMax {
			if canon, ok := canonicalOrigin(raw); ok {
				ref.key, ref.kind = showOrigin(canon), originKindOrigin
			}
		}
		return ref, true
	}
	if !safeMethod(r.Method) {
		if site, present := r.Header["Sec-Fetch-Site"]; present {
			v := strings.Join(site, ", ")
			if v != "same-origin" && v != "none" {
				ref = refusal{text: sanitizeReceived("Sec-Fetch-Site: " + v)}
				// The two values a browser sends for a cross-origin request; a
				// made-up value is text.
				if v == "cross-site" || v == "same-site" {
					ref.key, ref.kind = ref.text, originKindFetchSite
				}
				return ref, true
			}
		}
	}
	return refusal{}, false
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
//
// Only a value with a key is counted (see refusal). The memory is bounded: at
// originSeenMax entries the one with the fewest refusals goes, the longest
// quiet among equals, so a burst of one-off values cannot displace an origin
// that keeps coming back. The record of what has been logged is bounded too; if
// a flood of new values fills it with this minute's, the excess is not logged
// (requestLogger already writes a line for every request).
func (g *originGuard) note(ref refusal, r *http.Request) {
	now := g.now()
	g.mu.Lock()
	if ref.key != "" {
		e, known := g.seen[ref.key]
		if !known && len(g.seen) >= originSeenMax {
			var evict string
			var worst originSeen
			first := true
			for k, v := range g.seen {
				if first || v.Count < worst.Count || (v.Count == worst.Count && v.Last.Before(worst.Last)) {
					evict, worst, first = k, v, false
				}
			}
			delete(g.seen, evict)
		}
		e.Received, e.Kind, e.Count, e.Last = ref.key, ref.kind, e.Count+1, now
		g.seen[ref.key] = e
	}
	warn := false
	if last, ok := g.logged[ref.text]; ok && now.Sub(last) < originWarnEvery {
		// Already named this minute.
	} else {
		if len(g.logged) >= loggedMax {
			for k, t := range g.logged {
				if now.Sub(t) >= originWarnEvery {
					delete(g.logged, k)
				}
			}
		}
		if len(g.logged) < loggedMax {
			g.logged[ref.text] = now
			warn = true
		}
	}
	g.mu.Unlock()

	if warn {
		slog.Warn("origin refused",
			"received", ref.text, "expected", g.expected,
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
