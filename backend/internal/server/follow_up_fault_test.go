package server_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/categorystore"
)

// A requester's follow-up asks whether the closed ticket's classification is
// still open. When that question cannot be answered (the database is down) the
// answer is a fault, not "your request is invalid": a 500 on REST, the generic
// "failed" over MCP, and the raw text of the failure reaches neither.
func TestRequesterFollowUp_ALookupFaultIsAFaultNotARefusal(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	closed := reporterClosedTicket(t, h)
	h.srv.FailCategoryListForTest(categorystore.New(h.q))

	t.Run("REST", func(t *testing.T) {
		res := h.doAsUser(t, http.MethodPost, "/api/v1/tickets/"+closed.ID.String()+"/follow-up", nil)
		body := readBody(t, res)
		require.Equal(t, http.StatusInternalServerError, res.StatusCode, body)
		require.NotContains(t, body, "injected")
		require.NotContains(t, body, "SQLSTATE")
	})

	t.Run("MCP", func(t *testing.T) {
		c := mcpTransports[0].open(t, h, h.asRequester)
		got := mcpRefused(t, c, "create_follow_up", map[string]any{"ticket_id": closed.ID.String()})
		require.Equal(t, "create follow-up failed", got)
	})

	links, err := h.ticketSvc.ListLinks(t.Context(), closed.ID)
	require.NoError(t, err)
	require.Empty(t, links, "nothing was created")
}
