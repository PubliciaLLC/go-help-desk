package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/mcp"
)

// The mcp_enabled switch (H4, F3). Off, every MCP route answers 404 not_found
// with one body, after the Origin guard and before the authentication chain, so
// the answer does not depend on the credential that came with the request and
// says nothing about whether it was any good. Turning it off revokes nothing.

const mcpOffMessage = "MCP is turned off on this help desk"

// mcpRoutes is every route ProtectMCP guards, with the method a client uses, and
// then some a client does not.
var mcpRoutes = []struct{ method, path string }{
	{http.MethodPost, "/mcp"},
	{http.MethodPost, "/mcp/"},
	{http.MethodGet, "/mcp/sse"},
	{http.MethodPost, "/mcp/message?sessionId=whatever"},
	{http.MethodDelete, "/mcp"},
	// Methods and paths a client does not use, which the gate must not answer
	// differently: it is in front of every handler, so none of them is reached.
	{http.MethodHead, "/mcp/sse"},
	{http.MethodOptions, "/mcp"},
	{http.MethodGet, "/mcp/sse/"}, // falls to mcp-go's own 404 when MCP is on
	{http.MethodPost, "/mcp/x"},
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

	// Two keys that were good once. Off must not tell them apart from a good key
	// or from each other: "this key is revoked" is an answer about the credential.
	newKey := func(name string, expires *time.Time) string {
		raw, _, err := auth.GenerateToken()
		require.NoError(t, err)
		raw = "GHD_" + raw
		k := auth.APIKey{
			ID: uuid.New(), Name: name, HashedToken: auth.HashToken(raw), UserID: h.staffID,
			Scopes: []string{"tickets:read"}, ExpiresAt: expires, CreatedAt: time.Now().Add(-2 * time.Hour),
		}
		require.NoError(t, h.authStore.CreateAPIKey(context.Background(), k, user.RoleStaff))
		return raw
	}
	past := time.Now().Add(-time.Hour)
	expired := newKey("expired", &past)
	revoked := newKey("revoked", nil)
	keys, err := h.authStore.ListByUser(context.Background(), h.staffID)
	require.NoError(t, err)
	for _, k := range keys {
		if k.Name == "revoked" {
			require.NoError(t, h.authStore.Delete(context.Background(), k.ID))
		}
	}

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
		{"a revoked key", func(r *http.Request) { r.Header.Set("Authorization", "ApiKey "+revoked) }, http.StatusUnauthorized},
		{"an expired key", func(r *http.Request) { r.Header.Set("Authorization", "ApiKey "+expired) }, http.StatusUnauthorized},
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
			where := c.name + " " + rt.method + " " + rt.path
			require.Equal(t, http.StatusNotFound, resp.StatusCode, "%s: %s", where, body)
			require.Contains(t, resp.Header.Get("Content-Type"), "application/json", where)
			require.Equal(t, "nosniff", resp.Header.Get("X-Content-Type-Options"), "%s: security headers are on the refusal", where)

			// What the refusal does not carry. A challenge tells an assistant where
			// to authenticate to a surface that is off (the connection challenge sits next to
			// this gate: outside it, it would answer first); a cookie is a credential
			// being handed out; a cache may keep an answer that is true only now.
			require.Empty(t, resp.Header.Values("WWW-Authenticate"), "%s: no challenge while off", where)
			require.Empty(t, resp.Header.Values("Set-Cookie"), "%s: no cookie", where)
			require.Equal(t, "no-store", resp.Header.Get("Cache-Control"), "%s", where)

			if rt.method == http.MethodHead {
				require.Empty(t, body, where) // a HEAD answer has no body to compare
				continue
			}
			var env struct {
				Error struct{ Code, Message string } `json:"error"`
			}
			require.NoError(t, json.Unmarshal([]byte(body), &env), body)
			require.Equal(t, "not_found", env.Error.Code, body)
			require.Equal(t, mcpOffMessage, env.Error.Message, body)
			if want == "" {
				want = body
			}
			require.Equal(t, want, body, "%s: the body must not depend on who asked", where)
		}
	}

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

