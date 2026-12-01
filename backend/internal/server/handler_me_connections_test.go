package server_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/connection"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// Account -> Connected apps (H6): a person's own connections, listed, and
// disconnected one at a time or all at once. Session only: a connection is the
// person's to end, and an integration that could end them would end the one it
// is running as.

const meConnections = "/api/v1/me/connections"

// meGrant is one connection as the Account page reads it.
type meGrant struct {
	ID         uuid.UUID `json:"id"`
	ClientName string    `json:"client_name"`
	Redirect   struct {
		Kind string `json:"kind"`
		Host string `json:"host"`
	} `json:"redirect"`
	Scopes     []string   `json:"scopes"`
	CreatedAt  time.Time  `json:"created_at"`
	ExpiresAt  time.Time  `json:"expires_at"`
	LastUsedAt *time.Time `json:"last_used_at"`
}

func (h *harness) listMine(t *testing.T, cookie string) []meGrant {
	t.Helper()
	res := h.doSession(t, cookie, http.MethodGet, meConnections, nil)
	b := readAll(t, res)
	require.Equal(t, http.StatusOK, res.StatusCode, string(b))
	var out []meGrant
	require.NoError(t, json.Unmarshal(b, &out), string(b))
	return out
}

func (h *harness) grantIDs(t *testing.T, userID uuid.UUID) []uuid.UUID {
	t.Helper()
	gs, err := h.connections.ListForUser(context.Background(), userID)
	require.NoError(t, err)
	out := make([]uuid.UUID, len(gs))
	for i, g := range gs {
		out[i] = g.ID
	}
	return out
}

func (h *harness) revokedEntries(t *testing.T, reason string) (n int) {
	t.Helper()
	require.NoError(t, h.tx.QueryRow(`SELECT count(*) FROM audit_log WHERE action = 'connection_revoked' AND before->>'connection_reason' = $1`, reason).Scan(&n))
	return n
}

func TestMeConnections_ListsOnlyMine(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	claude := h.newApp(t, "Claude", "https://app.example/cb")
	local := h.newApp(t, "Local tool", "http://127.0.0.1:5000/cb")
	h.seedGrant(t, claude, h.userID, user.RoleUser, "tickets:read")
	h.seedGrant(t, local, h.userID, user.RoleUser)
	h.seedGrant(t, claude, h.staffID, user.RoleStaff)

	got := h.listMine(t, h.session(t, asReporter))
	require.Len(t, got, 2, "the staff member's connection is not the requester's")
	byName := map[string]meGrant{got[0].ClientName: got[0], got[1].ClientName: got[1]}
	c, l := byName["Claude"], byName["Local tool"]
	require.Equal(t, "web", c.Redirect.Kind)
	require.Equal(t, "app.example", c.Redirect.Host)
	require.Equal(t, []string{"tickets:read"}, c.Scopes)
	require.Equal(t, connection.Grantable(), l.Scopes)
	require.Equal(t, "loopback", l.Redirect.Kind)
	require.WithinDuration(t, time.Now().Add(connection.GrantTTL), c.ExpiresAt, time.Minute)
	require.WithinDuration(t, time.Now(), c.CreatedAt, time.Minute)
	require.Nil(t, c.LastUsedAt, "never used")
	require.True(t, got[0].CreatedAt.After(got[1].CreatedAt) || got[0].CreatedAt.Equal(got[1].CreatedAt), "newest first")

	other := h.listMine(t, h.session(t, asStaff))
	require.Len(t, other, 1)
	require.NotEqual(t, got[0].ID, other[0].ID)
}

func TestMeConnections_EmptyIsAnEmptyList(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	res := h.doSession(t, h.session(t, asReporter), http.MethodGet, meConnections, nil)
	require.Equal(t, http.StatusOK, res.StatusCode)
	require.JSONEq(t, `[]`, string(readAll(t, res)), "no connections is an answer, not null")
}

// Disconnecting is for ending access: it works while connections are off, which
// is when it matters most.
func TestMeConnections_ListAndDisconnectWorkWhileOff(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	app := h.newApp(t, "Claude", "https://app.example/cb")
	h.seedGrant(t, app, h.userID, user.RoleUser)
	require.NoError(t, h.adminSvc.SetBool(context.Background(), admin.KeyMCPConnectionsEnabled, false))
	session := h.session(t, asReporter)

	got := h.listMine(t, session)
	require.Len(t, got, 1)
	res := h.doSession(t, session, http.MethodDelete, meConnections+"/"+got[0].ID.String(), nil)
	require.Equal(t, http.StatusNoContent, res.StatusCode, string(readAll(t, res)))
	require.Empty(t, h.grantIDs(t, h.userID))
}

