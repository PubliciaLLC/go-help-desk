package server_test

// The OAuth endpoints of MCP connections (F4). Whether connections are on is
// read from the settings. A setting that cannot be read is a fault: the OAuth
// router answers 500 server_error and the consent routes 500 internal_error,
// each logged. It is not "off", which is the 404 (or the unavailable page) an
// administrator's decision gets. Revoke does not decide anything on that switch,
// so it keeps working.

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
)

// setConnectionsOn turns the connections switch on. The other gates (the base
// URL, MCP itself) are the harness's defaults.
func setConnectionsOn(t *testing.T, h *harness) {
	t.Helper()
	require.NoError(t, h.adminSvc.SetBool(context.Background(), admin.KeyMCPConnectionsEnabled, true))
}

// requireOAuthFault is the OAuth router's answer to a fault.
func requireOAuthFault(t *testing.T, rr *httptest.ResponseRecorder, what string) {
	t.Helper()
	res := rr.Result()
	body := readBody(t, res)
	require.Equal(t, http.StatusInternalServerError, res.StatusCode, "%s: %s", what, body)
	require.Contains(t, body, "server_error", what)
	require.NotContains(t, body, "not_found", what)
	require.Empty(t, res.Header.Get("Location"), what)
	require.Empty(t, res.Header.Get("Set-Cookie"), what)
}

func TestOAuth_AnUnreadableConnectionsSwitchIs500(t *testing.T) {
	for _, key := range []string{admin.KeyMCPConnectionsEnabled, admin.KeyMCPEnabled} {
		t.Run(key, func(t *testing.T) {
			h, cleanup := newHarness(t)
			defer cleanup()
			setConnectionsOn(t, h)

			// Healthy first: the metadata document is served.
			healthy := h.oauth(t, oauthReq{path: "/.well-known/oauth-authorization-server"})
			require.Equal(t, http.StatusOK, healthy.Code, healthy.Body.String())

			f := failSettings(h, key)
			for _, c := range []oauthReq{
				{path: "/.well-known/oauth-authorization-server"},
				{path: "/.well-known/oauth-protected-resource/mcp"},
				{method: http.MethodPost, path: "/oauth/register", contentType: "application/json", body: "{}"},
				{method: http.MethodPost, path: "/oauth/token", contentType: "application/x-www-form-urlencoded", body: "grant_type=refresh_token"},
				{method: http.MethodGet, path: "/oauth/token"},
				{method: http.MethodGet, path: "/oauth/authorize"},
			} {
				rr := h.oauth(t, c)
				requireOAuthFault(t, rr, c.method+" "+c.path)
			}
			require.Positive(t, f.hits)

			// The consent routes answer the fault as the server's own 500.
			rr := h.oauth(t, oauthReq{method: http.MethodPost, path: "/api/v1/connect/request", contentType: "application/json", body: "{}"})
			require.Equal(t, http.StatusInternalServerError, rr.Code, rr.Body.String())
			require.NotContains(t, rr.Body.String(), "unavailable")
		})
	}
}

func TestOAuth_AnUnreadableAllowListIs500(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	setConnectionsOn(t, h)
	failSettings(h, admin.KeyMCPConnectionRedirectHosts)

	rr := h.oauth(t, oauthReq{method: http.MethodPost, path: "/oauth/register", contentType: "application/json", body: "{}"})
	requireOAuthFault(t, rr, "register")
	rr = h.oauth(t, oauthReq{path: "/oauth/authorize?response_type=code"})
	requireOAuthFault(t, rr, "authorize")
}

// A value that does not parse is the setting someone must fix: the endpoints
// stay "unavailable", as they did, and the answer is not a server fault.
func TestOAuth_ADamagedAllowListStaysUnavailable(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	setConnectionsOn(t, h)
	require.NoError(t, h.adminSvc.SetString(context.Background(), admin.KeyMCPConnectionRedirectHosts, "not a list"))

	rr := h.oauth(t, oauthReq{method: http.MethodPost, path: "/oauth/register", contentType: "application/json", body: "{}"})
	require.Equal(t, http.StatusNotFound, rr.Code, rr.Body.String())
	require.True(t, strings.Contains(rr.Body.String(), "not_found"))
}

// Revoke decides nothing on the connections switch, so it answers as it did.
func TestOAuth_RevokeKeepsWorkingWhenTheSwitchCannotBeRead(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	setConnectionsOn(t, h)
	failSettings(h, admin.KeyMCPConnectionsEnabled, admin.KeyMCPEnabled)

	rr := h.oauth(t, oauthReq{method: http.MethodPost, path: "/oauth/revoke", contentType: "application/x-www-form-urlencoded", body: "token=nothing"})
	require.NotEqual(t, http.StatusInternalServerError, rr.Code, rr.Body.String())
}