// Turning MCP off stops the surface answering; it takes nothing from anybody.
// The credentials an assistant holds are the same credentials REST accepts, and
// they must keep working there: an API key, an OAuth client's token, a session.
// The check is that each one is accepted by REST before the switch is turned off,
// while it is off, and after it is on again, so a switch that revoked, rotated or
// narrowed a credential would fail on the "off" row.
func TestProtectMCP_OffRevokesNothing(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	client := h.newServiceClient(t, "off-revokes-nothing", "tickets:read")
	session := h.sessionCookieFor(t, auth.SessionData{UserID: h.staffID, Role: user.RoleStaff, MFAPassed: true})

	rest := func(set func(*http.Request)) int {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/tickets", nil)
		set(req)
		rr := httptest.NewRecorder()
		h.srv.ServeHTTP(rr, req)
		return rr.Code
	}
	credentials := map[string]func(*http.Request){
		"the API key":      func(r *http.Request) { r.Header.Set("Authorization", "ApiKey "+h.apiKey) },
		"the OAuth client": func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+client.Token) },
		"the session":      func(r *http.Request) { r.Header.Set("Cookie", session) },
	}
	for name, set := range credentials {
		require.Equal(t, http.StatusOK, rest(set), "%s works over REST before", name)
	}

	require.NoError(t, h.adminSvc.SetBool(ctx, admin.KeyMCPEnabled, false))

	for name, set := range credentials {
		require.Equal(t, http.StatusOK, rest(set), "%s still works over REST while MCP is off", name)
	}
	keys, err := h.authStore.ListByUser(ctx, h.staffID)
	require.NoError(t, err)
	require.NotEmpty(t, keys, "the keys are still there")
	clients, err := h.authStore.ListOAuthClients(ctx)
	require.NoError(t, err)
	require.NotEmpty(t, clients, "the OAuth clients are still there")

	require.NoError(t, h.adminSvc.SetBool(ctx, admin.KeyMCPEnabled, true))
	base := serveMCP(t, h)
	for name, set := range credentials {
		resp := switchRequest(t, base, http.MethodPost, "/mcp", set)
		require.Equal(t, http.StatusOK, resp.StatusCode, "%s is let in to MCP again: %s", name, readBody(t, resp))
	}
}

// Only /mcp is switched. REST and the OAuth token endpoint, which assistants
// also use, share the mux ProtectMCP is mounted on and answer as they did.
// (A request made straight to the server's handler would not pass through
// ProtectMCP at all, and so could not show the switch leaking.)
func TestProtectMCP_OffLeavesTheRestOfTheServerAlone(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	client := h.newServiceClient(t, "off-leaves-rest", "tickets:read")

	// The composition of cmd/server/main.go: MCP behind ProtectMCP, the rest to
	// the server, on one mux.
	mcpHandler := h.srv.ProtectMCP(mcp.New(h.ticketSvc, h.srv, h.categorySvc).Handler())
	mux := http.NewServeMux()
	mux.Handle("/mcp", mcpHandler)
	mux.Handle("/mcp/", mcpHandler)
	mux.Handle("/api/", h.srv)
	ts := httptest.NewServer(mux)
	t.Cleanup(ts.Close)

	require.NoError(t, h.adminSvc.SetBool(context.Background(), admin.KeyMCPEnabled, false))

	// Proof that the switch is off for this mux.
	resp := switchRequest(t, ts.URL, http.MethodPost, "/mcp", func(r *http.Request) { r.Header.Set("Authorization", "ApiKey "+h.apiKey) })
	require.Equal(t, http.StatusNotFound, resp.StatusCode, readBody(t, resp))

	for _, path := range []string{"/api/v1/tickets", "/api/v1/me"} {
		req, err := http.NewRequest(http.MethodGet, ts.URL+path, nil)
		require.NoError(t, err)
		req.Header.Set("Authorization", "ApiKey "+h.apiKey)
		resp, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		require.Equal(t, http.StatusOK, resp.StatusCode, "%s: %s", path, readBody(t, resp))
	}

	var buf bytes.Buffer
	require.NoError(t, json.NewEncoder(&buf).Encode(map[string]any{
		"grant_type": "client_credentials", "client_id": client.ClientID, "client_secret": client.Secret,
	}))
	resp, err := http.Post(ts.URL+"/api/v1/auth/oauth/token", "application/json", &buf)
	require.NoError(t, err)
	body := readBody(t, resp)
	require.Equal(t, http.StatusOK, resp.StatusCode, "the token endpoint is not switched: %s", body)
	require.Contains(t, body, "access_token")
}