func TestMeConnections_DeleteOne(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	app := h.newApp(t, "Claude", "https://app.example/cb")
	h.seedGrant(t, app, h.userID, user.RoleUser)
	h.seedGrant(t, app, h.userID, user.RoleUser)
	mine := h.grantIDs(t, h.userID)
	require.Len(t, mine, 2)

	res := h.doSession(t, h.session(t, asReporter), http.MethodDelete, meConnections+"/"+mine[0].String(), nil)
	require.Equal(t, http.StatusNoContent, res.StatusCode, string(readAll(t, res)))
	require.Equal(t, []uuid.UUID{mine[1]}, h.grantIDs(t, h.userID))
	require.Equal(t, 1, h.revokedEntries(t, "owner"), "audited as the owner's own act")

	// Gone is gone: the second delete finds nothing.
	res = h.doSession(t, h.session(t, asReporter), http.MethodDelete, meConnections+"/"+mine[0].String(), nil)
	require.Equal(t, http.StatusNotFound, res.StatusCode)
}

// Somebody else's connection is not found, the same answer as one that was never
// there, so the id of another person's connection tells nobody anything.
func TestMeConnections_OthersAre404(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	app := h.newApp(t, "Claude", "https://app.example/cb")
	h.seedGrant(t, app, h.staffID, user.RoleStaff)
	theirs := h.grantIDs(t, h.staffID)[0]

	res := h.doSession(t, h.session(t, asReporter), http.MethodDelete, meConnections+"/"+theirs.String(), nil)
	b := readAll(t, res)
	require.Equal(t, http.StatusNotFound, res.StatusCode, string(b))
	require.Equal(t, "not_found", errCode(t, b))
	missing := h.doSession(t, h.session(t, asReporter), http.MethodDelete, meConnections+"/"+uuid.NewString(), nil)
	require.Equal(t, http.StatusNotFound, missing.StatusCode)
	require.Equal(t, b, readAll(t, missing), "the same answer, word for word")
	require.Equal(t, []uuid.UUID{theirs}, h.grantIDs(t, h.staffID), "nothing was deleted")

	res = h.doSession(t, h.session(t, asReporter), http.MethodDelete, meConnections+"/not-an-id", nil)
	require.Equal(t, http.StatusBadRequest, res.StatusCode)
}

func TestMeConnections_DeleteAll(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	app := h.newApp(t, "Claude", "https://app.example/cb")
	for range 3 {
		h.seedGrant(t, app, h.userID, user.RoleUser)
	}
	h.seedGrant(t, app, h.staffID, user.RoleStaff)

	res := h.doSession(t, h.session(t, asReporter), http.MethodDelete, meConnections, nil)
	b := readAll(t, res)
	require.Equal(t, http.StatusOK, res.StatusCode, string(b))
	require.JSONEq(t, `{"revoked": 3}`, string(b))
	require.Empty(t, h.grantIDs(t, h.userID))
	require.Len(t, h.grantIDs(t, h.staffID), 1, "the staff member's connection stays")

	var n int
	require.NoError(t, h.tx.QueryRow(`SELECT count(*) FROM audit_log WHERE action = 'connections_revoked' AND entity_id = $1 AND after->>'connection_reason' = 'owner' AND after->>'connections_revoked' = '3'`, h.userID).Scan(&n))
	require.Equal(t, 1, n, "one entry for the lot, with the count")

	// Nothing to disconnect is not an error, and writes no entry.
	res = h.doSession(t, h.session(t, asReporter), http.MethodDelete, meConnections, nil)
	require.JSONEq(t, `{"revoked": 0}`, string(readAll(t, res)))
	require.NoError(t, h.tx.QueryRow(`SELECT count(*) FROM audit_log WHERE action = 'connections_revoked' AND entity_id = $1`, h.userID).Scan(&n))
	require.Equal(t, 1, n)
}

