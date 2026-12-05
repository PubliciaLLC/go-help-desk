package server_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
)

// A requester's reply on a Resolved ticket reopens it only inside the reopen
// window, and the window is the setting, read by the reply door as REST's reply
// handler reads it. MCP passed a constant 7 and then asked a function of its own;
// it asks nothing now (F1).
func TestMCP_AddReplyReadsTheReopenWindowSetting(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	c := mcpTransports[0].open(t, h, h.asRequester)
	ctx := context.Background()

	inside := reporterOpenTicket(t, h)
	resolveAsAdmin(t, h, inside.ID.String())
	require.NoError(t, h.adminSvc.SetInt(ctx, admin.KeyReopenWindowDays, 7))
	mcpJSON(t, c, "add_reply", map[string]any{"ticket_id": inside.ID.String(), "body": "inside the window"})
	require.NotEqual(t, ticket.StatusNameResolved, statusOf(t, h, inside.ID), "reopened")

	outside := reporterOpenTicket(t, h)
	resolveAsAdmin(t, h, outside.ID.String())
	require.NoError(t, h.adminSvc.SetInt(ctx, admin.KeyReopenWindowDays, 0))
	got := mcpRefused(t, c, "add_reply", map[string]any{"ticket_id": outside.ID.String(), "body": "too late"})
	require.Equal(t, ticket.ErrReopenWindowClosed.Error(), got)
	require.Equal(t, ticket.StatusNameResolved, statusOf(t, h, outside.ID))
}
