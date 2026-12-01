package server_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
)

var prmPaths = []struct{ path, resource string }{
	{"/.well-known/oauth-protected-resource/mcp", "/mcp"},
	{"/.well-known/oauth-protected-resource/mcp/", "/mcp/"},
	{"/.well-known/oauth-protected-resource/mcp/sse", "/mcp/sse"},
	{"/.well-known/oauth-protected-resource", ""},
}

// Claude requires the resource to equal the URL the person entered, so each path
// names its own (E17).
func TestMetadata_ResourceFollowsPath(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	const issuer = "http://localhost:8080"

	for _, tc := range prmPaths {
		t.Run(tc.path, func(t *testing.T) {
			rr := h.oauth(t, oauthReq{path: tc.path})
			require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
			require.Equal(t, "no-store", rr.Header().Get("Cache-Control"))
			require.Equal(t, "*", rr.Header().Get("Access-Control-Allow-Origin"))
			require.Empty(t, rr.Header().Get("Access-Control-Allow-Credentials"))
			require.Equal(t, "application/json", rr.Header().Get("Content-Type"))
			require.Equal(t, map[string]any{
				"resource":                 issuer + tc.resource,
				"authorization_servers":    []any{issuer},
				"scopes_supported":         []any{"tickets:read", "tickets:write"},
				"bearer_methods_supported": []any{"header"},
				"resource_name":            "Go Help Desk",
			}, jsonOf(t, rr))
		})
	}

	// Only the four documents exist; a sibling path is not one of them.
	for _, path := range []string{
		"/.well-known/oauth-protected-resource/mcp/message",
		"/.well-known/oauth-protected-resource/other",
		"/.well-known/oauth-protected-resource/",
	} {
		rr := h.oauth(t, oauthReq{path: path})
		require.Equal(t, http.StatusNotFound, rr.Code, path)
	}
}

func TestMetadata_ResourceNameIsTheSiteName(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	require.NoError(t, h.adminSvc.SetString(context.Background(), admin.KeySiteName, "Acme Support"))

	rr := h.oauth(t, oauthReq{path: "/.well-known/oauth-protected-resource/mcp"})
	require.Equal(t, "Acme Support", jsonOf(t, rr)["resource_name"])
}

// Every key of the authorization server metadata, as DESIGN lists them, and two
// that must not be there.
func TestMetadata_AuthorizationServer(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	const issuer = "http://localhost:8080"

	rr := h.oauth(t, oauthReq{path: "/.well-known/oauth-authorization-server"})
	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
	require.Equal(t, "no-store", rr.Header().Get("Cache-Control"))
	require.Equal(t, "*", rr.Header().Get("Access-Control-Allow-Origin"))
	got := jsonOf(t, rr)
	require.Equal(t, map[string]any{
		"issuer":                                         issuer,
		"authorization_endpoint":                         issuer + "/oauth/authorize",
		"token_endpoint":                                 issuer + "/oauth/token",
		"registration_endpoint":                          issuer + "/oauth/register",
		"revocation_endpoint":                            issuer + "/oauth/revoke",
		"response_types_supported":                       []any{"code"},
		"grant_types_supported":                          []any{"authorization_code", "refresh_token"},
		"code_challenge_methods_supported":               []any{"S256"},
		"token_endpoint_auth_methods_supported":          []any{"none"},
		"revocation_endpoint_auth_methods_supported":     []any{"none"},
		"scopes_supported":                               []any{"tickets:read", "tickets:write"},
		"authorization_response_iss_parameter_supported": true,
	}, got)
	require.NotContains(t, got["grant_types_supported"], "client_credentials")
	require.NotContains(t, got, "client_id_metadata_document_supported")
}