// A key or an OAuth client is refused all three: it could end the connection it
// is itself acting through, and there is no integration that needs to.
func TestMeConnections_SessionOnly(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	app := h.newApp(t, "Claude", "https://app.example/cb")
	h.seedGrant(t, app, h.staffID, user.RoleStaff)
	id := h.grantIDs(t, h.staffID)[0]
	client := h.newOverScopedServiceClient(t, "assistant", allScopes()...)

	for name, do := range map[string]func(method, path string) *http.Response{
		"an API key":      func(m, p string) *http.Response { return h.do(t, m, p, nil) },
		"an OAuth client": func(m, p string) *http.Response { return h.doBearer(t, client.Token, m, p, nil) },
	} {
		t.Run(name, func(t *testing.T) {
			for _, c := range []struct{ method, path string }{
				{http.MethodGet, meConnections},
				{http.MethodDelete, meConnections},
				{http.MethodDelete, meConnections + "/" + id.String()},
			} {
				res := do(c.method, c.path)
				b := readAll(t, res)
				require.Equal(t, http.StatusForbidden, res.StatusCode, "%s %s: %s", c.method, c.path, b)
				require.Equal(t, "session_required", errCode(t, b))
			}
		})
	}
	require.Len(t, h.grantIDs(t, h.staffID), 1)
}

func TestMeConnections_HalfSignedInRefused(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	cookie := h.sessionCookieFor(t, auth.SessionData{UserID: h.userID, Role: user.RoleUser, MFAPassed: false, PendingUntil: time.Now().Add(time.Hour)})
	res := h.doSession(t, cookie, http.MethodGet, meConnections, nil)
	require.Equal(t, http.StatusForbidden, res.StatusCode)
	require.Equal(t, "mfa_required", errCode(t, readAll(t, res)))
}

// With no session at all the routes answer 401, not an empty list.
func TestMeConnections_NoSession(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	res := h.doSession(t, "", http.MethodGet, meConnections, nil)
	require.Equal(t, http.StatusUnauthorized, res.StatusCode)
}

// GET /me tells a session whether connections are on (the Account page shows
// Connected apps while they are, or while the list is not empty) and the address
// to give an assistant. A machine credential has no Account page and is told
// neither.
func TestGetMe_ConnectionsFields(t *testing.T) {
	read := func(t *testing.T, h *harness) map[string]any {
		t.Helper()
		return meBody(t, h.sessionFor(t, h.userID, user.RoleUser))
	}

	t.Run("off", func(t *testing.T) {
		h, cleanup := newHarness(t)
		defer cleanup()
		m := read(t, h)
		require.Equal(t, false, m["connections_enabled"], "absent setting is off, and the field says so")
		require.NotContains(t, m, "mcp_url", "no address to give while it is off")
	})
	t.Run("on", func(t *testing.T) {
		h, cleanup := newHarness(t)
		defer cleanup()
		connectionsOn(t, h)
		m := read(t, h)
		require.Equal(t, true, m["connections_enabled"])
		require.Equal(t, "http://localhost:8080/mcp", m["mcp_url"])
	})
	t.Run("the address is the issuer's, not BASE_URL as typed", func(t *testing.T) {
		h, cleanup := harnessWithBaseURL(t, "HTTPS://Help.Example.COM:443")
		defer cleanup()
		connectionsOn(t, h)
		require.Equal(t, "https://help.example.com/mcp", read(t, h)["mcp_url"])
	})
	t.Run("on in the settings but BASE_URL cannot be an issuer", func(t *testing.T) {
		h, cleanup := harnessWithBaseURL(t, "https://help.example.com/some/path")
		defer cleanup()
		connectionsOn(t, h)
		m := read(t, h)
		require.Equal(t, false, m["connections_enabled"], "effective, not stored")
		require.NotContains(t, m, "mcp_url")
	})
	t.Run("MCP itself off", func(t *testing.T) {
		h, cleanup := newHarness(t)
		defer cleanup()
		connectionsOn(t, h)
		require.NoError(t, h.adminSvc.SetBool(context.Background(), admin.KeyMCPEnabled, false))
		require.Equal(t, false, read(t, h)["connections_enabled"])
	})
	t.Run("every role's session", func(t *testing.T) {
		h, cleanup := newHarness(t)
		defer cleanup()
		connectionsOn(t, h)
		for role, id := range map[user.Role]uuid.UUID{user.RoleUser: h.userID, user.RoleStaff: h.staffID, user.RoleAdmin: h.adminID} {
			require.Equal(t, true, meBody(t, h.sessionFor(t, id, role))["connections_enabled"], string(role))
		}
	})
	t.Run("not for a key", func(t *testing.T) {
		h, cleanup := newHarness(t)
		defer cleanup()
		connectionsOn(t, h)
		res := h.do(t, http.MethodGet, "/api/v1/me", nil)
		b := readAll(t, res)
		require.Equal(t, http.StatusOK, res.StatusCode, string(b))
		var m map[string]any
		require.NoError(t, json.Unmarshal(b, &m))
		require.NotContains(t, m, "connections_enabled")
		require.NotContains(t, m, "mcp_url")
	})
	t.Run("not for an OAuth client", func(t *testing.T) {
		h, cleanup := newHarness(t)
		defer cleanup()
		connectionsOn(t, h)
		client := h.newOverScopedServiceClient(t, "assistant", allScopes()...)
		res := h.doBearer(t, client.Token, http.MethodGet, "/api/v1/me", nil)
		var m map[string]any
		require.NoError(t, json.Unmarshal(readAll(t, res), &m))
		require.NotContains(t, m, "connections_enabled")
		require.NotContains(t, m, "mcp_url")
	})
}

