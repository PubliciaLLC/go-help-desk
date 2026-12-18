package server_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/group"
)

// An archived group (S-4) is never newly picked: an assignment naming it is
// refused on every door, routing skips it, and the catch-all setting refuses it.
// The group a ticket already holds is not a new pick, so re-sending it works.

// archiveGroup archives a group through the domain, as the admin PATCH does.
func archiveGroup(t *testing.T, h *harness, g group.Group) {
	t.Helper()
	g.Active = false
	require.NoError(t, h.groupSvc.Update(context.Background(), g, nil))
}

// createTicketAsAdmin files a ticket through POST /tickets and returns its id.
func createTicketAsAdmin(t *testing.T, h *harness, subject string) string {
	t.Helper()
	res := h.doAsAdmin(t, http.MethodPost, "/api/v1/tickets", map[string]any{
		"subject": subject, "description": "x", "category_id": h.catID.String(),
	})
	require.Equal(t, http.StatusCreated, res.StatusCode)
	var created struct {
		ID string `json:"id"`
	}
	require.NoError(t, json.NewDecoder(res.Body).Decode(&created))
	return created.ID
}

func TestPatchTicket_AssigningAnArchivedGroupAnswers400(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	g, err := h.groupSvc.Create(ctx, "Archived Pick", "")
	require.NoError(t, err)
	archiveGroup(t, h, g)
	id := createTicketAsAdmin(t, h, "pick an archived group")

	res := h.doAsAdmin(t, http.MethodPatch, "/api/v1/tickets/"+id, map[string]any{"assignee_group_id": g.ID.String()})
	require.Equal(t, http.StatusBadRequest, res.StatusCode, readBody(t, res))

	tk, err := h.ticketSvc.GetByID(ctx, uuid.MustParse(id))
	require.NoError(t, err)
	require.Nil(t, tk.AssigneeGroupID, "nothing was assigned")
}

func TestPatchTicket_AssignToMeKeepsAnArchivedGroup(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	g, err := h.groupSvc.Create(ctx, "Held Then Archived", "")
	require.NoError(t, err)
	id := createTicketAsAdmin(t, h, "held group")
	res := h.doAsAdmin(t, http.MethodPatch, "/api/v1/tickets/"+id, map[string]any{"assignee_group_id": g.ID.String()})
	require.Equal(t, http.StatusOK, res.StatusCode, readBody(t, res))
	archiveGroup(t, h, g)

	// "Assign to me" sends the group back with the user.
	res = h.doAsAdmin(t, http.MethodPatch, "/api/v1/tickets/"+id, map[string]any{
		"assignee_user_id": h.adminID.String(), "assignee_group_id": g.ID.String(),
	})
	require.Equal(t, http.StatusOK, res.StatusCode, readBody(t, res))
	tk, err := h.ticketSvc.GetByID(ctx, uuid.MustParse(id))
	require.NoError(t, err)
	require.NotNil(t, tk.AssigneeGroupID)
	require.Equal(t, g.ID, *tk.AssigneeGroupID, "the archived group the ticket holds is kept")
}

func TestRouting_ScopeMatchSkipsAnArchivedGroup(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	// "Aardvark" sorts first by name, so the scope rule would pick it if it were active.
	aardvark, err := h.groupSvc.Create(ctx, "Aardvark Desk", "")
	require.NoError(t, err)
	badger, err := h.groupSvc.Create(ctx, "Badger Desk", "")
	require.NoError(t, err)
	for _, g := range []group.Group{aardvark, badger} {
		require.NoError(t, h.groupSvc.AddScope(ctx, group.GroupScope{GroupID: g.ID, CategoryID: h.catID}))
	}
	archiveGroup(t, h, aardvark)

	id := createTicketAsAdmin(t, h, "routed past the archived group")
	tk, err := h.ticketSvc.GetByID(ctx, uuid.MustParse(id))
	require.NoError(t, err)
	require.NotNil(t, tk.AssigneeGroupID)
	require.Equal(t, badger.ID, *tk.AssigneeGroupID)
}

