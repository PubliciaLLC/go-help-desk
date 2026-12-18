package server_test

import (
	"bufio"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/adminstore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/connectionstore"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/connection"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/viewer"
	"github.com/publiciallc/go-help-desk/backend/internal/mcp"
	"github.com/publiciallc/go-help-desk/backend/internal/server"
)

var (
	readTools = []string{"get_ticket", "list_attachments", "list_categories", "list_statuses", "list_ticket_fields", "list_tickets"}
	rw        = []string{"tickets:read", "tickets:write"}
	ro        = []string{"tickets:read"}
)

// A connection token is the person who approved it, at the role they hold now,
// cut to the scopes they granted: the viewer layer decides the tools exactly as
// for any machine credential (a requester nine, staff and administrators
// eleven, a read-only grant the six reading ones).
func TestConnectionAuth_ToolsFollowTheOwnersRoleAndTheGrantsScopes(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	cases := []struct {
		name   string
		owner  uuid.UUID
		role   user.Role
		scopes []string
		want   int
	}{
		{"a requester with read and write", h.userID, user.RoleUser, rw, 9},
		{"a requester with read only", h.userID, user.RoleUser, ro, 6},
		{"staff with read and write", h.staffID, user.RoleStaff, rw, 11},
		{"staff with read only", h.staffID, user.RoleStaff, ro, 6},
		{"an administrator with read and write", h.adminID, user.RoleAdmin, rw, 11},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tok := mintConnection(t, h, tc.owner, tc.role, tc.scopes...)
			names := toolNames(t, mcpAs(t, h, tok.Access))
			require.Len(t, names, tc.want, "%v", names)
			if tc.want == 6 {
				require.Equal(t, readTools, names)
			}
		})
	}
}

// A connection token is a machine credential: a tool it was not granted is
// refused when called, not only hidden from the list.
func TestConnectionAuth_AReadOnlyGrantCannotWrite(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	tok := mintConnection(t, h, h.userID, user.RoleUser, ro...)
	c := mcpAs(t, h, tok.Access)
	count := func() (n int) {
		require.NoError(t, h.tx.QueryRowContext(context.Background(), `SELECT count(*) FROM tickets`).Scan(&n))
		return n
	}
	before := count()

	text, isErr := mcpToolText(t, c.call(t, "create_ticket", map[string]any{"subject": "no", "description": "no", "category_id": h.catID.String()}))
	require.True(t, isErr, text)
	require.Equal(t, before, count(), "nothing was written")
}

// The role is the owner's NOW, read on every request: a demotion narrows the
// next call, a promotion widens it, and neither needs a new token.
func TestConnectionAuth_OwnerRoleReadPerRequest(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	tok := mintConnection(t, h, h.staffID, user.RoleStaff, rw...)
	c := mcpAs(t, h, tok.Access)
	require.Len(t, toolNames(t, c), 11)

	execSQL(t, h, `UPDATE users SET role = 'user' WHERE id = $1`, h.staffID)
	require.Len(t, toolNames(t, c), 9, "demoted to a requester: the next call is a requester's")

	execSQL(t, h, `UPDATE users SET role = 'admin' WHERE id = $1`, h.staffID)
	require.Len(t, toolNames(t, c), 11, "promoted: the token is the same, the role is read again")
}

// Every way a token stops being good is the same 401 with the same body, so
// the answer says nothing about which it was.
func TestConnectionAuth_EveryRefusalIsTheSame401(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()

	anon, anonBody := mcpAs(t, h, "").rpc(t, "tools/list", nil)
	require.Equal(t, http.StatusUnauthorized, anon.StatusCode, anonBody)

	type refusal struct {
		name   string
		break_ func(t *testing.T, tok connTok) string // returns the token to present
	}
	refusals := []refusal{
		{"a token nobody issued", func(*testing.T, connTok) string { return "ghd_at_" + strings.Repeat("A", 43) }},
		{"not a token at all", func(*testing.T, connTok) string { return "ghd_at_" }},
		{"a refresh token", func(_ *testing.T, tok connTok) string { return tok.Refresh }},
		{"a token of another audience", func(t *testing.T, tok connTok) string {
			execSQL(t, h, `UPDATE oauth_grants SET resource = 'http://localhost:8080/other' WHERE id = $1`, tok.GrantID)
			return tok.Access
		}},
		{"a token of another origin's /mcp", func(t *testing.T, tok connTok) string {
			execSQL(t, h, `UPDATE oauth_grants SET resource = 'https://other.example/mcp' WHERE id = $1`, tok.GrantID)
			return tok.Access
		}},
		{"an expired token", func(t *testing.T, tok connTok) string {
			execSQL(t, h, `UPDATE oauth_tokens SET expires_at = now() - interval '1 minute' WHERE grant_id = $1 AND kind = 'access'`, tok.GrantID)
			return tok.Access
		}},
		{"an expired connection", func(t *testing.T, tok connTok) string {
			execSQL(t, h, `UPDATE oauth_grants SET expires_at = now() - interval '1 minute' WHERE id = $1`, tok.GrantID)
			return tok.Access
		}},
		{"a revoked connection", func(t *testing.T, tok connTok) string {
			require.NoError(t, h.connections.RevokeOne(ctx, h.userID, h.userID, tok.GrantID, "owner"))
			return tok.Access
		}},
		{"a connection whose app revoked it", func(t *testing.T, tok connTok) string {
			require.NoError(t, h.connections.Revoke(ctx, tok.App.ClientID, tok.Access))
			return tok.Access
		}},
		{"a disabled owner", func(t *testing.T, tok connTok) string {
			execSQL(t, h, `UPDATE users SET disabled = true WHERE id = $1`, h.userID)
			return tok.Access
		}},
		{"a deleted owner", func(t *testing.T, tok connTok) string {
			execSQL(t, h, `UPDATE users SET deleted_at = now() WHERE id = $1`, h.userID)
			return tok.Access
		}},
		{"an owner who is a service account", func(t *testing.T, tok connTok) string {
			execSQL(t, h, `UPDATE users SET service_account = true, password_hash = '' WHERE id = $1`, h.userID)
			return tok.Access
		}},
	}
	for _, rf := range refusals {
		t.Run(rf.name, func(t *testing.T) {
			// One owner per row, restored by the harness's rollback only at the
			// end: a savepoint keeps the rows apart.
			execSQL(t, h, `SAVEPOINT refusal`)
			defer execSQL(t, h, `ROLLBACK TO SAVEPOINT refusal`)

			tok := mintConnection(t, h, h.userID, user.RoleUser, rw...)
			require.Equal(t, http.StatusOK, mcpStatus(t, h, tok.Access), "it was a good token")
			presented := rf.break_(t, tok)

			resp, body := mcpAs(t, h, presented).rpc(t, "tools/list", nil)
			require.Equal(t, http.StatusUnauthorized, resp.StatusCode, body)
			require.Equal(t, anonBody, body, "the body does not say which refusal it was")
			require.Equal(t, []string{challengeFor("/mcp", true)}, resp.Header.Values("WWW-Authenticate"),
				"nor does the challenge: every refused token is told the same thing")
		})
	}
}

