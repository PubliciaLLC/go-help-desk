package server_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/stretchr/testify/require"
)

// A failed read of the members is an error, not a shorter list (admin-4).
func TestListGroupMembers_AReadFaultIsNotAShortList(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	g, err := h.groupSvc.Create(ctx, "Desk", "")
	require.NoError(t, err)
	require.NoError(t, h.groupSvc.AddMember(ctx, g.ID, h.staffID))
	f := failStatement(h, "name: GetUsersByIDs :many")

	res := h.doAsAdmin(t, http.MethodGet, "/api/v1/admin/groups/"+g.ID.String()+"/members", nil)
	defer func() { _ = res.Body.Close() }()

	require.Equal(t, http.StatusInternalServerError, res.StatusCode)
	require.Equal(t, 1, f.hits)
}

func TestListGroupMembers_LeavesOutOnlySoftDeletedMembers(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	disabled := seedStaffMember(t, h, "disabled")
	deleted := seedStaffMember(t, h, "deleted")
	g, err := h.groupSvc.Create(ctx, "Desk", "")
	require.NoError(t, err)
	for _, u := range []user.User{disabled, deleted} {
		require.NoError(t, h.groupSvc.AddMember(ctx, g.ID, u.ID))
	}
	require.NoError(t, h.groupSvc.AddMember(ctx, g.ID, h.staffID))
	require.NoError(t, h.userSvc.Disable(ctx, disabled.ID, nil))
	require.NoError(t, h.userSvc.SoftDelete(ctx, deleted.ID, nil))

	res := h.doAsAdmin(t, http.MethodGet, "/api/v1/admin/groups/"+g.ID.String()+"/members", nil)
	defer func() { _ = res.Body.Close() }()
	require.Equal(t, http.StatusOK, res.StatusCode)
	var got []user.User
	require.NoError(t, json.NewDecoder(res.Body).Decode(&got))

	// Same order as the membership list: the user query has none of its own.
	memberIDs, err := h.groupSvc.ListMembers(ctx, g.ID)
	require.NoError(t, err)
	var want, have []string
	for _, id := range memberIDs {
		if id != deleted.ID {
			want = append(want, id.String())
		}
	}
	for _, u := range got {
		have = append(have, u.ID.String())
	}
	require.Len(t, want, 2)
	require.Equal(t, want, have)
}

func TestListGroupMembers_AnEmptyGroupIsAnEmptyArray(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	g, err := h.groupSvc.Create(context.Background(), "Desk", "")
	require.NoError(t, err)

	res := h.doAsAdmin(t, http.MethodGet, "/api/v1/admin/groups/"+g.ID.String()+"/members", nil)

	require.Equal(t, http.StatusOK, res.StatusCode)
	require.JSONEq(t, "[]", readBody(t, res))
}
