package server_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
)

// An account with no list turn free is told so: 503 list_timeout from REST, and
// the same words from MCP.
func TestTicketList_NoTurnFree(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	h.srv.HoldListTurns(h.staffID)

	resp := h.do(t, http.MethodGet, "/api/v1/tickets", nil)
	defer resp.Body.Close()
	require.Equal(t, http.StatusServiceUnavailable, resp.StatusCode)
	var body struct {
		Error struct{ Code, Message string }
	}
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&body))
	require.Equal(t, "list_timeout", body.Error.Code)
	require.Equal(t, ticket.ErrListTimeout.Error(), body.Error.Message)

	c := openMCP(t, h, h.apiKey)
	defer c.closeBody() // the server's Close waits for the open stream
	out := c.call(t, "list_tickets", map[string]any{})
	require.Contains(t, out, ticket.ErrListTimeout.Error())
}
