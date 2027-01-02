package server

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/capability"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/capability/captest"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// Invariant 0 (S1 design): factor changes are web-session only. Every route
// whose capability is AccountSecurity, and every path that names a factor
// (/mfa, /passkeys, end-unverified), answers 403 session_required to a machine
// credential: an API key and an OAuth client token. Pinned by walking the
// router, so a route added later that is not session only fails here.
//
// The three sign-in step endpoints are the exception by design: a person holds
// no session yet, or only a half-finished one, when they answer a second step.
// They are listed here, with the reason, and nowhere else.
var factorSessionOnlyExempt = map[string]string{
	"POST /api/v1/auth/local/mfa/verify":     "sign-in second step: anonymous or half signed in by design",
	"POST /api/v1/auth/local/passkey/start":  "sign-in second step: anonymous or half signed in by design",
	"POST /api/v1/auth/local/passkey/finish": "sign-in second step: anonymous or half signed in by design",
}

// accountSecurityKeys is the set of "METHOD path" keys the capability table
// gives AccountSecurity, with any "#variant" suffix dropped.
func accountSecurityKeys() map[string]bool {
	out := map[string]bool{}
	for k, caps := range captest.RouteCaps {
		base, _, _ := strings.Cut(k, "#")
		if slices.Contains(caps, capability.AccountSecurity) {
			out[base] = true
		}
	}
	return out
}

// namesAFactor reports whether a "METHOD path" key names a factor by its path.
func namesAFactor(key string) bool {
	_, path, _ := strings.Cut(key, " ")
	return strings.Contains(path, "/mfa") || strings.Contains(path, "/passkeys") || strings.Contains(path, "end-unverified")
}

func TestFactorRoutes_AreSessionOnly_RefusedToMachineCredentials(t *testing.T) {
	const rawKey = "factor-session-only-probe-key"
	keys := map[string]probeKey{auth.HashToken(rawKey): {role: user.RoleAdmin, scopes: allProbeScopes()}}
	s := routeOnlyServer(keys)
	token, err := auth.IssueAccessToken(auth.OAuthClient{ClientID: "probe", Scopes: allProbeScopes()}, allProbeScopes(), probeJWTSecret)
	require.NoError(t, err)
	credentials := map[string]string{
		"an API key":            apiKeyPrefix + rawKey,
		"an OAuth client token": bearerPrefix + token,
	}

	walked := walkRouter(t, s)
	capKeys := accountSecurityKeys()
	targets := map[string]walkedRoute{}
	for key, r := range walked {
		if _, exempt := factorSessionOnlyExempt[key]; exempt {
			continue
		}
		if capKeys[key] || namesAFactor(key) {
			targets[key] = r
		}
	}
	for key := range factorSessionOnlyExempt {
		_, ok := walked[key]
		require.True(t, ok, "exempt route %s is not registered: the exemption list is stale", key)
	}
	for _, must := range []string{"POST /api/v1/me/mfa/enroll", "DELETE /api/v1/me/passkeys/{id}", "POST /api/v1/me/sessions/end-unverified"} {
		_, ok := targets[must]
		require.True(t, ok, "%s is not in the session-only set", must)
	}
	require.Len(t, targets, 10)

	for name, cred := range credentials {
		for key, r := range targets {
			path := routePlaceholder.ReplaceAllString(r.path, "probe")
			req := httptest.NewRequest(r.method, path, nil)
			req.Header.Set("Authorization", cred)
			rr := httptest.NewRecorder()
			s.ServeHTTP(rr, req)
			require.Equal(t, http.StatusForbidden, rr.Code, "%s with %s: %s", key, name, rr.Body.String())
			// An OAuth client is a staff-role identity, so the admin router's role
			// check refuses it before the session-only check is reached: the same
			// 403 under another code (TestAdminCreateAPIKey_NoMachineCredentialCanCreateAnyKey).
			want := "session_required"
			if name == "an OAuth client token" && strings.HasPrefix(r.path, "/api/v1/admin/") {
				want = "forbidden"
			}
			require.Equal(t, want, cleanupErrorCode(t, rr), "%s with %s", key, name)
		}
	}
}

// allProbeScopes is every scope, the two writes no longer offered included (as
// allScopes does), so a machine credential is refused by the session-only rule
// and by nothing narrower.
func allProbeScopes() []string {
	var out []string
	for _, sc := range auth.All() {
		out = append(out, sc.String())
	}
	return append(out, "users:write", "settings:write")
}

// No /api/v1 route is reachable on /mcp (Invariant 0). The root mux sends /mcp
// and /mcp/ to the MCP handler and /api/ to the server, so an API route must
// never reach the MCP handler, and the MCP paths must never reach the server.
func TestFactorRoutes_NoAPIRouteIsReachableOnMCP(t *testing.T) {
	const rawKey = "mcp-isolation-probe-key"
	keys := map[string]probeKey{auth.HashToken(rawKey): {role: user.RoleAdmin, scopes: allProbeScopes()}}
	s := routeOnlyServer(keys)
	mcpHits := 0
	mcp := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { mcpHits++; w.WriteHeader(http.StatusTeapot) })
	mux := NewRootMux(s, mcp, http.NotFoundHandler())

	for key, r := range walkRouter(t, s) {
		if !strings.HasPrefix(r.path, "/api/") {
			continue
		}
		path := routePlaceholder.ReplaceAllString(r.path, "probe")
		req := httptest.NewRequest(r.method, path, nil)
		req.Header.Set("Authorization", apiKeyPrefix+rawKey)
		mux.ServeHTTP(httptest.NewRecorder(), req)
		require.Zero(t, mcpHits, "%s was served by the MCP handler", key)
	}
	require.Zero(t, mcpHits)

	for _, p := range []string{"/mcp", "/mcp/", "/mcp/sse", "/mcp/message"} {
		before := mcpHits
		mux.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, p, nil))
		require.Equal(t, before+1, mcpHits, "%s did not reach the MCP handler", p)
	}
}