// Nothing in the metadata comes from the request: a Host or a forwarded header
// an attacker sets must not reach the issuer or an endpoint.
func TestMetadata_FromBaseURLNotHost(t *testing.T) {
	h, cleanup := harnessWithBaseURL(t, "https://help.example.com:443/")
	defer cleanup()
	connectionsOn(t, h)

	evil := map[string]string{
		"Host":              "evil.example",
		"X-Forwarded-Host":  "evil.example",
		"X-Forwarded-Proto": "http",
		"Forwarded":         "host=evil.example;proto=http",
		"X-Forwarded-Port":  "9999",
	}
	for _, path := range []string{"/.well-known/oauth-authorization-server", "/.well-known/oauth-protected-resource/mcp"} {
		rr := h.oauth(t, oauthReq{path: path, header: evil})
		require.Equal(t, http.StatusOK, rr.Code)
		require.NotContains(t, rr.Body.String(), "evil.example")
		require.NotContains(t, rr.Body.String(), "9999")
		// The default port is dropped, and so is the trailing slash.
		require.Contains(t, rr.Body.String(), `"https://help.example.com`)
		require.NotContains(t, rr.Body.String(), ":443")
	}
	as := jsonOf(t, h.oauth(t, oauthReq{path: "/.well-known/oauth-authorization-server", header: evil}))
	require.Equal(t, "https://help.example.com", as["issuer"])
	require.Equal(t, "https://help.example.com/oauth/token", as["token_endpoint"])
}

func TestMetadata_ExplicitPortIsKept(t *testing.T) {
	h, cleanup := harnessWithBaseURL(t, "https://help.example.com:8443")
	defer cleanup()
	connectionsOn(t, h)

	as := jsonOf(t, h.oauth(t, oauthReq{path: "/.well-known/oauth-authorization-server"}))
	require.Equal(t, "https://help.example.com:8443", as["issuer"])
	require.Equal(t, "https://help.example.com:8443/oauth/register", as["registration_endpoint"])
	prm := jsonOf(t, h.oauth(t, oauthReq{path: "/.well-known/oauth-protected-resource/mcp"}))
	require.Equal(t, "https://help.example.com:8443/mcp", prm["resource"])
}

// While connections are off, for any of the three reasons, every metadata path
// is a 404, indistinguishable from a path that does not exist.
func TestMetadata_OffIs404(t *testing.T) {
	paths := []string{"/.well-known/oauth-authorization-server"}
	for _, p := range prmPaths {
		paths = append(paths, p.path)
	}
	missing := func(h *harness, t *testing.T) []byte {
		rr := h.oauth(t, oauthReq{path: "/.well-known/never-existed"})
		require.Equal(t, http.StatusNotFound, rr.Code)
		return rr.Body.Bytes()
	}

	t.Run("setting absent", func(t *testing.T) {
		h, cleanup := newHarness(t)
		defer cleanup()
		for _, p := range paths {
			rr := h.oauth(t, oauthReq{path: p})
			require.Equal(t, http.StatusNotFound, rr.Code, p)
			require.Equal(t, string(missing(h, t)), rr.Body.String(), p)
			require.Equal(t, "no-store", rr.Header().Get("Cache-Control"))
		}
	})
	t.Run("setting off", func(t *testing.T) {
		h, cleanup := newHarness(t)
		defer cleanup()
		require.NoError(t, h.adminSvc.SetBool(context.Background(), admin.KeyMCPConnectionsEnabled, false))
		for _, p := range paths {
			require.Equal(t, http.StatusNotFound, h.oauth(t, oauthReq{path: p}).Code, p)
		}
	})
	t.Run("base url unusable", func(t *testing.T) {
		h, cleanup := harnessWithBaseURL(t, "http://help.example.com") // plain http, not loopback
		defer cleanup()
		connectionsOn(t, h)
		for _, p := range paths {
			require.Equal(t, http.StatusNotFound, h.oauth(t, oauthReq{path: p}).Code, p)
		}
	})
	t.Run("a post to metadata is not found either while off", func(t *testing.T) {
		h, cleanup := newHarness(t)
		defer cleanup()
		require.Equal(t, http.StatusNotFound,
			h.oauth(t, oauthReq{method: http.MethodPost, path: "/.well-known/oauth-authorization-server"}).Code)
	})
	t.Run("switching on takes effect with no restart", func(t *testing.T) {
		h, cleanup := newHarness(t)
		defer cleanup()
		require.Equal(t, http.StatusNotFound, h.oauth(t, oauthReq{path: paths[0]}).Code)
		connectionsOn(t, h)
		require.Equal(t, http.StatusOK, h.oauth(t, oauthReq{path: paths[0]}).Code)
	})
}
