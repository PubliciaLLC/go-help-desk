package server

import (
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/maintenance"
)

var routeParam = regexp.MustCompile(`\{[^}]*\}`)

// TestMaintenance_EveryRouteOfTheRealRouterAnswers503: every route the real /api
// router registers, for the method it is registered under, answers 503 in
// maintenance. The list comes from the router itself, so a route added later is
// covered without a change here.
func TestMaintenance_EveryRouteOfTheRealRouterAnswers503(t *testing.T) {
	routes := walkRouter(t, routeOnlyServer(map[string]probeKey{}))
	require.NotEmpty(t, routes)
	h := maintenance.Handler(maintenance.Options{})

	check := func(method, path string) {
		t.Helper()
		req := httptest.NewRequest(method, path, nil)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		require.Equal(t, http.StatusServiceUnavailable, rec.Code, "%s %s", method, path)
	}
	for key := range routes {
		method, pattern, _ := strings.Cut(key, " ")
		check(method, routeParam.ReplaceAllString(pattern, "1"))
	}
	// The routes the design names, whatever the router lists.
	check(http.MethodGet, "/api/v1/setup/status")
	check(http.MethodPost, "/api/v1/setup")
	check(http.MethodPost, "/api/v1/auth/local/login")
	check(http.MethodGet, "/api/v1/guest/tickets")
	check(http.MethodPost, "/mcp")
	check(http.MethodPost, "/oauth/token")
}