// ---- the challenge ---------------------------------------------------------

const prmBase = "http://localhost:8080/.well-known/oauth-protected-resource"

func challengeFor(suffix string, rejected bool) string {
	e := ""
	if rejected {
		e = `error="invalid_token", `
	}
	return `Bearer ` + e + `resource_metadata="` + prmBase + suffix + `", scope="tickets:read tickets:write"`
}

// Every 401 from an MCP path says where to sign in, and the document it names
// follows the path the request came to.
func TestMCP401_ChallengeFollowsPath(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	base := serveMCP(t, h)

	paths := []struct {
		method, path, suffix string
	}{
		{http.MethodPost, "/mcp", "/mcp"},
		{http.MethodPost, "/mcp/", "/mcp/"},
		{http.MethodGet, "/mcp/sse", "/mcp/sse"},
		{http.MethodPost, "/mcp/message?sessionId=x", "/mcp/sse"},
		{http.MethodDelete, "/mcp", "/mcp"},
		{http.MethodPost, "/mcp/other", "/mcp"},
	}
	creds := []struct {
		name     string
		set      func(*http.Request)
		rejected bool
	}{
		{"nobody", func(*http.Request) {}, false},
		{"a connection token nobody issued", func(r *http.Request) { r.Header.Set("Authorization", "Bearer ghd_at_"+strings.Repeat("A", 43)) }, true},
		{"a refresh token as a bearer", func(r *http.Request) { r.Header.Set("Authorization", "Bearer ghd_rt_"+strings.Repeat("A", 43)) }, true},
		{"an API key that is not one", func(r *http.Request) { r.Header.Set("Authorization", "ApiKey nope") }, false},
		{"a bearer that is not ours", func(r *http.Request) { r.Header.Set("Authorization", "Bearer nope") }, false},
	}
	for _, c := range creds {
		for _, p := range paths {
			t.Run(c.name+" "+p.method+" "+p.path, func(t *testing.T) {
				resp := switchRequest(t, base, p.method, p.path, c.set)
				require.Equal(t, http.StatusUnauthorized, resp.StatusCode, readBody(t, resp))
				require.Equal(t, []string{challengeFor(p.suffix, c.rejected)}, resp.Header.Values("WWW-Authenticate"))
			})
		}
	}

	t.Run("it is built from BASE_URL, never from the Host header", func(t *testing.T) {
		resp := switchRequest(t, base, http.MethodPost, "/mcp", func(r *http.Request) { r.Host = "evil.example" })
		require.Equal(t, http.StatusUnauthorized, resp.StatusCode)
		require.Equal(t, []string{challengeFor("/mcp", false)}, resp.Header.Values("WWW-Authenticate"))
	})

	t.Run("a good token has no challenge and is served", func(t *testing.T) {
		tok := mintConnection(t, h, h.userID, user.RoleUser, rw...)
		resp := switchRequest(t, base, http.MethodPost, "/mcp", func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+tok.Access) })
		require.Equal(t, http.StatusOK, resp.StatusCode, readBody(t, resp))
		require.Empty(t, resp.Header.Values("WWW-Authenticate"))
	})

	t.Run("a refusal that is not a 401 has none", func(t *testing.T) {
		// Signed in, but owing a password change: the chain says 403.
		resp := switchRequest(t, base, http.MethodPost, "/mcp", func(r *http.Request) {
			r.Header.Set("Cookie", h.sessionCookieFor(t, auth.SessionData{UserID: h.staffID, Role: user.RoleStaff, MFAPassed: true, MustChangePassword: true}))
		})
		require.Equal(t, http.StatusForbidden, resp.StatusCode, readBody(t, resp))
		require.Empty(t, resp.Header.Values("WWW-Authenticate"))
	})

	t.Run("a session is served with none", func(t *testing.T) {
		resp := switchRequest(t, base, http.MethodPost, "/mcp", func(r *http.Request) {
			r.Header.Set("Cookie", h.sessionCookieFor(t, auth.SessionData{UserID: h.staffID, Role: user.RoleStaff, MFAPassed: true}))
		})
		require.Equal(t, http.StatusOK, resp.StatusCode, readBody(t, resp))
		require.Empty(t, resp.Header.Values("WWW-Authenticate"))
	})
}

// While connections are not effective there is nowhere to send an assistant:
// the 401 carries no challenge, whatever the credential, and a connection that
// exists is refused.
func TestMCP401_NoChallengeWhileConnectionsAreOff(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	tok := mintConnection(t, h, h.userID, user.RoleUser, rw...)
	base := serveMCP(t, h)

	require.NoError(t, h.adminSvc.SetBool(ctx, admin.KeyMCPConnectionsEnabled, false))
	for _, set := range []func(*http.Request){
		func(*http.Request) {},
		func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+tok.Access) },
		func(r *http.Request) { r.Header.Set("Authorization", "Bearer ghd_at_"+strings.Repeat("A", 43)) },
	} {
		resp := switchRequest(t, base, http.MethodPost, "/mcp", set)
		require.Equal(t, http.StatusUnauthorized, resp.StatusCode, readBody(t, resp))
		require.Empty(t, resp.Header.Values("WWW-Authenticate"))
	}
}

