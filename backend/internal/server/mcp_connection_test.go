package server_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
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
		})
	}
}
