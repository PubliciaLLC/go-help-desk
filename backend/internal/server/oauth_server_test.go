package server_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/config"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/server"
)

// The helpers the OAuth endpoint tests share. They go through server.NewRootMux,
// the mux main builds, so a path that works here works in production.

// stub is a handler that says which one answered.
func stub(name string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Stub", name)
		_, _ = io.WriteString(w, name)
	})
}

// rootMux is the production mux over the harness server, with stand-ins for the
// MCP handler and the SPA.
func (h *harness) rootMux() http.Handler {
	return server.NewRootMux(h.srv, stub("mcp"), stub("spa"))
}

// connectionsOn switches the administrator's setting on. BASE_URL in the
// harness is http://localhost:8080: usable (loopback http).
func connectionsOn(t *testing.T, h *harness) {
	t.Helper()
	require.NoError(t, h.adminSvc.SetBool(context.Background(), admin.KeyMCPConnectionsEnabled, true))
}

// oauthReq is one request to the root mux.
type oauthReq struct {
	method, path, body, contentType, remote string
	header                                  map[string]string
}

func (h *harness) oauth(t *testing.T, q oauthReq) *httptest.ResponseRecorder {
	t.Helper()
	if q.method == "" {
		q.method = http.MethodGet
	}
	req := httptest.NewRequest(q.method, q.path, strings.NewReader(q.body))
	if q.contentType != "" {
		req.Header.Set("Content-Type", q.contentType)
	}
	if q.remote != "" {
		req.RemoteAddr = q.remote
	}
	for k, v := range q.header {
		req.Header.Set(k, v)
	}
	rr := httptest.NewRecorder()
	h.rootMux().ServeHTTP(rr, req)
	return rr
}

func jsonOf(t *testing.T, rr *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var m map[string]any
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &m), "body: %s", rr.Body.String())
	return m
}

// withBaseURL is newHarnessCfg with a BASE_URL.
func harnessWithBaseURL(t *testing.T, baseURL string) (*harness, func()) {
	t.Helper()
	return newHarnessCfg(t, 0, "", func(c *config.Config) { c.BaseURL = baseURL })
}

// The paths of the root mux. Both the MCP paths and the OAuth ones must reach
// their handler, and the OAuth paths must never fall through to the SPA.
func TestRootMux_Paths(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)

	cases := []struct {
		name       string
		method     string
		path       string
		wantStatus int
		wantStub   string // X-Stub header; "" for srv itself
		wantBody   string // substring
	}{
		{"mcp", "GET", "/mcp", 200, "mcp", ""},
		{"mcp slash", "GET", "/mcp/", 200, "mcp", ""},
		{"mcp sse", "GET", "/mcp/sse", 200, "mcp", ""},
		{"api", "GET", "/api/v1/site", 200, "", "Go Help Desk"},
		{"health", "GET", "/health", 200, "", ""},
		{"spa root", "GET", "/", 200, "spa", ""},
		{"spa route", "GET", "/login", 200, "spa", ""},
		{"prm root", "GET", "/.well-known/oauth-protected-resource", 200, "", "resource"},
		{"prm mcp", "GET", "/.well-known/oauth-protected-resource/mcp", 200, "", "resource"},
		{"as metadata", "GET", "/.well-known/oauth-authorization-server", 200, "", "issuer"},
		{"register wrong method", "GET", "/oauth/register", 405, "", "error"},
		{"unknown oauth path", "GET", "/oauth/nothing", 404, "", "not_found"},
		{"unknown well-known path", "GET", "/.well-known/nothing", 404, "", "not_found"},
		{"oauth root", "GET", "/oauth/", 404, "", "not_found"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rr := h.oauth(t, oauthReq{method: tc.method, path: tc.path})
			require.Equal(t, tc.wantStatus, rr.Code, rr.Body.String())
			require.Equal(t, tc.wantStub, rr.Header().Get("X-Stub"))
			require.Contains(t, rr.Body.String(), tc.wantBody)
		})
	}

	// "/oauth" without the slash is the mux's own redirect to "/oauth/", which
	// is a 404; what matters is that it is never the SPA shell.
	rr := h.oauth(t, oauthReq{path: "/oauth"})
	require.NotEqual(t, "spa", rr.Header().Get("X-Stub"))
	require.Contains(t, []int{http.StatusNotFound, http.StatusMovedPermanently, http.StatusTemporaryRedirect, http.StatusPermanentRedirect}, rr.Code,
		"a redirect to /oauth/ or a 404, never a 200 shell")
	if rr.Code != http.StatusNotFound {
		require.Equal(t, "/oauth/", rr.Header().Get("Location"))
	}
}