// ---- off -------------------------------------------------------------------

// The switch (mcp_enabled) is in front of the connection token and of the
// challenge: off, a connection token of any kind meets the same plain 404 as a
// caller with no credential, with no challenge and nothing said about it.
func TestProtectMCP_OffIsPlain404ForConnectionTokens(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	base := serveMCP(t, h)

	good := mintConnection(t, h, h.userID, user.RoleUser, rw...)
	expired := mintConnection(t, h, h.userID, user.RoleUser, rw...)
	execSQL(t, h, `UPDATE oauth_tokens SET expires_at = now() - interval '1 minute' WHERE grant_id = $1 AND kind = 'access'`, expired.GrantID)
	revoked := mintConnection(t, h, h.userID, user.RoleUser, rw...)
	require.NoError(t, h.connections.RevokeOne(ctx, h.userID, h.userID, revoked.GrantID, "owner"))
	foreign := mintConnection(t, h, h.userID, user.RoleUser, rw...)
	execSQL(t, h, `UPDATE oauth_grants SET resource = 'https://other.example/mcp' WHERE id = $1`, foreign.GrantID)
	unused := mintConnection(t, h, h.userID, user.RoleUser, rw...) // not presented while on
	execSQL(t, h, `UPDATE oauth_grants SET last_used_at = now() - interval '1 hour' WHERE id = $1`, unused.GrantID)

	tokens := map[string]string{
		"a good token":        good.Access,
		"an expired token":    expired.Access,
		"a revoked token":     revoked.Access,
		"another audience":    foreign.Access,
		"a token nobody made": "ghd_at_" + strings.Repeat("A", 43),
		"a refresh token":     good.Refresh,
		"a never-used token":  unused.Access,
	}
	// While on, the good one is served and the rest are refused: these are real.
	// (The never-used one is left alone: it shows below that off looks at nothing.)
	require.Equal(t, http.StatusOK, mcpStatus(t, h, good.Access))
	for name, tok := range tokens {
		if name != "a good token" && name != "a never-used token" {
			require.Equal(t, http.StatusUnauthorized, mcpStatus(t, h, tok), name)
		}
	}

	require.NoError(t, h.adminSvc.SetBool(ctx, admin.KeyMCPEnabled, false))

	var want string
	for _, rt := range mcpRoutes {
		resp := switchRequest(t, base, rt.method, rt.path, func(*http.Request) {})
		if rt.method != http.MethodHead {
			want = readBody(t, resp)
		}
		require.Equal(t, http.StatusNotFound, resp.StatusCode)
	}
	for name, tok := range tokens {
		for _, rt := range mcpRoutes {
			where := name + " " + rt.method + " " + rt.path
			resp := switchRequest(t, base, rt.method, rt.path, func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+tok) })
			body := readBody(t, resp)
			require.Equal(t, http.StatusNotFound, resp.StatusCode, "%s: %s", where, body)
			require.Empty(t, resp.Header.Values("WWW-Authenticate"), "%s: no challenge while off", where)
			require.Empty(t, resp.Header.Values("Set-Cookie"), where)
			require.Equal(t, "no-store", resp.Header.Get("Cache-Control"), where)
			if rt.method != http.MethodHead {
				require.Equal(t, want, body, "%s: the body is the one a caller with no credential gets", where)
			}
		}
	}
	grants, err := h.connections.ListForUser(ctx, h.userID)
	require.NoError(t, err)
	for _, g := range grants {
		if g.ID == unused.GrantID {
			require.NotNil(t, g.LastUsedAt)
			require.True(t, g.LastUsedAt.Before(time.Now().Add(-30*time.Minute)),
				"off, a token is not looked at, so the connection is not marked used")
		}
	}

	t.Run("on again, the connection is as it was", func(t *testing.T) {
		require.NoError(t, h.adminSvc.SetBool(ctx, admin.KeyMCPEnabled, true))
		require.Equal(t, http.StatusOK, mcpStatus(t, h, good.Access))
		require.Equal(t, http.StatusUnauthorized, mcpStatus(t, h, expired.Access))
	})
}

// A setting that cannot be read is the server's fault whatever came with the
// request: a connection token does not turn it into a 401 (or a way in).
func TestProtectMCP_AnUnreadableSwitchIs500ForConnectionTokens(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	tok := mintConnection(t, h, h.userID, user.RoleUser, rw...)
	require.NoError(t, h.adminSvc.SetString(context.Background(), admin.KeyMCPEnabled, "perhaps"))

	for _, bearerToken := range []string{tok.Access, "ghd_at_" + strings.Repeat("A", 43)} {
		resp := switchRequest(t, serveMCP(t, h), http.MethodPost, "/mcp", func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+bearerToken) })
		require.Equal(t, http.StatusInternalServerError, resp.StatusCode, readBody(t, resp))
		require.Empty(t, resp.Header.Values("WWW-Authenticate"))
	}
}

// Only the connections switch is off (MCP is on): tokens are refused and the
// other credentials are untouched; the connection is kept.
func TestFeatureOff_TokensRefused(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	tok := mintConnection(t, h, h.userID, user.RoleUser, rw...)
	require.Equal(t, http.StatusOK, mcpStatus(t, h, tok.Access))

	require.NoError(t, h.adminSvc.SetBool(ctx, admin.KeyMCPConnectionsEnabled, false))
	require.Equal(t, http.StatusUnauthorized, mcpStatus(t, h, tok.Access), "refused while the switch is off")
	resp := switchRequest(t, serveMCP(t, h), http.MethodPost, "/mcp", func(r *http.Request) { r.Header.Set("Authorization", "ApiKey "+h.apiKey) })
	require.Equal(t, http.StatusOK, resp.StatusCode, "an API key is not a connection")

	gs, err := h.connections.ListForUser(ctx, h.userID)
	require.NoError(t, err)
	require.Len(t, gs, 1, "the connection is kept")

	require.NoError(t, h.adminSvc.SetBool(ctx, admin.KeyMCPConnectionsEnabled, true))
	require.Equal(t, http.StatusOK, mcpStatus(t, h, tok.Access), "switched back on, it works again")
}

