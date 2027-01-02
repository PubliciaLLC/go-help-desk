package server_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

// create_ticket and add_reply over the real transport, doors and database: a
// call with the same idempotency_key and the same arguments returns what the
// first one made.

func mcpWriter(t *testing.T, h *harness) *mcpSession {
	t.Helper()
	c := h.newServiceClient(t, "Idempotent writer", "tickets:read", "tickets:write")
	return newMCPSession(t, h, c.Token)
}

func replayedOf(t *testing.T, text string) (id string, replayed bool) {
	t.Helper()
	var out struct {
		ID       string `json:"id"`
		Replayed bool   `json:"replayed"`
	}
	require.NoError(t, json.Unmarshal([]byte(text), &out), text)
	return out.ID, out.Replayed
}

func TestCreateTicketTool_IdempotencyKeyReplays(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	s := mcpWriter(t, h)
	args := map[string]any{"subject": "Over MCP", "description": "x", "category_id": h.catID.String(), "idempotency_key": "mcp-1"}

	text, isErr := s.tool("create_ticket", args)
	require.False(t, isErr, text)
	first, replayed := replayedOf(t, text)
	require.NotEmpty(t, first)
	require.False(t, replayed, "the first answer is not a replay")
	require.NotContains(t, text, "replayed")

	text, isErr = s.tool("create_ticket", args)
	require.False(t, isErr, text)
	second, replayed := replayedOf(t, text)
	require.Equal(t, first, second, "the same ticket")
	require.True(t, replayed)
	require.Equal(t, 1, ticketCount(t, h))

	// Without a key a repeat files again, as it always did.
	delete(args, "idempotency_key")
	for range 2 {
		_, isErr = s.tool("create_ticket", args)
		require.False(t, isErr)
	}
	require.Equal(t, 3, ticketCount(t, h))
}

func TestAddReplyTool_IdempotencyKeyReplaysAndReusedIsRefused(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	s := mcpWriter(t, h)
	text, isErr := s.tool("create_ticket", map[string]any{"subject": "Over MCP", "description": "x", "category_id": h.catID.String()})
	require.False(t, isErr, text)
	var created struct {
		ID             string `json:"id"`
		TrackingNumber string `json:"tracking_number"`
	}
	require.NoError(t, json.Unmarshal([]byte(text), &created))

	args := map[string]any{"ticket_id": created.ID, "body": "Looking now", "idempotency_key": "reply-1"}
	text, isErr = s.tool("add_reply", args)
	require.False(t, isErr, text)
	first, replayed := replayedOf(t, text)
	require.False(t, replayed)

	// The same reply, the ticket named by its tracking number: the same request.
	args["ticket_id"] = created.TrackingNumber
	text, isErr = s.tool("add_reply", args)
	require.False(t, isErr, text)
	second, replayed := replayedOf(t, text)
	require.Equal(t, first, second)
	require.True(t, replayed)
	require.Equal(t, 1, h.replyCount(t, created.ID))

	// The same key with other words is refused, and writes nothing.
	args["body"] = "Something else"
	text, isErr = s.tool("add_reply", args)
	require.True(t, isErr)
	require.Equal(t, "this Idempotency-Key was already used for a different request", text)
	require.Equal(t, 1, h.replyCount(t, created.ID))

	// A malformed key is refused in the words REST answers with.
	args["idempotency_key"] = "two words"
	text, isErr = s.tool("add_reply", args)
	require.True(t, isErr)
	require.Equal(t, "Idempotency-Key must be 1 to 128 visible ASCII characters", text)
}

// A replayed key whose ticket the caller can no longer open is "not found", as
// REST's 404 is, not an internal error.
func TestCreateTicketTool_ReplayOfATicketOutOfSightIsNotFound(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	s := mcpWriter(t, h)
	args := map[string]any{"subject": "Over MCP", "description": "x", "category_id": h.catID.String(), "idempotency_key": "mcp-gone"}

	text, isErr := s.tool("create_ticket", args)
	require.False(t, isErr, text)
	id, _ := replayedOf(t, text)
	_, err := h.tx.ExecContext(context.Background(), `DELETE FROM tickets WHERE id = $1`, id)
	require.NoError(t, err)

	text, isErr = s.tool("create_ticket", args)
	require.True(t, isErr, text)
	require.Contains(t, text, "not found")
}