func TestAutoAssignGroup_SavingAnArchivedGroupIsRefused(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	g, err := h.groupSvc.Create(ctx, "Archived Catch-All", "")
	require.NoError(t, err)
	archiveGroup(t, h, g)

	status, body := patchSettings(t, h, map[string]any{admin.KeyAutoAssignGroupID: g.ID.String()})
	require.Equal(t, http.StatusBadRequest, status, body)
	require.Contains(t, body, "invalid_auto_assign")
	require.Contains(t, body, "is archived")
}

func TestAssignTicket_ArchivedGroupIsRefusedOverMCP(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	g, err := h.groupSvc.Create(ctx, "Archived Over MCP", "")
	require.NoError(t, err)
	archiveGroup(t, h, g)
	id := createTicketAsAdmin(t, h, "mcp pick of an archived group")

	c := openMCP(t, h, h.apiKey)
	defer c.closeBody()
	got := mcpRefused(t, c, "assign_ticket", map[string]any{"ticket_id": id, "assignee_group_id": g.ID.String()})
	require.Contains(t, got, "cannot be given a ticket")

	tk, err := h.ticketSvc.GetByID(ctx, uuid.MustParse(id))
	require.NoError(t, err)
	require.Nil(t, tk.AssigneeGroupID)
}

// A person named alone on a ticket that an archived group holds keeps that
// group: the picker sends the user only, and the group is not a new pick.
// Only an explicit group change away from it changes the group.
func TestPatchTicket_UserOnlyAssignKeepsAnArchivedGroup(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	g, err := h.groupSvc.Create(ctx, "Kept When Archived", "")
	require.NoError(t, err)
	id := createTicketAsAdmin(t, h, "user-only on an archived group")
	res := h.doAsAdmin(t, http.MethodPatch, "/api/v1/tickets/"+id, map[string]any{"assignee_group_id": g.ID.String()})
	require.Equal(t, http.StatusOK, res.StatusCode, readBody(t, res))
	archiveGroup(t, h, g)

	res = h.doAsAdmin(t, http.MethodPatch, "/api/v1/tickets/"+id, map[string]any{"assignee_user_id": h.adminID.String()})
	require.Equal(t, http.StatusOK, res.StatusCode, readBody(t, res))
	tk, err := h.ticketSvc.GetByID(ctx, uuid.MustParse(id))
	require.NoError(t, err)
	require.NotNil(t, tk.AssigneeUserID)
	require.NotNil(t, tk.AssigneeGroupID, "a person alone does not clear the archived group")
	require.Equal(t, g.ID, *tk.AssigneeGroupID)
}

// The other half of the user-only rule: a person named alone on a ticket that
// an ACTIVE group holds still clears that group, as it always has. Only an
// archived group is kept.
func TestPatchTicket_UserOnlyAssignClearsAnActiveGroup(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	g, err := h.groupSvc.Create(ctx, "Cleared When Active", "")
	require.NoError(t, err)
	id := createTicketAsAdmin(t, h, "user-only on an active group")
	res := h.doAsAdmin(t, http.MethodPatch, "/api/v1/tickets/"+id, map[string]any{"assignee_group_id": g.ID.String()})
	require.Equal(t, http.StatusOK, res.StatusCode, readBody(t, res))

	res = h.doAsAdmin(t, http.MethodPatch, "/api/v1/tickets/"+id, map[string]any{"assignee_user_id": h.adminID.String()})
	require.Equal(t, http.StatusOK, res.StatusCode, readBody(t, res))
	tk, err := h.ticketSvc.GetByID(ctx, uuid.MustParse(id))
	require.NoError(t, err)
	require.NotNil(t, tk.AssigneeUserID)
	require.Nil(t, tk.AssigneeGroupID, "a person alone clears an active group")
}