// Use is recorded on the connection (last_used_at), and only when it is stale.
func TestConnectionAuth_MarksTheConnectionUsed(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	tok := mintConnection(t, h, h.userID, user.RoleUser, rw...)
	lastUsed := func() time.Time {
		gs, err := h.connections.ListForUser(ctx, h.userID)
		require.NoError(t, err)
		require.Len(t, gs, 1)
		require.NotNil(t, gs[0].LastUsedAt)
		return *gs[0].LastUsedAt
	}

	execSQL(t, h, `UPDATE oauth_grants SET last_used_at = now() - interval '1 hour' WHERE id = $1`, tok.GrantID)
	stale := lastUsed()
	require.Equal(t, http.StatusOK, mcpStatus(t, h, tok.Access))
	require.True(t, lastUsed().After(stale.Add(30*time.Minute)), "a stale connection is marked used by the request")

	execSQL(t, h, `UPDATE oauth_grants SET last_used_at = now() - interval '1 minute' WHERE id = $1`, tok.GrantID)
	recent := lastUsed()
	require.Equal(t, http.StatusOK, mcpStatus(t, h, tok.Access))
	require.True(t, lastUsed().Equal(recent), "a recent one is left alone: no write per request")
}

// ---- REST ------------------------------------------------------------------

// A connection token authenticates /mcp and nothing else. Every /api/v1 route
// answers a request carrying one exactly as it answers a request with no
// credential: 401 on every route that needs one, and the public routes' own
// answer on the public ones. The walk is the router's, so a route added later
// is covered the day it is added.
func TestConnectionToken_RefusedOnEveryAPIRoute(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	// An administrator's connection with both scopes is the strongest token
	// there is: if any route took it, it would be a route to everything.
	tok := mintConnection(t, h, h.adminID, user.RoleAdmin, rw...)

	routes := h.srv.RoutesForTest()
	require.Greater(t, len(routes), 100, "the walk found almost no routes, so it is not looking at the router")

	do := func(rt server.RouteForTest, set map[string]string) (int, string) {
		path := rt.Pattern
		for strings.Contains(path, "{") {
			i, j := strings.Index(path, "{"), strings.Index(path, "}")
			path = path[:i] + uuid.NewString() + path[j+1:]
		}
		body := ""
		if rt.Method != http.MethodGet && rt.Method != http.MethodHead {
			body = "{}"
			if set == nil {
				set = map[string]string{}
			}
			set["Content-Type"] = "application/json"
		}
		res := h.send(newReq(rt.Method, path, body, set))
		return res.StatusCode, readBody(t, res)
	}

	walked, refused, controlOpen := 0, 0, 0
	for _, rt := range routes {
		if !strings.HasPrefix(rt.Pattern, "/api/v1/") || strings.Contains(rt.Pattern, "*") {
			continue
		}
		walked++
		anonStatus, anonBody := do(rt, nil)
		status, body := do(rt, map[string]string{"Authorization": "Bearer " + tok.Access})
		require.Equal(t, anonStatus, status, "%s %s: a connection token is treated as no credential", rt.Method, rt.Pattern)
		require.Equal(t, anonBody, body, "%s %s: and the answer is the same", rt.Method, rt.Pattern)
		if anonStatus == http.StatusUnauthorized {
			refused++
		}
		// The control: an administrator's API key does get in, so the walk would
		// have seen a route that let a token in.
		if keyStatus, _ := do(rt, map[string]string{"Authorization": "ApiKey " + h.adminKey}); keyStatus != http.StatusUnauthorized {
			controlOpen++
		}
	}
	require.Greater(t, walked, 100)
	require.Greater(t, refused, 50, "most routes answer 401 to no credential")
	require.Greater(t, controlOpen, 50, "an administrator's API key gets past 401 on most of them")
}

// The cookie does not rescue it: a Bearer header makes SessionAuth step aside
// so a connection token beside a valid session is still nobody.
func TestConnectionToken_WithASessionCookieIsStillRefusedOnREST(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	tok := mintConnection(t, h, h.staffID, user.RoleStaff, rw...)
	cookie := h.sessionCookieFor(t, auth.SessionData{UserID: h.staffID, Role: user.RoleStaff, MFAPassed: true})

	res := h.send(newReq("GET", "/api/v1/me", "", map[string]string{"Cookie": cookie}))
	require.Equal(t, http.StatusOK, res.StatusCode, "the cookie alone is good")
	res.Body.Close()

	res = h.send(newReq("GET", "/api/v1/me", "", map[string]string{"Cookie": cookie, "Authorization": "Bearer " + tok.Access}))
	require.Equal(t, http.StatusUnauthorized, res.StatusCode, readBody(t, res))
}

// The same holds on /mcp: the credential the caller chose wins, so a bad token
// is not rescued by a cookie, and a good one is the person it names.
func TestConnectionToken_OnMCPIsNotRescuedByACookie(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	cookie := h.sessionCookieFor(t, auth.SessionData{UserID: h.staffID, Role: user.RoleStaff, MFAPassed: true})
	base := serveMCP(t, h)

	bad := switchRequest(t, base, http.MethodPost, "/mcp", func(r *http.Request) {
		r.Header.Set("Cookie", cookie)
		r.Header.Set("Authorization", "Bearer ghd_at_"+strings.Repeat("A", 43))
	})
	require.Equal(t, http.StatusUnauthorized, bad.StatusCode, readBody(t, bad))

	tok := mintConnection(t, h, h.userID, user.RoleUser, ro...)
	c := mcpAs(t, h, tok.Access)
	c.header.Set("Cookie", cookie)
	require.Len(t, toolNames(t, c), 6, "the token's person and scopes, not the staff session's")
}

// ---- audit -----------------------------------------------------------------

