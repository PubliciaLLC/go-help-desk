package server_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// The mcp_enabled switch (H4, F3). Off, every MCP route answers 404 not_found
// with one body, after the Origin guard and before the authentication chain, so
// the answer does not depend on the credential that came with the request and
// says nothing about whether it was any good. Turning it off revokes nothing.

const mcpOffMessage = "MCP is turned off on this help desk"

// mcpRoutes is every route ProtectMCP guards, with the method a client uses.
var mcpRoutes = []struct{ method, path string }{
	{http.MethodPost, "/mcp"},
	{http.MethodPost, "/mcp/"},
	{http.MethodGet, "/mcp/sse"},
	{http.MethodPost, "/mcp/message?sessionId=whatever"},
	{http.MethodDelete, "/mcp"},
}

// mcpCredentials are the callers the switch must not distinguish. on is what
// POST /mcp answers for each while MCP is on, so the test proves each one is a
// real credential and not a request that would have been refused anyway.
func mcpCredentials(t *testing.T, h *harness) []struct {
	name  string
	set   func(r *http.Request)
	onFor int
} {
	t.Helper()
	client := h.newServiceClient(t, "switch", "tickets:read")
	return []struct {
		name  string
		set   func(r *http.Request)
		onFor int
	}{
		{"a staff session", func(r *http.Request) {
			r.Header.Set("Cookie", h.sessionCookieFor(t, auth.SessionData{UserID: h.staffID, Role: user.RoleStaff, MFAPassed: true}))
		}, http.StatusOK},
		{"an API key", func(r *http.Request) { r.Header.Set("Authorization", "ApiKey "+h.apiKey) }, http.StatusOK},
		{"an OAuth client", func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+client.Token) }, http.StatusOK},
		{"nobody", func(*http.Request) {}, http.StatusUnauthorized},
		{"a half-signed-in session (password done, second factor owed)", func(r *http.Request) {
			r.Header.Set("Cookie", h.sessionCookieFor(t, auth.SessionData{UserID: h.staffID, Role: user.RoleStaff, MFAPassed: false}))
		}, http.StatusUnauthorized},
		{"a key that is not a key", func(r *http.Request) { r.Header.Set("Authorization", "ApiKey not-a-key") }, http.StatusUnauthorized},
	}
}

func switchRequest(t *testing.T, base, method, path string, set func(*http.Request)) *http.Response {
	t.Helper()
	body := ""
	if method == http.MethodPost {
		body = `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"t","version":"1"}}}`
	}
	req, err := http.NewRequest(method, base+path, strings.NewReader(body))
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	set(req)
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	t.Cleanup(func() { _ = resp.Body.Close() })
	return resp
}

func TestProtectMCP_OffIs404ForEveryCredential(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	base := serveMCP(t, h)
	creds := mcpCredentials(t, h)
	ctx := context.Background()

	// On (the default: no row): each credential gets the answer it always did.
	for _, c := range creds {
		resp := switchRequest(t, base, http.MethodPost, "/mcp", c.set)
		require.Equal(t, c.onFor, resp.StatusCode, "%s, MCP on: %s", c.name, readBody(t, resp))
	}

	require.NoError(t, h.adminSvc.SetBool(ctx, admin.KeyMCPEnabled, false))

	var want string
	for _, c := range creds {
		for _, rt := range mcpRoutes {
			resp := switchRequest(t, base, rt.method, rt.path, c.set)
			body := readBody(t, resp)
			require.Equal(t, http.StatusNotFound, resp.StatusCode, "%s %s %s: %s", c.name, rt.method, rt.path, body)
			require.Contains(t, resp.Header.Get("Content-Type"), "application/json")
			require.Equal(t, "nosniff", resp.Header.Get("X-Content-Type-Options"), "security headers are on the refusal")
			var env struct {
				Error struct{ Code, Message string } `json:"error"`
			}
			require.NoError(t, json.Unmarshal([]byte(body), &env), body)
			require.Equal(t, "not_found", env.Error.Code, body)
			require.Equal(t, mcpOffMessage, env.Error.Message, body)
			if want == "" {
				want = body
			}
			require.Equal(t, want, body, "%s %s %s: the body must not depend on who asked", c.name, rt.method, rt.path)
		}
	}

	t.Run("turning it off revokes nothing", func(t *testing.T) {
		require.Equal(t, http.StatusOK, h.do(t, http.MethodGet, "/api/v1/tickets", nil).StatusCode, "the key still works over REST")
		keys, err := h.authStore.ListByUser(ctx, h.staffID)
		require.NoError(t, err)
		require.NotEmpty(t, keys, "the keys are still there")
	})

	t.Run("the Origin guard is still first", func(t *testing.T) {
		resp := switchRequest(t, base, http.MethodPost, "/mcp", func(r *http.Request) {
			r.Header.Set("Origin", foreignOrigin)
			r.Header.Set("Authorization", "ApiKey "+h.apiKey)
		})
		requireOriginRefused(t, resp)
	})

	t.Run("on again", func(t *testing.T) {
		require.NoError(t, h.adminSvc.SetBool(ctx, admin.KeyMCPEnabled, true))
		for _, c := range creds {
			resp := switchRequest(t, base, http.MethodPost, "/mcp", c.set)
			require.Equal(t, c.onFor, resp.StatusCode, "%s, MCP on again: %s", c.name, readBody(t, resp))
		}
	})
}

// A setting that cannot be read is neither on nor off: the caller is told the
// server is at fault (DC10), not that MCP is off and not let in.
func TestProtectMCP_AnUnreadableSwitchIs500(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	base := serveMCP(t, h)

	// A string where a boolean belongs: the read fails and is not "absent".
	require.NoError(t, h.adminSvc.SetString(context.Background(), admin.KeyMCPEnabled, "perhaps"))

	for _, c := range mcpCredentials(t, h) {
		resp := switchRequest(t, base, http.MethodPost, "/mcp", c.set)
		body := readBody(t, resp)
		require.Equal(t, http.StatusInternalServerError, resp.StatusCode, "%s: %s", c.name, body)
		require.Contains(t, body, "internal_error")
		require.NotContains(t, body, "perhaps", "the stored value is not echoed")
		require.NotContains(t, body, "parsing setting", "no internals in the answer")
	}
}

// Only /mcp is switched: the REST API and the OAuth token endpoint, which
// assistants also use, answer as they did.
func TestProtectMCP_OffLeavesTheRestOfTheServerAlone(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	require.NoError(t, h.adminSvc.SetBool(context.Background(), admin.KeyMCPEnabled, false))

	for _, path := range []string{"/api/v1/tickets", "/api/v1/me"} {
		rr := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("Authorization", "ApiKey "+h.apiKey)
		h.srv.ServeHTTP(rr, req)
		require.Equal(t, http.StatusOK, rr.Code, path)
	}
}
