package server_test

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// The line scoped writes for each tool call, seen end to end: the viewer
// ProtectMCP built is what names the credential, over either transport.
func TestMCPToolCalls_AreLoggedWithTheCredentialTheyCameIn(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	keyID := h.keyRowID(t, h.staffID)

	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })

	c := openStream(t, h, h.apiKey)
	c.call(t, "list_statuses", map[string]any{})
	c.call(t, "get_ticket", map[string]any{"id": "NOPE-2026-000001"})
	c.call(t, "get_ticket", map[string]any{"id": "NOPE-2026-000002", "subject": "SECRET-SUBJECT"})

	type line struct {
		Msg, Tool, Kind, Credential, Ticket, Outcome string
		ActorID                                      string `json:"actor_id"`
		CredentialID                                 string `json:"credential_id"`
	}
	var calls []line
	for _, raw := range strings.Split(strings.TrimSpace(buf.String()), "\n") {
		var l line
		if json.Unmarshal([]byte(raw), &l) == nil && l.Msg == "mcp tool" {
			calls = append(calls, l)
		}
	}
	require.Len(t, calls, 3, buf.String())
	for _, l := range calls {
		require.Equal(t, "staff", l.Kind)
		require.Equal(t, "api_key", l.Credential)
		require.Equal(t, keyID.String(), l.CredentialID)
		require.Equal(t, h.staffID.String(), l.ActorID)
	}
	require.Equal(t, line{Msg: "mcp tool", Tool: "list_statuses", Kind: "staff", Credential: "api_key", Outcome: "ok",
		ActorID: h.staffID.String(), CredentialID: keyID.String()}, calls[0])
	require.Equal(t, "get_ticket", calls[1].Tool)
	require.Equal(t, "NOPE-2026-000001", calls[1].Ticket)
	require.Equal(t, "refused", calls[1].Outcome, "a ticket that is not there is a refusal")
	require.Equal(t, "refused", calls[2].Outcome, "an argument the tool does not declare")
	require.NotContains(t, buf.String(), "SECRET-SUBJECT")
}