// A write made over MCP with a connection token is in the audit trail as it
// came: through MCP, with a credential of kind oauth_token, and the credential
// is the CONNECTION, which is the same after the token rotates.
func TestAudit_ConnectionTokenRecordsGrant(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	tok := mintConnection(t, h, h.userID, user.RoleUser, rw...)

	type row struct {
		Via, Kind string
		ID        uuid.UUID
	}
	rowsFor := func(grant uuid.UUID) (out []row) {
		rs, err := h.tx.QueryContext(ctx, `SELECT via, credential_kind, credential_id FROM audit_log WHERE credential_id = $1`, grant)
		require.NoError(t, err)
		defer rs.Close()
		for rs.Next() {
			var r row
			require.NoError(t, rs.Scan(&r.Via, &r.Kind, &r.ID))
			out = append(out, r)
		}
		require.NoError(t, rs.Err())
		return out
	}
	require.Empty(t, rowsFor(tok.GrantID), "nothing yet")

	c := mcpAs(t, h, tok.Access)
	text, isErr := mcpToolText(t, c.call(t, "create_ticket", map[string]any{"subject": "Printer", "description": "It jams", "category_id": h.catID.String()}))
	require.False(t, isErr, text)
	first := rowsFor(tok.GrantID)
	require.NotEmpty(t, first, "the write left an entry that names the connection")
	for _, r := range first {
		require.Equal(t, row{Via: "mcp", Kind: "oauth_token", ID: tok.GrantID}, r)
	}

	// The token rotates; the connection, and so the credential, does not.
	next := tok.refreshed(t, h)
	require.NotEqual(t, tok.Access, next.Access)
	c = mcpAs(t, h, next.Access)
	text, isErr = mcpToolText(t, c.call(t, "create_ticket", map[string]any{"subject": "Scanner", "description": "It beeps", "category_id": h.catID.String()}))
	require.False(t, isErr, text)
	require.Greater(t, len(rowsFor(tok.GrantID)), len(first), "the refreshed token's write names the same connection")

	// And the same write by an API key names the key, not a connection: the
	// credential kinds are not mixed.
	var viaOther int
	require.NoError(t, h.tx.QueryRowContext(ctx,
		`SELECT count(*) FROM audit_log WHERE credential_kind = 'oauth_token' AND credential_id <> $1`, tok.GrantID).Scan(&viaOther))
	require.Zero(t, viaOther)
}

// failingLookupStore is the connection store with a token lookup that fails.
type failingLookupStore struct{ connection.Store }

func (failingLookupStore) LookupToken(context.Context, string) (connection.TokenOwner, bool, error) {
	return connection.TokenOwner{}, false, errors.New("pq: the database is down at 10.0.0.5")
}

// A fault in the lookup is the server's: 500 whatever the token, with nothing
// of the cause in the answer, and never a 401 (which says "your token is bad")
// or a way in.
func TestConnectionAuth_AStoreFaultIs500(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	tok := mintConnection(t, h, h.userID, user.RoleUser, rw...)
	h.srv.SetConnectionsForTest(connection.NewService(failingLookupStore{connectionstore.New(h.q)}, h.connAtomic,
		connection.Config{Issuer: "http://localhost:8080"}, time.Now))

	resp, body := mcpAs(t, h, tok.Access).rpc(t, "tools/list", nil)
	require.Equal(t, http.StatusInternalServerError, resp.StatusCode, body)
	require.Contains(t, body, "internal_error")
	require.NotContains(t, body, "10.0.0.5")
	require.NotContains(t, body, tok.Access)
	require.Empty(t, resp.Header.Values("WWW-Authenticate"))

	// A string that is not a connection token never reaches the lookup.
	resp, body = mcpAs(t, h, "").rpc(t, "tools/list", nil)
	require.Equal(t, http.StatusUnauthorized, resp.StatusCode, body)
}

// ---- streams ---------------------------------------------------------------

func withBearer(tok string) func(*http.Request) {
	return func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+tok) }
}

// The five-stream cap is per connection. One person's two devices are two
// connections and have a cap each; one connection's tokens, which rotate every
// hour, are one connection and share one.
func TestMCPSSE_ConnectionsAreSeparateOwners(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	rig := newSSERig(t, h)
	app := h.newApp(t, "Claude")
	laptop := mintConnectionFor(t, h, app, h.staffID, user.RoleStaff, rw...)
	phone := mintConnectionFor(t, h, app, h.staffID, user.RoleStaff, rw...)
	require.NotEqual(t, laptop.GrantID, phone.GrantID, "two devices, two connections")

	for i := 0; i < mcp.MaxSSEStreamsPerActor; i++ {
		require.Equal(t, http.StatusOK, rig.open(withBearer(laptop.Access)).status, "laptop stream %d", i+1)
	}
	requireTooManyStreams(t, rig.open(withBearer(laptop.Access)))

	// The same connection with another access token is the same owner.
	rotated := laptop.refreshed(t, h)
	requireTooManyStreams(t, rig.open(withBearer(rotated.Access)))

	// The phone has streams of its own, and so has the person's API key.
	for i := 0; i < mcp.MaxSSEStreamsPerActor; i++ {
		require.Equal(t, http.StatusOK, rig.open(withBearer(phone.Access)).status, "phone stream %d", i+1)
	}
	requireTooManyStreams(t, rig.open(withBearer(phone.Access)))
	require.Equal(t, http.StatusOK, rig.open(rig.withKey(h.apiKey)).status, "the person's key is another owner")
}

