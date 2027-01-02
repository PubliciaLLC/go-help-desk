package server_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"sort"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/dbgen"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/connection"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// A connection token in the harness: a real grant, made by the real flow
// (authorize, the person's Allow through the Service, the token exchange), so
// the row, the hashes and the audience are exactly what production writes.
//
// mintConnection(t, h, owner, role, scopes...) gives the access and refresh
// token and the connection's id, and leaves mcp_connections_enabled ON. A test
// moves the owner's state with SQL on h.tx (execSQL), which makes an owner
// disabled, demoted or deleted without the lifecycle statements deleting the
// connection first.

// connTok is one connection and the tokens it holds.
type connTok struct {
	Access, Refresh string
	GrantID         uuid.UUID
	App             connection.Client
}

// liveSession is a session row of owner's, the one an approval made directly
// through the Service says it came from (the route passes the session the
// middleware authenticated; the Service checks it still exists).
func (h *harness) liveSession(t *testing.T, owner uuid.UUID) string {
	t.Helper()
	id := "test-session-" + uuid.NewString()
	require.NoError(t, h.q.UpsertSession(context.Background(), dbgen.UpsertSessionParams{
		ID: id, UserID: uuid.NullUUID{UUID: owner, Valid: true}, Data: []byte{0}, LifetimeSeconds: 3600,
		AccountEpoch: h.epochOf(t, owner),
	}))
	return id
}

// mintConnection approves a connection of owner (who holds role now) for the
// scopes, and exchanges the code. connections are switched on.
func mintConnection(t *testing.T, h *harness, owner uuid.UUID, role user.Role, scopes ...string) connTok {
	t.Helper()
	connectionsOn(t, h)
	app := h.newApp(t, "Claude")
	return mintConnectionFor(t, h, app, owner, role, scopes...)
}

// mintConnectionFor is mintConnection for an app already registered, so two
// devices of one person (two connections of one app) can be made.
func mintConnectionFor(t *testing.T, h *harness, app connection.Client, owner uuid.UUID, role user.Role, scopes ...string) connTok {
	t.Helper()
	ctx := context.Background()
	rr := h.oauthAuthorize(t, authQuery(app))
	handle, binding := handleAndBinding(t, rr)
	to, err := h.connections.Approve(ctx, connection.ApproveInput{
		Handle: handle, Binding: binding, UserID: owner, SessionID: h.liveSession(t, owner), ShownRole: role, Scopes: scopes,
	})
	require.NoError(t, err)
	u, err := url.Parse(to)
	require.NoError(t, err)
	code := u.Query().Get("code")
	require.NotEmpty(t, code)

	res := h.exchange(t, app, code)
	require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	b := jsonOf(t, res)
	access, refresh := b["access_token"].(string), b["refresh_token"].(string)
	owned, err := h.connections.LookupToken(ctx, access)
	require.NoError(t, err)
	return connTok{Access: access, Refresh: refresh, GrantID: owned.GrantID, App: app}
}

// refreshed is the connection after the app refreshed: another access token of
// the same connection.
func (c connTok) refreshed(t *testing.T, h *harness) connTok {
	t.Helper()
	res := h.refresh(t, c.App, c.Refresh)
	require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	b := jsonOf(t, res)
	c.Access, c.Refresh = b["access_token"].(string), b["refresh_token"].(string)
	return c
}

// execSQL runs a statement on the harness transaction: the fixture moves a row
// the lifecycle statements would have deleted the connection with.
func execSQL(t *testing.T, h *harness, q string, args ...any) {
	t.Helper()
	_, err := h.tx.ExecContext(context.Background(), q, args...)
	require.NoError(t, err, q)
}

// mcpAs is a Streamable HTTP client of a fresh ProtectMCP carrying the Bearer
// token ("" carries none).
func mcpAs(t *testing.T, h *harness, bearerToken string) *streamConn {
	t.Helper()
	c := openStream(t, h, "")
	if bearerToken != "" {
		c.header.Set("Authorization", "Bearer "+bearerToken)
	}
	return c
}

// toolNames is what tools/list answers the client, sorted.
func toolNames(t *testing.T, c *streamConn) []string {
	t.Helper()
	resp, body := c.rpc(t, "tools/list", nil)
	require.Equal(t, http.StatusOK, resp.StatusCode, body)
	var list struct {
		Result struct {
			Tools []struct {
				Name string `json:"name"`
			} `json:"tools"`
		} `json:"result"`
	}
	require.NoError(t, json.Unmarshal([]byte(body), &list), body)
	names := []string{}
	for _, tl := range list.Result.Tools {
		names = append(names, tl.Name)
	}
	sort.Strings(names)
	return names
}

// mcpStatus is the status POST /mcp answers a client with this Bearer token.
func mcpStatus(t *testing.T, h *harness, bearerToken string) int {
	t.Helper()
	resp, _ := mcpAs(t, h, bearerToken).rpc(t, "tools/list", nil)
	return resp.StatusCode
}
