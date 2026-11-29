package server_test

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// An MCP call builds the viewer once, in ProtectMCP, and the tools' own
// visibility checks (the Authorizer this Server implements) read that one rather
// than building another per ticket.
func TestMCP_ViewerIsBuiltOncePerCall(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	tk := ticketFor(t, h, "Has one", h.userID)
	rec := useRecordingSettings(h)

	for _, tr := range mcpTransports {
		t.Run(tr.name, func(t *testing.T) {
			c := tr.open(t, h, h.apiKey)

			rec.reset()
			text, isErr := mcpToolText(t, c.call(t, "get_ticket", map[string]any{"id": tk.ID.String()}))
			require.False(t, isErr, text)
			require.Equal(t, 1, rec.snapshots(), "one viewer for the call, however many checks it makes")

			rec.reset()
			text, isErr = mcpToolText(t, c.call(t, "list_tickets", map[string]any{}))
			require.False(t, isErr, text)
			require.Equal(t, 1, rec.snapshots(), "a listing is one viewer, not one per ticket")
		})
	}
}