// A stream belongs to the connection that opened it: the same person's other
// connection, and the same connection's session id on another person's, are
// refused when they post to it.
func TestMCPSSE_StreamIsBoundToItsConnection(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	app := h.newApp(t, "Claude")
	laptop := mintConnectionFor(t, h, app, h.staffID, user.RoleStaff, rw...)
	phone := mintConnectionFor(t, h, app, h.staffID, user.RoleStaff, rw...)

	// Open the stream with the laptop's token.
	mcpSrv := mcp.New(h.ticketSvc, h.srv, h.categorySvc)
	ts := httptest.NewServer(h.srv.ProtectMCP(mcpSrv.Handler()))
	t.Cleanup(ts.Close)
	req, err := http.NewRequest(http.MethodGet, ts.URL+"/mcp/sse", nil)
	require.NoError(t, err)
	req.Header.Set("Authorization", "Bearer "+laptop.Access)
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	t.Cleanup(func() { _ = resp.Body.Close() })
	require.Equal(t, http.StatusOK, resp.StatusCode)
	br := bufio.NewReader(resp.Body)
	var endpoint string
	for i := 0; i < 10 && endpoint == ""; i++ {
		line, err := br.ReadString('\n')
		require.NoError(t, err)
		if strings.HasPrefix(line, "data: ") {
			endpoint = strings.TrimSpace(strings.TrimPrefix(line, "data: "))
		}
	}
	require.NotEmpty(t, endpoint)

	post := func(set func(*http.Request)) int {
		r, err := http.NewRequest(http.MethodPost, ts.URL+endpoint, strings.NewReader(`{"jsonrpc":"2.0","id":9,"method":"ping"}`))
		require.NoError(t, err)
		r.Header.Set("Content-Type", "application/json")
		set(r)
		res, err := http.DefaultClient.Do(r)
		require.NoError(t, err)
		defer res.Body.Close()
		return res.StatusCode
	}
	require.Equal(t, http.StatusAccepted, post(withBearer(laptop.Access)), "the connection that opened it")
	require.Equal(t, http.StatusAccepted, post(withBearer(laptop.refreshed(t, h).Access)), "the same connection, a rotated token")
	require.Equal(t, http.StatusForbidden, post(withBearer(phone.Access)), "the same person's other connection")
	require.Equal(t, http.StatusForbidden, post(func(r *http.Request) { r.Header.Set("Authorization", "ApiKey "+h.apiKey) }), "the same person's key")
}

// ---- the account's budget ---------------------------------------------------

// A connection's writes count against the account's machine bucket, with its
// keys: twenty connections do not give twenty budgets.
func TestActorLimit_ConnectionSharesTheAccountBucket(t *testing.T) {
	h, cleanup := newActorHarness(t, 3)
	defer cleanup()
	connectionsOn(t, h)
	app := h.newApp(t, "Claude")
	laptop := mintConnectionFor(t, h, app, h.staffID, user.RoleStaff, rw...)
	phone := mintConnectionFor(t, h, app, h.staffID, user.RoleStaff, rw...)
	base := serveMCP(t, h)

	write := func(set func(*http.Request)) int {
		resp := switchRequest(t, base, http.MethodPost, "/mcp/message?sessionId=nothing", set)
		_ = readBody(t, resp)
		return resp.StatusCode
	}
	// Three writes, on three credentials of one account, spend the one budget:
	// a connection, another connection, and a key.
	require.NotEqual(t, http.StatusTooManyRequests, write(withBearer(laptop.Access)))
	require.NotEqual(t, http.StatusTooManyRequests, write(withBearer(phone.Access)))
	require.NotEqual(t, http.StatusTooManyRequests, write(func(r *http.Request) { r.Header.Set("Authorization", "ApiKey "+h.apiKey) }))
	for name, set := range map[string]func(*http.Request){
		"the first connection":  withBearer(laptop.Access),
		"the second connection": withBearer(phone.Access),
		"the key":               func(r *http.Request) { r.Header.Set("Authorization", "ApiKey "+h.apiKey) },
	} {
		require.Equal(t, http.StatusTooManyRequests, write(set), "%s: the account's machine budget is spent", name)
	}
	// Another account's connection has a budget of its own.
	other := mintConnectionFor(t, h, app, h.adminID, user.RoleAdmin, rw...)
	require.NotEqual(t, http.StatusTooManyRequests, write(withBearer(other.Access)))
	// A refused token never spends anybody's: a made-up token is refused before
	// the budget, so a fresh account's connection still has its whole budget.
	for i := 0; i < 5; i++ {
		require.Equal(t, http.StatusUnauthorized, write(withBearer("ghd_at_"+strings.Repeat("A", 43))))
	}
	fresh := mintConnectionFor(t, h, app, h.userID, user.RoleUser, rw...)
	for i := 0; i < 3; i++ {
		require.NotEqual(t, http.StatusTooManyRequests, write(withBearer(fresh.Access)), "write %d of a fresh account's budget", i+1)
	}
	require.Equal(t, http.StatusTooManyRequests, write(withBearer(fresh.Access)), "and its fourth is the one refused")
}

// ---- the viewer ------------------------------------------------------------

// The viewer a connection token builds: the owner's kind, the door MCP, the
// credential an oauth_token that is the connection, a machine with the token's
// scopes. The tool hands it to the doors as it is.
func TestBuildViewer_ConnectionToken(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	mine := ticketFor(t, h, "Mine", h.userID)

	cases := []struct {
		name   string
		owner  uuid.UUID
		role   user.Role
		scopes []string
		kind   viewer.Kind
	}{
		{"a requester", h.userID, user.RoleUser, ro, viewer.Requester},
		{"staff", h.staffID, user.RoleStaff, rw, viewer.Staff},
		{"an administrator", h.adminID, user.RoleAdmin, ro, viewer.Admin},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tok := mintConnection(t, h, tc.owner, tc.role, tc.scopes...)
			spy := &viewerDoors{Server: h.srv}
			m := mcp.New(h.ticketSvc, spy, h.categorySvc).WithCustomFields(h.customFieldSvc)
			ts := httptest.NewServer(h.srv.ProtectMCP(m.Handler()))
			t.Cleanup(ts.Close)
			c := &streamConn{base: ts.URL, url: ts.URL + "/mcp", header: http.Header{}}
			c.header.Set("Authorization", "Bearer "+tok.Access)

			text, isErr := mcpToolText(t, c.call(t, "get_ticket", map[string]any{"id": mine.ID.String()}))
			require.False(t, isErr, text)
			require.Len(t, spy.seen, 1)
			v := spy.seen[0]
			require.Equal(t, tc.kind, v.Kind)
			require.Equal(t, tc.owner, v.UserID)
			require.Equal(t, viewer.ViaMCP, v.Via)
			require.True(t, v.Machine)
			require.Equal(t, tc.scopes, v.Scopes)
			require.Equal(t, viewer.CredentialOAuthToken, v.Credential)
			require.Equal(t, tok.GrantID, v.CredentialID, "the connection, not the token")
		})
	}
}

