package server

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// scopesTheRouterGives measures, from the router and nothing else, which scopes
// an API key owned by role can use: for every route its own middleware admits
// that role's key to, the smallest scope set that gets through. It reuses the
// middleware chain the OpenAPI auth probe runs (probeIgnored, minimalScopes),
// so it sees exactly what a request would.
//
// A route that admits a key holding no scope at all (GET /me) needs nothing and
// contributes nothing; a route that refuses machine credentials outright
// (/me/api-keys, /me/password) contributes nothing either.
func scopesTheRouterGives(t *testing.T, role user.Role) []string {
	t.Helper()
	keys := map[string]probeKey{}
	routes := walkRouter(t, routeOnlyServer(keys))

	var all []string
	for _, sc := range auth.All() {
		all = append(all, sc.String())
	}

	used := map[string]bool{}
	n := 0
	for _, r := range routes {
		var chain []func(http.Handler) http.Handler
		guest := false
		for _, m := range r.mws {
			name := funcName(m)
			switch {
			case slices.ContainsFunc(probeIgnored, func(s string) bool { return strings.Contains(name, s) }):
			case strings.Contains(name, ".requireTicketAccess"), strings.Contains(name, ".requireSignedInOrGuestsEnabled"):
			case strings.Contains(name, ".catalogueScope"):
				// Runs: it is the scope a key needs for the catalogue (C-06),
				// and it needs nothing from the server it is a method of.
				chain = append(chain, m)
			case strings.Contains(name, "internal/middleware.GuestAuth"):
				guest = true
			case strings.Contains(name, "internal/middleware."):
				chain = append(chain, m)
			default:
				t.Fatalf("%s %s: the probe does not know middleware %s", r.method, r.path, name)
			}
		}
		if guest {
			continue
		}
		admits := func(header, value string) bool {
			reached := false
			var h http.Handler = http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached = true })
			for i := len(chain) - 1; i >= 0; i-- {
				h = chain[i](h)
			}
			req := httptest.NewRequest(r.method, "/", nil)
			req.Header.Set(header, value)
			h.ServeHTTP(httptest.NewRecorder(), req)
			return reached
		}
		keyFor := func(scopes []string) bool {
			n++
			raw := fmt.Sprintf("role-scope-key-%d", n)
			keys[auth.HashToken(raw)] = probeKey{role, scopes}
			return admits("Authorization", apiKeyPrefix+raw)
		}
		if !admits("X-Probe-Session", string(role)+":mfa") || !keyFor(all) {
			continue
		}
		for _, sc := range minimalScopes(all, keyFor) {
			used[sc] = true
		}
	}
	out := make([]string, 0, len(used))
	for sc := range used {
		out = append(out, sc)
	}
	sort.Strings(out)
	return out
}

// offeredWithoutARoute are scopes the catalogue still offers although no route
// a key can reach asks for them. settings:write is the one: since 1.3.0 no
// setting, logo, icon or status is machine-writable (C-04, R-4), so the scope
// opens nothing. It is kept offered, and a stored key that holds it keeps
// working, because taking a scope out of the catalogue is a separate, announced
// change (users:write went the same way: accepted, no longer offered), and the
// owner has not made it. The router test names it here instead of dropping the
// direction of the check; a scope added to this list without a decision
// fails review, not the build.
var offeredWithoutARoute = map[user.Role][]string{
	user.RoleAdmin: {"settings:write"},
}

func offeredTo(role user.Role) []string {
	var out []string
	for _, sc := range auth.ScopesForRole(string(role)) {
		out = append(out, sc.String())
	}
	sort.Strings(out)
	return out
}

// A key's scopes can never exceed its owner's role (#450). auth.ScopesForRole
// is the table that decides which scopes a key may carry; this derives the same
// answer from the router and fails when they differ in either direction.
//
// The case it exists for: a scope only admin routes use being offered to staff
// or a requester. Scopes narrow rather than grant, so such a key would still be
// refused every admin route, but a credential that looks like it can edit users
// and cannot is a trap, and the next route someone loosens to staff would turn
// it live.
//
// The other direction matters too. A scope the router uses for staff but the
// table omits is a key that cannot be given the access its owner has.
func TestScopesForRole_MatchTheRouter(t *testing.T) {
	for _, role := range []user.Role{user.RoleAdmin, user.RoleStaff} {
		t.Run(string(role), func(t *testing.T) {
			// Scopes that gate a parameter, not a route, are invisible to the
			// router walk; parameterScopes names them (parameter_scopes_test.go).
			derived := append(scopesTheRouterGives(t, role), parameterScopesFor(role)...)
			offered := offeredTo(role)

			for _, sc := range offered {
				if !slices.Contains(derived, sc) && !slices.Contains(offeredWithoutARoute[role], sc) {
					t.Errorf("%s is offered to %s keys, but no route a %s key can reach needs it", sc, role, role)
				}
			}
			for _, sc := range offeredWithoutARoute[role] {
				if slices.Contains(derived, sc) {
					t.Errorf("%s is listed in offeredWithoutARoute but a %s key now needs it for a route; remove it from the list", sc, role)
				}
			}
			for _, sc := range derived {
				if !slices.Contains(offered, sc) {
					t.Errorf("a %s key needs %s to reach a route, but auth.ScopesForRole does not offer it", role, sc)
				}
			}
		})
	}
}

// A requester can never own a key (#450, 2026-10-16), whatever scopes the
// router would let one use. The table offers them nothing, and the router
// derivation above is not applied to them: it would say tickets:read|write,
// which is what an existing requester key can still do, not what a new one may
// be given.
func TestScopesForRole_RequesterGetsNone(t *testing.T) {
	if got := offeredTo(user.RoleUser); len(got) != 0 {
		t.Errorf("a requester is offered %v; requesters never own keys", got)
	}
}
