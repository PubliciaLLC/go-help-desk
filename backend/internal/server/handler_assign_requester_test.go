package server_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
)

// A requester may not assign a ticket, open or closed. The ticket.assign cell of
// the capability table refuses the User persona at the route, before anything
// is written, so the ticket keeps no assignee.
func TestAssign_ARequesterIsRefused(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	tk := ticketFor(t, h, "Own open ticket", h.userID)

	res := h.doAsUser(t, http.MethodPatch, "/api/v1/tickets/"+tk.ID.String(),
		map[string]any{"assignee_user_id": h.staffID.String()})
	require.Equal(t, http.StatusForbidden, res.StatusCode)

	got, err := h.ticketStore.GetByID(context.Background(), tk.ID)
	require.NoError(t, err)
	require.Nil(t, got.AssigneeUserID, "a refused assignment must not reach the row")
}