// The three revocations the root mux makes (the app's own revoke, a replayed
// code, a reused refresh token) have no session, so each entry carries its own
// provenance, and the database accepts it (the CHECKs of 000075 admit
// oauth_token): through the API door, by the connection's own credential.
func TestAuditProvenance_RootMuxEntriesAreExplicit(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	ctx := context.Background()

	type entry struct {
		Via, Kind, Reason string
		ID                uuid.UUID
		Actor             *uuid.UUID
	}
	entryFor := func(t *testing.T, grant uuid.UUID) entry {
		t.Helper()
		var e entry
		var id uuid.NullUUID
		require.NoError(t, h.tx.QueryRowContext(ctx, `
			SELECT via, credential_kind, credential_id, actor_id, before ->> 'connection_reason'
			FROM audit_log WHERE entity_type = 'oauth_grant' AND entity_id = $1 AND action = 'connection_revoked'`, grant).
			Scan(&e.Via, &e.Kind, &e.ID, &id, &e.Reason))
		if id.Valid {
			e.Actor = &id.UUID
		}
		return e
	}

	t.Run("the app revokes", func(t *testing.T) {
		tok := mintConnection(t, h, h.userID, user.RoleUser, rw...)
		requireRevoked200(t, h.revoke(t, url.Values{"token": {tok.Refresh}, "client_id": {tok.App.ClientID}}))
		require.Equal(t, entry{Via: "api", Kind: "oauth_token", ID: tok.GrantID, Reason: "client"}, entryFor(t, tok.GrantID))
	})

	t.Run("a code is replayed", func(t *testing.T) {
		app := h.newApp(t, "Replay")
		code := h.codeFor(t, app, rw...)
		require.Equal(t, http.StatusOK, h.exchange(t, app, code).Code)
		gs := h.grants(t)
		var grant uuid.UUID
		for _, g := range gs {
			if g.Client.ID == app.ID {
				grant = g.ID
			}
		}
		require.NotEqual(t, uuid.Nil, grant)
		requireInvalidGrant(t, h.exchange(t, app, code))
		require.Equal(t, entry{Via: "api", Kind: "oauth_token", ID: grant, Reason: "code_replayed"}, entryFor(t, grant))
	})

	t.Run("a refresh token is reused", func(t *testing.T) {
		tok := mintConnection(t, h, h.userID, user.RoleUser, rw...)
		require.Equal(t, http.StatusOK, h.refresh(t, tok.App, tok.Refresh).Code)
		execSQL(t, h, `UPDATE oauth_tokens SET used_at = clock_timestamp() - interval '1 minute' WHERE kind = 'refresh' AND used_at IS NOT NULL AND grant_id = $1`, tok.GrantID)
		requireInvalidGrant(t, h.refresh(t, tok.App, tok.Refresh))
		require.Equal(t, entry{Via: "api", Kind: "oauth_token", ID: tok.GrantID, Reason: "refresh_reused"}, entryFor(t, tok.GrantID))
	})
}

// ---- where the token may come from -----------------------------------------

// The Origin guard is in front of the token: a page on another site that holds
// a token (a stolen one) is refused before the token is looked at, and no
// challenge is given to it.
func TestConnectionAuth_OriginGuardComesFirst(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	tok := mintConnection(t, h, h.userID, user.RoleUser, rw...)
	execSQL(t, h, `UPDATE oauth_grants SET last_used_at = now() - interval '1 hour' WHERE id = $1`, tok.GrantID)

	for _, bearerToken := range []string{tok.Access, "ghd_at_" + strings.Repeat("A", 43)} {
		resp := switchRequest(t, serveMCP(t, h), http.MethodPost, "/mcp", func(r *http.Request) {
			r.Header.Set("Origin", foreignOrigin)
			r.Header.Set("Authorization", "Bearer "+bearerToken)
		})
		requireOriginRefused(t, resp)
		require.Empty(t, resp.Header.Values("WWW-Authenticate"))
	}
	gs, err := h.connections.ListForUser(context.Background(), h.userID)
	require.NoError(t, err)
	require.True(t, gs[0].LastUsedAt.Before(time.Now().Add(-30*time.Minute)), "the token was not looked at")
}

// The token is read from the Authorization header and nowhere else: a URL or a
// form field ends up in logs, proxies and Referer headers.
func TestConnectionAuth_OnlyTheHeaderCarriesTheToken(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	tok := mintConnection(t, h, h.userID, user.RoleUser, rw...)
	base := serveMCP(t, h)

	for _, path := range []string{"/mcp?access_token=" + tok.Access, "/mcp?token=" + tok.Access, "/mcp?authorization=Bearer+" + tok.Access} {
		resp := switchRequest(t, base, http.MethodPost, path, func(*http.Request) {})
		require.Equal(t, http.StatusUnauthorized, resp.StatusCode, path)
	}
	for _, hdr := range []string{"X-Access-Token", "X-Authorization", "Proxy-Authorization", "Cookie"} {
		resp := switchRequest(t, base, http.MethodPost, "/mcp", func(r *http.Request) { r.Header.Set(hdr, "Bearer "+tok.Access) })
		require.Equal(t, http.StatusUnauthorized, resp.StatusCode, hdr)
	}
	// And the header's scheme is exactly "Bearer ", as the other bearer
	// credential's is: a token under another scheme is nobody.
	for _, scheme := range []string{"ApiKey", "Basic", "Token", "bearer"} {
		resp := switchRequest(t, base, http.MethodPost, "/mcp", func(r *http.Request) { r.Header.Set("Authorization", scheme+" "+tok.Access) })
		require.Equal(t, http.StatusUnauthorized, resp.StatusCode, scheme)
	}
}

// ---- what a request costs, and what a fault does ---------------------------

