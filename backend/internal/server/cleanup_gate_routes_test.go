package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/gorilla/sessions"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/config"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	authmw "github.com/publiciallc/go-help-desk/backend/internal/middleware"
)

// The allow-list, pinned verbatim. A restricted session may reach exactly these
// (method and path, with "/*" the one prefix entry). Widening it changes this
// test, and only this test, on purpose.
func TestCleanupOnlyAllow_IsPinned(t *testing.T) {
	require.Equal(t, []string{
		"GET /health",
		"GET /api/v1/site",
		"GET /api/v1/logo",
		"GET /api/v1/branding/*",
		"GET /api/v1/setup/status",
		"GET /api/v1/me",
		"POST /api/v1/me/sessions/end-unverified",
		"POST /api/v1/auth/local/logout",
		"POST /api/v1/auth/local/mfa/verify",
		"POST /api/v1/auth/local/passkey/start",
		"POST /api/v1/auth/local/passkey/finish",
		"POST /api/v1/guest/tickets",
		"GET /api/v1/guest/fields",
		"POST /api/v1/guest/resend",
		"GET /api/v1/guest/ticket",
		"POST /api/v1/guest/follow-up",
		"POST /api/v1/guest/replies",
		"POST /api/v1/guest/attachments",
		"GET /api/v1/guest/ccs",
		"POST /api/v1/guest/ccs",
		"DELETE /api/v1/guest/ccs/*",
	}, cleanupOnlyAllow())
}

// cleanupProbeStore is probeSessionStore for a restricted session: the
// session the probe presents is one the load would have flagged CleanupOnly.
type cleanupProbeStore struct{ probeSessionStore }

func (cleanupProbeStore) Get(r *http.Request, name string) (*sessions.Session, error) {
	s, err := probeSessionStore{}.Get(r, name)
	if err != nil || s.IsNew {
		return s, err
	}
	sd := s.Values[auth.SessionDataKey].(auth.SessionData)
	sd.CleanupOnly = true
	s.Values[auth.SessionDataKey] = sd
	return s, nil
}

// cleanupRouteServer is routeOnlyServer with the restricted-session store.
func cleanupRouteServer() *Server {
	lookup := authmw.APIKeyAuthFunc(func(context.Context, string) (auth.APIKey, user.User, error) {
		return auth.APIKey{}, user.User{}, errors.New("unknown key")
	})
	return New(&config.Config{JWTSecret: probeJWTSecret}, cleanupProbeStore{}, nil, &ticket.Service{},
		nil, nil, nil, nil, nil, nil, nil, nil, nil, lookup, probeOAuthClients{}, nil, nil, nil, nil)
}

var routePlaceholder = regexp.MustCompile(`\{[^}]*\}|\*`)

// cleanupAllowed is the expectation, written without the gate's own code: a
// "/*" entry admits any path under its prefix, every other entry is exact.
func cleanupAllowed(method, path string) bool {
	for _, e := range cleanupOnlyAllow() {
		m, p, _ := strings.Cut(e, " ")
		if m != method {
			continue
		}
		if prefix, ok := strings.CutSuffix(p, "/*"); ok {
			if strings.HasPrefix(path, prefix+"/") {
				return true
			}
			continue
		}
		if p == path {
			return true
		}
	}
	return false
}

// TestCleanupOnlyGate_EveryRouteOutsideTheAllowListIsRefused walks the router,
// and calls every registered route, with and without a restricted session. The
// gate runs before routing, so a placeholder for each parameter reaches it the
// same way a real id would. Routes on the allow-list must reach their handler,
// which the route-only server answers however it can; everything else must be
// refused with mfa_cleanup_required.
func TestCleanupOnlyGate_EveryRouteOutsideTheAllowListIsRefused(t *testing.T) {
	s := cleanupRouteServer()
	routes := walkRouter(t, s)
	require.Greater(t, len(routes), 100, "the walk found too few routes to mean anything")

	refused, allowed := 0, 0
	for _, r := range routes {
		path := routePlaceholder.ReplaceAllString(r.path, "probe")
		req := httptest.NewRequest(r.method, path, nil)
		req.Header.Set("X-Probe-Session", "staff:mfa")
		rr := httptest.NewRecorder()
		s.router.ServeHTTP(rr, req)

		code := cleanupErrorCode(t, rr)
		if cleanupAllowed(r.method, path) {
			allowed++
			require.NotEqual(t, "mfa_cleanup_required", code, "%s %s is on the allow-list but the gate refused it", r.method, path)
			continue
		}
		refused++
		require.Equal(t, http.StatusForbidden, rr.Code, "%s %s is outside the allow-list and was not refused", r.method, path)
		require.Equal(t, "mfa_cleanup_required", code, "%s %s is outside the allow-list and was not refused", r.method, path)
	}
	require.Greater(t, allowed, 0, "no route matched the allow-list, so the check did not run")
	require.Greater(t, refused, 100)
}

// cleanupErrorCode is the envelope's code, or "" when the body is not one.
func cleanupErrorCode(t *testing.T, rr *httptest.ResponseRecorder) string {
	t.Helper()
	var body struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &body); err != nil {
		return ""
	}
	return body.Error.Code
}

// TestCleanupOnlyAllow_GuestCCPrefixAdmitsOnlyTheRemoveRoute pins the one prefix
// entry of the allow-list (WP-10, M1). "DELETE /api/v1/guest/ccs/*" admits every
// DELETE under that prefix, so the only route the router serves under it must be
// the remove route; the gate itself is run here, not its expectation.
func TestCleanupOnlyAllow_GuestCCPrefixAdmitsOnlyTheRemoveRoute(t *testing.T) {
	gate := authmw.CleanupOnlyGate(cleanupOnlyAllow())
	served := gate(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }))
	cases := []struct {
		method, path string
		admitted     bool
	}{
		{http.MethodDelete, "/api/v1/guest/ccs/3f2a9c1e-0000-4000-8000-000000000001", true},
		{http.MethodGet, "/api/v1/guest/ccs/3f2a9c1e-0000-4000-8000-000000000001", false},
		{http.MethodPost, "/api/v1/guest/ccs/3f2a9c1e-0000-4000-8000-000000000001", false},
		{http.MethodPatch, "/api/v1/guest/ccs/3f2a9c1e-0000-4000-8000-000000000001", false},
		{http.MethodDelete, "/api/v1/guest/ccs", false},
		{http.MethodGet, "/api/v1/guest/ccs", true},
		{http.MethodPost, "/api/v1/guest/ccs", true},
	}
	// Nothing else is served under the prefix, so the prefix admits nothing else.
	var under []string
	for _, r := range walkRouter(t, cleanupRouteServer()) {
		if r.method == http.MethodDelete && strings.HasPrefix(r.path, "/api/v1/guest/ccs/") {
			under = append(under, r.path)
		}
	}
	sort.Strings(under)
	require.Equal(t, []string{"/api/v1/guest/ccs/{ccId}"}, under, "the prefix covers the remove route and no other")

	for _, tc := range cases {
		req := httptest.NewRequest(tc.method, tc.path, nil)
		req = req.WithContext(authmw.WithActor(req.Context(), &authmw.Actor{CleanupOnly: true}))
		rr := httptest.NewRecorder()
		served.ServeHTTP(rr, req)
		require.Equal(t, tc.admitted, rr.Code == http.StatusOK, "%s %s: %d", tc.method, tc.path, rr.Code)
	}
}
