package server_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
)

// #598: a group assignee in an audit diff is named, like a status or a user,
// for every viewer who may read groups. The Activity feed and the Audit Log
// both render `names` with the id as the tooltip, so the server is the fix.

// A group is named by its current name, archived or not. A group deleted since
// (only possible once no ticket holds it) has no row and keeps its bare id.
func TestAuditNames_GroupAssigneeResolves(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	id := createTicketVia(t, h, h.doAsUser)

	active, err := h.groupSvc.Create(ctx, "Network Team", "")
	require.NoError(t, err)
	archived, err := h.groupSvc.Create(ctx, "Old Desk", "")
	require.NoError(t, err)
	g, err := h.groupSvc.GetByID(ctx, archived.ID)
	require.NoError(t, err)
	g.Active = false
	require.NoError(t, h.groupSvc.Update(ctx, g, nil))
	gone, err := h.groupSvc.Create(ctx, "Gone Team", "")
	require.NoError(t, err)

	plantEntry(t, h, id, "planted_group", map[string]any{"assignee_group_id": nil}, map[string]any{"assignee_group_id": active.ID.String()})
	plantEntry(t, h, id, "planted_archived", map[string]any{"assignee_group_id": archived.ID.String()}, map[string]any{"assignee_group_id": nil})
	plantEntry(t, h, id, "planted_gone", map[string]any{"assignee_group_id": gone.ID.String()}, map[string]any{"assignee_group_id": nil})
	require.NoError(t, h.groupSvc.Delete(ctx, gone.ID, nil), "no ticket holds it, so it can go")

	for _, view := range []string{"admin", "ticket"} {
		t.Run(view, func(t *testing.T) {
			body, es := namesView(t, h, h.doAsAdmin, view, id)

			e := entryNamed(t, es, "planted_group")
			require.Equal(t, active.ID.String(), e.After["assignee_group_id"], "the raw id stays in the diff")
			require.Equal(t, namesResolve{Name: "Network Team"}, e.Names[active.ID.String()])

			e = entryNamed(t, es, "planted_archived")
			require.Equal(t, archived.ID.String(), e.Before["assignee_group_id"])
			require.Equal(t, namesResolve{Name: "Old Desk"}, e.Names[archived.ID.String()])

			e = entryNamed(t, es, "planted_gone")
			require.Equal(t, gone.ID.String(), e.Before["assignee_group_id"], "a deleted group keeps its id")
			require.NotContains(t, e.Names, gone.ID.String())
			require.NotContains(t, body, "Gone Team")
		})
	}
}

// A group name is shown to a person at their browser always, and to an API key
// or OAuth client only with groups:read, as on the groups routes: a name says
// more than an id does.
func TestAuditNames_GroupNamesFollowGroupsRead(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	require.NoError(t, h.adminSvc.SetBool(ctx, admin.KeyStaffCanViewTicketChangeHistory, true))
	id := createTicketVia(t, h, h.do)
	grp, err := h.groupSvc.Create(ctx, "Secret Squirrels", "")
	require.NoError(t, err)
	newID := statusID(t, h, ticket.StatusNameNew)
	plantEntry(t, h, id, "planted_group", nil, map[string]any{
		"assignee_group_id": grp.ID.String(), "status_id": newID,
	})

	asKey := func(tok string) func(*testing.T, string, string, any) *http.Response {
		return func(t *testing.T, m, p string, b any) *http.Response { return withKey(t, h, tok, m, p, b) }
	}
	// A real cookie session, which h.do and h.doAsAdmin are not: they send an
	// API key holding every scope. The session exemption in mayReadGroups is
	// pinned only by these.
	asSession := func(w who) func(*testing.T, string, string, any) *http.Response {
		return func(t *testing.T, m, p string, b any) *http.Response {
			return h.doSession(t, h.session(t, w), m, p, b)
		}
	}
	cases := []struct {
		name  string
		view  string
		do    func(*testing.T, string, string, any) *http.Response
		named bool
	}{
		{"staff key tickets:read only", "ticket", asKey(h.keyWithScopes(t, h.staffID, "tickets:read")), false},
		{"staff key tickets:read and groups:read", "ticket", asKey(h.keyWithScopes(t, h.staffID, "tickets:read", "groups:read")), true},
		{"staff browser session", "ticket", asSession(asStaff), true},
		{"admin browser session, ticket feed", "ticket", asSession(asAdmin), true},
		{"admin browser session, admin log", "admin", asSession(asAdmin), true},
		{"admin key audit:read only", "admin", asKey(mintKey(t, h, []string{"audit:read"})), false},
		{"admin key audit:read and groups:read", "admin", asKey(mintKey(t, h, []string{"audit:read", "groups:read"})), true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			body, es := namesView(t, h, tc.do, tc.view, id)
			e := entryNamed(t, es, "planted_group")
			// Not vacuous: the status in the same entry is named for everyone.
			require.Equal(t, namesResolve{Name: ticket.StatusNameNew}, e.Names[newID])
			require.Equal(t, grp.ID.String(), e.After["assignee_group_id"], "the id is always there")
			if tc.named {
				require.Equal(t, namesResolve{Name: "Secret Squirrels"}, e.Names[grp.ID.String()])
				return
			}
			require.NotContains(t, e.Names, grp.ID.String())
			require.NotContains(t, body, "Secret Squirrels")
		})
	}
}