// Whether connections are effective is read once per /mcp request: ConnectionAuth
// reads it for a connection token and hands the answer on, and mcpChallenge uses
// that answer (reading it itself only when ConnectionAuth did not run). An
// unauthenticated request must not cost more than the two setting reads the
// answer needs beyond the mcp_enabled gate's own, because nothing limits it
// before authentication.
func TestMCPRequest_ConnectionsEffectiveIsReadOnce(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	good := mintConnection(t, h, h.userID, user.RoleUser, rw...)
	rec := useRecordingSettings(h)
	base := serveMCP(t, h)

	// settingReads counts the single-setting statements (the viewer's snapshot
	// of five settings is a different statement and is not counted).
	settingReads := func(set func(*http.Request)) (status, reads int) {
		rec.reset()
		resp := switchRequest(t, base, http.MethodPost, "/mcp", set)
		_ = readBody(t, resp)
		rec.mu.Lock()
		defer rec.mu.Unlock()
		for _, q := range rec.sql {
			if strings.Contains(q, "SELECT value FROM settings WHERE key = $1") {
				reads++
			}
		}
		return resp.StatusCode, reads
	}

	cases := []struct {
		name   string
		set    func(*http.Request)
		status int
		reads  int
	}{
		// The gate reads mcp_enabled (1); the answer takes two more.
		{"no credential", func(*http.Request) {}, http.StatusUnauthorized, 3},
		{"a rejected connection token", withBearer("ghd_at_" + strings.Repeat("A", 43)), http.StatusUnauthorized, 3},
		{"a refresh token as a bearer", withBearer("ghd_rt_" + strings.Repeat("A", 43)), http.StatusUnauthorized, 3},
		{"an accepted connection token", withBearer(good.Access), http.StatusOK, 3},
		{"an API key (nothing asks)", func(r *http.Request) { r.Header.Set("Authorization", "ApiKey "+h.apiKey) }, http.StatusOK, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			status, reads := settingReads(tc.set)
			require.Equal(t, tc.status, status)
			require.Equal(t, tc.reads, reads, "setting reads for the request")
		})
	}
}

// failOneSettingStore is the settings store with the read of one key failing, as
// a database blip that takes one row would.
type failOneSettingStore struct {
	admin.Store
	key string
}

func (f failOneSettingStore) Get(ctx context.Context, key string) ([]byte, error) {
	if key == f.key {
		return nil, errors.New("pq: the database is down at 10.0.0.5")
	}
	return f.Store.Get(ctx, key)
}

// A setting that cannot be read is the server's fault, as the mcp_enabled gate
// treats it: a request carrying a connection token, and the challenge a
// request with none would get, answer 500 and not a bare 401. A healthy token
// must never be told it is bad because the help desk could not look.
func TestMCPRequest_AnUnreadableConnectionsSwitchIs500(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	good := mintConnection(t, h, h.userID, user.RoleUser, rw...)
	require.Equal(t, http.StatusOK, mcpStatus(t, h, good.Access))
	h.srv.SetAdminServiceForTest(admin.NewService(failOneSettingStore{Store: adminstore.New(h.q), key: admin.KeyMCPConnectionsEnabled}))
	base := serveMCP(t, h)

	for name, set := range map[string]func(*http.Request){
		"a healthy token":   withBearer(good.Access),
		"a made-up token":   withBearer("ghd_at_" + strings.Repeat("A", 43)),
		"a refresh token":   withBearer("ghd_rt_" + strings.Repeat("A", 43)),
		"no credential":     func(*http.Request) {},
		"a key that is not": func(r *http.Request) { r.Header.Set("Authorization", "ApiKey nope") },
		"a bearer not ours": withBearer("nope"),
	} {
		resp := switchRequest(t, base, http.MethodPost, "/mcp", set)
		body := readBody(t, resp)
		require.Equal(t, http.StatusInternalServerError, resp.StatusCode, "%s: %s", name, body)
		require.Contains(t, body, "internal_error", name)
		require.NotContains(t, body, "10.0.0.5", name)
		require.Empty(t, resp.Header.Values("WWW-Authenticate"), name)
	}

	// Credentials that never ask are untouched by the fault.
	for name, set := range map[string]func(*http.Request){
		"an API key": func(r *http.Request) { r.Header.Set("Authorization", "ApiKey "+h.apiKey) },
		"a session": func(r *http.Request) {
			r.Header.Set("Cookie", h.sessionCookieFor(t, auth.SessionData{UserID: h.staffID, Role: user.RoleStaff, MFAPassed: true}))
		},
	} {
		resp := switchRequest(t, base, http.MethodPost, "/mcp", set)
		require.Equal(t, http.StatusOK, resp.StatusCode, "%s: %s", name, readBody(t, resp))
	}
}

// The /mcp path's question and the OAuth endpoints' are one question: every
// combination of the two switches gets the same answer from both (the first
// only adds a fault, which the tests above hold).
func TestConnectionsState_AgreesWithConnectionsEffective(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	states := []struct {
		name string
		set  func(key string)
	}{
		{"absent", func(string) {}},
		{"false", func(k string) { require.NoError(t, h.adminSvc.SetBool(ctx, k, false)) }},
		{"true", func(k string) { require.NoError(t, h.adminSvc.SetBool(ctx, k, true)) }},
	}
	for _, conn := range states {
		for _, mcpSwitch := range states {
			t.Run("connections "+conn.name+", mcp "+mcpSwitch.name, func(t *testing.T) {
				execSQL(t, h, `SAVEPOINT combo`)
				defer execSQL(t, h, `ROLLBACK TO SAVEPOINT combo`)
				execSQL(t, h, `DELETE FROM settings WHERE key IN ($1, $2)`, admin.KeyMCPConnectionsEnabled, admin.KeyMCPEnabled)
				conn.set(admin.KeyMCPConnectionsEnabled)
				mcpSwitch.set(admin.KeyMCPEnabled)
				got, err := h.srv.ConnectionsStateForTest(ctx)
				require.NoError(t, err)
				require.Equal(t, h.srv.ConnectionsEffectiveForTest(ctx), got)
			})
		}
	}
}
