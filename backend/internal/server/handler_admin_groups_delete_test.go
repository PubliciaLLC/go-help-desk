package server_test

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/group"
)

// Deleting a group (S-4, 1.3.0) deletes only a group no ticket holds, and is not
// the catch-all. A held group answers 409 group_in_use and changes nothing.

func keyedDelete(t *testing.T, h *harness, token, path string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodDelete, path, bytes.NewReader(nil))
	req.Header.Set("Authorization", "ApiKey "+token)
	rr := httptest.NewRecorder()
	h.srv.ServeHTTP(rr, req)
	return rr
}

func TestDeleteGroup_UnusedAnswers204AndIsAudited(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	g, err := h.groupSvc.Create(ctx, "Unused Desk", "")
	require.NoError(t, err)

	res := h.doAsAdmin(t, http.MethodDelete, "/api/v1/admin/groups/"+g.ID.String(), nil)
	res.Body.Close()
	require.Equal(t, http.StatusNoContent, res.StatusCode)

	_, err = h.groupSvc.GetByID(ctx, g.ID)
	require.ErrorIs(t, err, group.ErrNotFound)
	entries := groupAuditEntries(t, h, g.ID)
	require.Len(t, entries, 1)
	require.Equal(t, "group_deleted", entries[0].Action)
	require.Equal(t, "Unused Desk", entries[0].Before["group_name"])
	require.Equal(t, h.adminID, *entries[0].ActorID)
}

func TestDeleteGroup_HeldAnswers409AndChangesNothing(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	g, err := h.groupSvc.Create(ctx, "Held Desk", "")
	require.NoError(t, err)
	id := createTicketAsAdmin(t, h, "holds the desk")
	res := h.doAsAdmin(t, http.MethodPatch, "/api/v1/tickets/"+id, map[string]any{"assignee_group_id": g.ID.String()})
	require.Equal(t, http.StatusOK, res.StatusCode)
	before := len(groupAuditEntries(t, h, g.ID))

	res = h.doAsAdmin(t, http.MethodDelete, "/api/v1/admin/groups/"+g.ID.String(), nil)
	body := readBody(t, res)
	require.Equal(t, http.StatusConflict, res.StatusCode, body)
	require.Contains(t, body, "group_in_use")
	require.Contains(t, body, `"message":"This group is used by tickets, so it cannot be deleted. Archive it instead."`, "a clean sentence, with no Go wrap prefix")

	_, err = h.groupSvc.GetByID(ctx, g.ID)
	require.NoError(t, err, "the group is still there")
	tk, err := h.ticketSvc.GetByID(ctx, uuid.MustParse(id))
	require.NoError(t, err)
	require.NotNil(t, tk.AssigneeGroupID)
	require.Equal(t, g.ID, *tk.AssigneeGroupID, "the ticket keeps its group")
	require.Len(t, groupAuditEntries(t, h, g.ID), before, "a refused delete writes no entry")
}

// A group a ticket held and was moved away from is held by no ticket now, so it
// is deleted (204). "Holds now", not "ever held": the rule reads the current group.
func TestDeleteGroup_HeldThenMovedAwayAnswers204(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	old, err := h.groupSvc.Create(ctx, "Moved Away Desk", "")
	require.NoError(t, err)
	other, err := h.groupSvc.Create(ctx, "Receiving Desk", "")
	require.NoError(t, err)
	id := createTicketAsAdmin(t, h, "was on the desk, then moved")
	res := h.doAsAdmin(t, http.MethodPatch, "/api/v1/tickets/"+id, map[string]any{"assignee_group_id": old.ID.String()})
	require.Equal(t, http.StatusOK, res.StatusCode)
	res = h.doAsAdmin(t, http.MethodPatch, "/api/v1/tickets/"+id, map[string]any{"assignee_group_id": other.ID.String()})
	require.Equal(t, http.StatusOK, res.StatusCode)

	res = h.doAsAdmin(t, http.MethodDelete, "/api/v1/admin/groups/"+old.ID.String(), nil)
	body := readBody(t, res)
	require.Equal(t, http.StatusNoContent, res.StatusCode, body)
	_, err = h.groupSvc.GetByID(ctx, old.ID)
	require.ErrorIs(t, err, group.ErrNotFound)
}

// The catch-all group cannot be deleted: 409 group_is_auto_assign, nothing changes.
func TestDeleteGroup_CatchAllAnswers409(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	g, err := h.groupSvc.Create(ctx, "Catch All Delete", "")
	require.NoError(t, err)
	status, body := patchSettings(t, h, map[string]any{"auto_assign_group_id": g.ID.String()})
	require.Equal(t, http.StatusNoContent, status, body)

	res := h.doAsAdmin(t, http.MethodDelete, "/api/v1/admin/groups/"+g.ID.String(), nil)
	text := readBody(t, res)
	require.Equal(t, http.StatusConflict, res.StatusCode, text)
	require.Contains(t, text, "group_is_auto_assign")

	_, err = h.groupSvc.GetByID(ctx, g.ID)
	require.NoError(t, err, "the catch-all group is still there")
}

// An administrator's key with groups:write may delete an unused group, and the
// entry names the key and its owner. A held group is refused the same way.
func TestDeleteGroup_ByAdminKeyWithGroupsWrite(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	unused, err := h.groupSvc.Create(ctx, "Keyed Unused", "")
	require.NoError(t, err)
	held, err := h.groupSvc.Create(ctx, "Keyed Held", "")
	require.NoError(t, err)
	id := createTicketAsAdmin(t, h, "keyed hold")
	res := h.doAsAdmin(t, http.MethodPatch, "/api/v1/tickets/"+id, map[string]any{"assignee_group_id": held.ID.String()})
	require.Equal(t, http.StatusOK, res.StatusCode)

	token := adminKeyWithScopes(t, h, "groups:write")
	rr := keyedDelete(t, h, token, "/api/v1/admin/groups/"+unused.ID.String())
	require.Equal(t, http.StatusNoContent, rr.Code, rr.Body.String())
	entries := groupAuditEntries(t, h, unused.ID)
	require.Len(t, entries, 1)
	require.Equal(t, "api", entries[0].Via)
	require.Equal(t, "api_key", entries[0].CredentialKind)
	require.Equal(t, h.adminID, *entries[0].ActorID)

	rr = keyedDelete(t, h, token, "/api/v1/admin/groups/"+held.ID.String())
	require.Equal(t, http.StatusConflict, rr.Code, rr.Body.String())
}
