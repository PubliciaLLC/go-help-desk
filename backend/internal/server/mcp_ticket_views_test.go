package server_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// The MCP tools shape what they return with the same functions REST does (H3
// WP-B): links are staff data, replies and attachments are cut to a requester's
// keys, and a status is counted for the caller.

func TestMCP_GetTicket_RequesterHasNoLinks(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	mine := ticketFor(t, h, "Mine", h.userID)
	other := ticketFor(t, h, "Also mine", h.userID)
	staff := ticket.Actor{UserID: &h.staffID, Role: user.RoleStaff}
	require.NoError(t, addLinkAs(h.ticketSvc, ctx, mine.ID, other.ID, ticket.LinkRelatedTo, staff))
	_, err := h.ticketSvc.AddReply(ctx, ticket.ReplyInput{
		TicketID:             mine.ID,
		Body:                 "public answer",
		Format:               ticket.TextFormatPlain,
		NotifyCustomer:       true,
		Actor:                staff,
		ReopenWindowDays:     7,
		ReopenTargetStatusID: statusIDNamed(t, h, ticket.StatusNameNew),
	})
	require.NoError(t, err)
	_, err = h.ticketSvc.AddReply(ctx, ticket.ReplyInput{
		TicketID:             mine.ID,
		Body:                 "staff only note",
		Format:               ticket.TextFormatPlain,
		Internal:             true,
		Actor:                staff,
		ReopenWindowDays:     7,
		ReopenTargetStatusID: statusIDNamed(t, h, ticket.StatusNameNew),
	})
	require.NoError(t, err)

	get := func(t *testing.T, tr struct {
		name string
		open func(t *testing.T, h *harness, token string) mcpCaller
	}, token string) map[string]any {
		c := tr.open(t, h, token)
		text, isErr := mcpToolText(t, c.call(t, "get_ticket", map[string]any{"id": mine.ID.String()}))
		require.False(t, isErr, text)
		var out map[string]any
		require.NoError(t, json.Unmarshal([]byte(text), &out), text)
		return out
	}
	for _, tr := range mcpTransports {
		t.Run(tr.name, func(t *testing.T) {
			asReq := get(t, tr, h.asRequester)
			require.NotContains(t, asReq, "links", "links are staff data on every surface")
			replies, ok := asReq["replies"].([]any)
			require.True(t, ok, "a requester is sent the conversation")
			require.Len(t, replies, 1, "the public answer, never the note")
			keys := []string{}
			for k := range replies[0].(map[string]any) {
				keys = append(keys, k)
			}
			require.ElementsMatch(t, ticket.RequesterReplyKeys(), keys)

			asStaff := get(t, tr, h.apiKey)
			require.Contains(t, asStaff, "links", "staff are sent them")
			require.Len(t, asStaff["replies"], 2, "and the note")

			// include_replies:false is the thread and the links both, as its
			// description says; the ticket's own keys stay.
			c := tr.open(t, h, h.apiKey)
			bare := mcpJSON(t, c, "get_ticket", map[string]any{"id": mine.ID.String(), "include_replies": false})
			require.NotContains(t, bare, "replies")
			require.NotContains(t, bare, "links")
			require.Equal(t, "Mine", bare["subject"])
			full := mcpJSON(t, c, "get_ticket", map[string]any{"id": mine.ID.String(), "include_replies": true})
			require.Contains(t, full, "links")
			require.Contains(t, full, "replies")
		})
	}
}

func TestMCP_ListAttachments_RequesterKeysAndListStatusesCounts(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	virus := "Eicar-Test-Signature"
	tk := ticketFor(t, h, "Has a held file", h.userID)
	addAttachmentRow(t, h, tk.ID, "held.zip", &virus, nil)
	newID := statusIDNamed(t, h, ticket.StatusNameNew).String()

	for _, tr := range mcpTransports {
		t.Run(tr.name, func(t *testing.T) {
			c := tr.open(t, h, h.asRequester)
			text, isErr := mcpToolText(t, c.call(t, "list_attachments", map[string]any{"ticket_id": tk.ID.String()}))
			require.False(t, isErr, text)
			var rows []map[string]any
			require.NoError(t, json.Unmarshal([]byte(text), &rows), text)
			require.Len(t, rows, 1)
			keys := []string{}
			for k := range rows[0] {
				keys = append(keys, k)
			}
			require.ElementsMatch(t, ticket.RequesterAttachmentKeys(), keys)
			require.Equal(t, true, rows[0]["quarantined"])

			text, isErr = mcpToolText(t, c.call(t, "list_statuses", map[string]any{}))
			require.False(t, isErr, text)
			var statuses []struct {
				ID    string `json:"id"`
				Count int64  `json:"ticket_count"`
			}
			require.NoError(t, json.Unmarshal([]byte(text), &statuses), text)
			found := false
			for _, st := range statuses {
				if st.ID == newID {
					found = true
					require.Equal(t, int64(1), st.Count, "counted for the caller, not always 0")
				}
			}
			require.True(t, found)
		})
	}
}
