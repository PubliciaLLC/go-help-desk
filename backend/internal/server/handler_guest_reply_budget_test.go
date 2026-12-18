package server_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
)

// replyCount is how many replies a ticket holds in the harness transaction.
func replyCount(t *testing.T, h *harness, id uuid.UUID) int {
	t.Helper()
	var n int
	require.NoError(t, h.tx.QueryRow(`SELECT count(*) FROM ticket_replies WHERE ticket_id = $1`, id).Scan(&n))
	return n
}

// A guest's own link is budgeted per ticket, 20 an hour: the 21st reply is
// 429 rate_limited with Retry-After, and stores nothing.
func TestGuestReply_OwnLinkIsBudgetedPerTicket(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	enableGuests(t, h)
	tk, token := seedGuestTicketFor(t, h, "jim@example.test")

	for i := range 20 {
		res := h.doGuest(t, http.MethodPost, "/api/v1/guest/replies", token, map[string]any{"body": "reply " + strings.Repeat("x", i)})
		res.Body.Close()
		require.Equal(t, http.StatusCreated, res.StatusCode, "reply %d", i+1)
	}
	res := h.doGuest(t, http.MethodPost, "/api/v1/guest/replies", token, map[string]any{"body": "one more"})
	defer res.Body.Close()
	require.Equal(t, http.StatusTooManyRequests, res.StatusCode)
	require.Equal(t, "rate_limited", rateLimitedCode(t, res))
	require.NotEmpty(t, res.Header.Get("Retry-After"))

	require.Equal(t, 20, replyCount(t, h, tk.ID), "the refused reply is not stored")
	// The counter takes the refused attempt too, as the copy's row does (21).
	require.Equal(t, map[string]int{"guest-reply:" + tk.ID.String(): 21}, rateRows(t, h, "guest-reply:"))

	// Another guest ticket has its own budget.
	_, other := seedGuestTicketFor(t, h, "ada@example.test")
	res2 := h.doGuest(t, http.MethodPost, "/api/v1/guest/replies", other, map[string]any{"body": "hello"})
	res2.Body.Close()
	require.Equal(t, http.StatusCreated, res2.StatusCode)
}

// A reply refused for its body is answered 400 and is not counted.
func TestGuestReply_OwnLinkRefusedBodyIsNotCharged(t *testing.T) {
	cases := []struct {
		name string
		body string
	}{
		{"blank", ""},
		{"over the byte limit", strings.Repeat("x", ticket.MaxReplyLength+1)},
		{"a NUL byte", "a\x00b"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h, cleanup := newHarness(t)
			defer cleanup()
			enableGuests(t, h)
			tk, token := seedGuestTicketFor(t, h, "jim@example.test")
			res := h.doGuest(t, http.MethodPost, "/api/v1/guest/replies", token, map[string]any{"body": tc.body})
			res.Body.Close()
			require.Equal(t, http.StatusBadRequest, res.StatusCode)
			require.Empty(t, rateRows(t, h, "guest-reply:"))
			require.Equal(t, 0, replyCount(t, h, tk.ID))
		})
	}
}

// A copy's link is budgeted on its own row and does not touch the guest's
// own-link counter.
func TestGuestReply_CopyLinkWritesNoOwnLinkRow(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	setGuestPosition(t, h, posCopyOnly)
	setTicketCC(t, h, true)
	tk := ticketFor(t, h, "Account ticket", h.userID)
	_, copyA := ccLinkOn(t, h, tk.ID, "a@test.local")

	res := h.doGuest(t, http.MethodPost, "/api/v1/guest/replies", copyA, map[string]any{"body": "from a copy"})
	res.Body.Close()
	require.Equal(t, http.StatusCreated, res.StatusCode)
	require.Empty(t, rateRows(t, h, "guest-reply:"))
}