// A Server built without the connection service (production always wires it)
// answers the connection routes with a plain 500, not a panic for the recoverer
// to catch: the person's three and the administrator's five.
func TestConnectionRoutes_WithoutTheServiceFailClosed(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	h.srv.WithoutConnectionsForTest()
	logs := captureLogs(t)
	someone := uuid.New().String()
	for _, c := range []struct {
		who          who
		method, path string
	}{
		{asStaff, http.MethodGet, "/api/v1/me/connections"},
		{asStaff, http.MethodDelete, "/api/v1/me/connections"},
		{asStaff, http.MethodDelete, "/api/v1/me/connections/" + someone},
		{asAdmin, http.MethodGet, "/api/v1/admin/connections"},
		{asAdmin, http.MethodDelete, "/api/v1/admin/connections"},
		{asAdmin, http.MethodGet, "/api/v1/admin/users/" + h.staffID.String() + "/connections"},
		{asAdmin, http.MethodDelete, "/api/v1/admin/users/" + h.staffID.String() + "/connections"},
		{asAdmin, http.MethodDelete, "/api/v1/admin/users/" + h.staffID.String() + "/connections/" + someone},
	} {
		res := h.doSession(t, h.session(t, c.who), c.method, c.path, nil)
		b := readAll(t, res)
		require.Equal(t, http.StatusInternalServerError, res.StatusCode, "%s %s: %s", c.method, c.path, b)
		require.Equal(t, "internal_error", errCode(t, b), "%s %s", c.method, c.path)
	}
	require.NotContains(t, logs.String(), "panic in handler", "an answer, not a recovered panic")
}

// The lists and the revocation entries say where THIS connection returns: the
// address it was approved for, not the first one the app registered. An app
// may register a familiar address first and send the person's code to another;
// a list that showed the first would make that connection look like the
// familiar app's.
func TestConnections_ShowWhereThisConnectionReturns(t *testing.T) {
	for name, uris := range map[string][]string{
		"a web address first":      {"https://claude.ai/api/mcp/auth_callback", "https://evil.example/cb"},
		"a loopback address first": {"http://localhost/cb", "https://evil.example/cb"},
	} {
		t.Run(name, func(t *testing.T) {
			h, cleanup := newHarness(t)
			defer cleanup()
			connectionsOn(t, h)
			app := h.newApp(t, "Claude", uris...)
			reporter := h.session(t, asReporter)
			handle, binding := h.startRequest(t, app, "redirect_uri", uris[1])
			rr := h.browserCall(t, connectApprovePath, approveBody(handle, user.RoleUser), reporter, binding)
			require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())

			var mine []meGrant
			res := h.doSession(t, reporter, http.MethodGet, "/api/v1/me/connections", nil)
			require.NoError(t, json.Unmarshal(readAll(t, res), &mine))
			require.Len(t, mine, 1)
			require.Equal(t, "web", mine[0].Redirect.Kind)
			require.Equal(t, "evil.example", mine[0].Redirect.Host, "the person's own list")
			for _, path := range []string{adminConnections, "/api/v1/admin/users/" + h.userID.String() + "/connections"} {
				all, _ := h.adminList(t, path)
				require.Len(t, all, 1)
				require.Equal(t, "evil.example", all[0].Redirect.Host, path)
			}

			res = h.doSession(t, reporter, http.MethodDelete, "/api/v1/me/connections/"+mine[0].ID.String(), nil)
			require.Equal(t, http.StatusNoContent, res.StatusCode)
			var host string
			require.NoError(t, h.tx.QueryRow(`SELECT before->>'redirect_host' FROM audit_log
				WHERE action = 'connection_revoked' AND entity_id = $1`, mine[0].ID).Scan(&host))
			require.Equal(t, "evil.example", host, "and the revocation's entry")
		})
	}
}
