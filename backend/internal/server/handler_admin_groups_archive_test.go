package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
)

// Archiving a group (1.3.0): PATCH active false hides it from new picks and keeps
// it for the tickets that hold it; restoring is PATCH active true. Both are
// audited in the same transaction. The catch-all group cannot be archived.

type groupBody struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Active bool   `json:"active"`
}

func patchGroup(t *testing.T, h *harness, id uuid.UUID, body map[string]any) *http.Response {
	t.Helper()
	return h.doAsAdmin(t, http.MethodPatch, "/api/v1/admin/groups/"+id.String(), body)
}

func TestUpdateGroup_ActiveFalseArchivesAndTrueRestores(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	g, err := h.groupSvc.Create(context.Background(), "Field Ops", "")
	require.NoError(t, err)

	res := patchGroup(t, h, g.ID, map[string]any{"active": false})
	require.Equal(t, http.StatusOK, res.StatusCode)
	var got groupBody
	decode(t, res, &got)
	require.False(t, got.Active, "the response carries active")

	// Archived, the group stays in the admin list and the staff list, marked.
	list := h.doAsAdmin(t, http.MethodGet, "/api/v1/admin/groups", nil)
	require.Equal(t, http.StatusOK, list.StatusCode)
	var all []groupBody
	decode(t, list, &all)
	require.Contains(t, groupIDs(all, g.ID), true, "still listed")
	require.False(t, findGroupBody(all, g.ID).Active)

	res = patchGroup(t, h, g.ID, map[string]any{"active": true})
	require.Equal(t, http.StatusOK, res.StatusCode)
	decode(t, res, &got)
	require.True(t, got.Active)
}

func TestUpdateGroup_ArchiveIsAudited(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	g, err := h.groupSvc.Create(context.Background(), "Audited Desk", "")
	require.NoError(t, err)

	require.Equal(t, http.StatusOK, patchGroup(t, h, g.ID, map[string]any{"active": false}).StatusCode)
	require.Equal(t, http.StatusOK, patchGroup(t, h, g.ID, map[string]any{"active": true}).StatusCode)

	res := h.doAsAdmin(t, http.MethodGet, "/api/v1/admin/audit?limit=500&entity_type=group", nil)
	require.Equal(t, http.StatusOK, res.StatusCode)
	var page struct {
		Entries []audit.Entry `json:"entries"`
	}
	decode(t, res, &page)
	actions := map[string]audit.Entry{}
	for _, e := range page.Entries {
		if e.EntityID == g.ID {
			actions[e.Action] = e
		}
	}
	require.Contains(t, actions, "group_archived")
	require.Contains(t, actions, "group_restored")
	require.Equal(t, "Audited Desk", actions["group_archived"].After["group_name"])
	require.Equal(t, h.adminID, *actions["group_archived"].ActorID)
}

// An administrator's key with groups:write may archive; without the scope it
// is refused and nothing is written.
func TestUpdateGroup_ArchiveByAdminKeyWithGroupsWrite(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	g, err := h.groupSvc.Create(context.Background(), "Keyed Desk", "")
	require.NoError(t, err)

	token := adminKeyWithScopes(t, h, "groups:write")
	rr := keyedPatch(t, h, token, "/api/v1/admin/groups/"+g.ID.String(), map[string]any{"active": false})
	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())

	entries := groupAuditEntries(t, h, g.ID)
	require.Len(t, entries, 1)
	require.Equal(t, "api", entries[0].Via)
	require.Equal(t, "api_key", entries[0].CredentialKind)
	require.Equal(t, h.adminID, *entries[0].ActorID)
}

func TestUpdateGroup_ArchiveByAKeyWithoutGroupsWriteIsRefused(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	g, err := h.groupSvc.Create(context.Background(), "Refused Desk", "")
	require.NoError(t, err)

	token := adminKeyWithScopes(t, h, "categories:write")
	rr := keyedPatch(t, h, token, "/api/v1/admin/groups/"+g.ID.String(), map[string]any{"active": false})
	require.Equal(t, http.StatusForbidden, rr.Code)
	require.Empty(t, groupAuditEntries(t, h, g.ID))
}

// The catch-all group cannot be archived: 409 group_is_auto_assign, nothing changes.
func TestArchiveGroup_CatchAllAnswers409(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	g, err := h.groupSvc.Create(context.Background(), "Catch All", "")
	require.NoError(t, err)
	status, body := patchSettings(t, h, map[string]any{"auto_assign_group_id": g.ID.String()})
	require.Equal(t, http.StatusNoContent, status, body)

	res := patchGroup(t, h, g.ID, map[string]any{"active": false})
	require.Equal(t, http.StatusConflict, res.StatusCode)
	var e struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	decode(t, res, &e)
	require.Equal(t, "group_is_auto_assign", e.Error.Code)
	require.Empty(t, groupAuditEntries(t, h, g.ID))
	require.True(t, findGroupBody(listGroups(t, h), g.ID).Active, "still active")
}

func groupIDs(gs []groupBody, id uuid.UUID) []bool {
	var out []bool
	for _, g := range gs {
		out = append(out, g.ID == id.String())
	}
	return out
}

func findGroupBody(gs []groupBody, id uuid.UUID) groupBody {
	for _, g := range gs {
		if g.ID == id.String() {
			return g
		}
	}
	return groupBody{}
}

func listGroups(t *testing.T, h *harness) []groupBody {
	t.Helper()
	var all []groupBody
	decode(t, h.doAsAdmin(t, http.MethodGet, "/api/v1/admin/groups", nil), &all)
	return all
}

func groupAuditEntries(t *testing.T, h *harness, id uuid.UUID) []audit.Entry {
	t.Helper()
	res := h.doAsAdmin(t, http.MethodGet, "/api/v1/admin/audit?limit=500&entity_type=group", nil)
	var page struct {
		Entries []audit.Entry `json:"entries"`
	}
	decode(t, res, &page)
	var out []audit.Entry
	for _, e := range page.Entries {
		if e.EntityID == id {
			out = append(out, e)
		}
	}
	return out
}

func keyedPatch(t *testing.T, h *harness, token, path string, body map[string]any) *httptest.ResponseRecorder {
	t.Helper()
	raw, err := json.Marshal(body)
	require.NoError(t, err)
	req := httptest.NewRequest(http.MethodPatch, path, bytes.NewReader(raw))
	req.Header.Set("Authorization", "ApiKey "+token)
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	h.srv.ServeHTTP(rr, req)
	return rr
}

// An OAuth client acts for a service user who is never an administrator, so it
// cannot archive, even with every scope it was granted.
func TestUpdateGroup_ArchiveByAnOAuthClientIsForbidden(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	g, err := h.groupSvc.Create(context.Background(), "Client Desk", "")
	require.NoError(t, err)

	client := h.newOverScopedServiceClient(t, "assistant", allScopes()...)
	res := h.doBearer(t, client.Token, http.MethodPatch, "/api/v1/admin/groups/"+g.ID.String(), map[string]any{"active": false})
	require.Equal(t, http.StatusForbidden, res.StatusCode, readAll(t, res))
	require.Empty(t, groupAuditEntries(t, h, g.ID))
}