// OAuth answers get the outer stack every root handler gets.
func TestOAuthHandler_OuterStack(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)

	rr := h.oauth(t, oauthReq{path: "/.well-known/oauth-authorization-server"})
	require.Equal(t, 200, rr.Code)
	hd := rr.Header()
	require.Equal(t, "nosniff", hd.Get("X-Content-Type-Options"))
	require.Equal(t, "DENY", hd.Get("X-Frame-Options"))
	require.NotEmpty(t, hd.Get("Content-Security-Policy"))
	require.Equal(t, "application/json", hd.Get("Content-Type"))
}

// A cookie sent to the root OAuth endpoints is ignored: they answer the same.
func TestOAuthHandler_IgnoresCookies(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)

	plain := h.oauth(t, oauthReq{path: "/.well-known/oauth-authorization-server"})
	cookie := h.oauth(t, oauthReq{path: "/.well-known/oauth-authorization-server",
		header: map[string]string{"Cookie": "ghd_session=whatever", "Origin": "https://evil.example"}})
	require.Equal(t, plain.Code, cookie.Code)
	require.Equal(t, plain.Body.String(), cookie.Body.String())
}

// The SPA handler refuses the OAuth and discovery prefixes the way it refuses
// /api/ and /mcp/: a wrong path is a 404, not the HTML shell.
func TestSPA_RefusesOAuthPaths(t *testing.T) {
	spa := server.NewSPAHandler(fstest.MapFS{
		"index.html": &fstest.MapFile{Data: []byte("<html>SHELL</html>")},
	}, nil, "http://localhost:8080")
	for _, path := range []string{
		"/oauth/", "/oauth/register", "/oauth/anything/else",
		"/.well-known/", "/.well-known/oauth-authorization-server", "/.well-known/x",
		"/api/v1/x", "/mcp/sse", // the lines that already existed
	} {
		t.Run(path, func(t *testing.T) {
			rr := httptest.NewRecorder()
			spa.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, path, nil))
			require.Equal(t, http.StatusNotFound, rr.Code)
			require.NotContains(t, rr.Body.String(), "SHELL")
		})
	}

	// And an ordinary route still gets the shell.
	rr := httptest.NewRecorder()
	spa.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/tickets/1", nil))
	require.Equal(t, http.StatusOK, rr.Code)
	require.Contains(t, rr.Body.String(), "SHELL")
}

// CORS: every OAuth route but authorize answers any origin, never with
// credentials, and answers a preflight.
func TestOAuthCORS(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)

	t.Run("simple request", func(t *testing.T) {
		rr := h.oauth(t, oauthReq{path: "/.well-known/oauth-authorization-server", header: map[string]string{"Origin": "https://inspector.example"}})
		require.Equal(t, "*", rr.Header().Get("Access-Control-Allow-Origin"))
		require.Empty(t, rr.Header().Get("Access-Control-Allow-Credentials"))
	})
	t.Run("preflight", func(t *testing.T) {
		for _, path := range []string{"/oauth/register", "/oauth/token", "/oauth/revoke", "/.well-known/oauth-protected-resource/mcp"} {
			rr := h.oauth(t, oauthReq{method: http.MethodOptions, path: path, header: map[string]string{
				"Origin": "https://inspector.example", "Access-Control-Request-Method": "POST",
			}})
			require.Equal(t, http.StatusNoContent, rr.Code, path)
			hd := rr.Header()
			require.Equal(t, "*", hd.Get("Access-Control-Allow-Origin"), path)
			require.Equal(t, "GET, POST", hd.Get("Access-Control-Allow-Methods"), path)
			require.Equal(t, "Content-Type, Authorization, MCP-Protocol-Version", hd.Get("Access-Control-Allow-Headers"), path)
			require.Equal(t, "600", hd.Get("Access-Control-Max-Age"), path)
			require.Empty(t, hd.Get("Access-Control-Allow-Credentials"), path)
		}
	})
	t.Run("not on authorize", func(t *testing.T) {
		for _, method := range []string{http.MethodGet, http.MethodOptions} {
			rr := h.oauth(t, oauthReq{method: method, path: "/oauth/authorize", header: map[string]string{"Origin": "https://evil.example"}})
			require.Empty(t, rr.Header().Get("Access-Control-Allow-Origin"), method)
			require.Empty(t, rr.Header().Get("Access-Control-Allow-Methods"), method)
		}
	})
	// "Not on /mcp" is TestOAuthCORS_NotOnTheRealMCPChain, which goes through
	// the real ProtectMCP chain; a stub proved nothing.
}
