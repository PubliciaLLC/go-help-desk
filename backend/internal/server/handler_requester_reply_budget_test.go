package server_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// The ticket's signed-in requester has an hourly reply budget of its own,
// requester-reply:<ticket id> (#558), as the guest link (guest-reply) and a copy
// (cc-reply) already have. It is charged in the reply door, so REST and MCP share
// it, whichever credential signed the requester in.

func repliesPath(id fmt.Stringer) string { return "/api/v1/tickets/" + id.String() + "/replies" }

// The requester's twenty-first reply in an hour on one ticket is 429
// rate_limited with Retry-After and stores nothing; another ticket has its own
// budget.
func TestRequesterReply_IsBudgetedPerTicket(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	tk := ticketFor(t, h, "A", h.userID)
	s := verifiedSession(t, h, h.userID, user.RoleUser)

	for i := range 20 {
		res, b := s.send(t, http.MethodPost, repliesPath(tk.ID), map[string]any{"body": fmt.Sprintf("reply %d", i)})
		require.Equal(t, http.StatusCreated, res.StatusCode, "reply %d: %s", i+1, b)
	}
	res, b := s.send(t, http.MethodPost, repliesPath(tk.ID), map[string]any{"body": "one more"})
	require.Equal(t, http.StatusTooManyRequests, res.StatusCode, "the 21st reply: %s", b)
	var v map[string]any
	require.NoError(t, json.Unmarshal(b, &v))
	require.Equal(t, "rate_limited", ccErrCode(v))
	require.NotEmpty(t, res.Header.Get("Retry-After"))

	require.Equal(t, 20, replyCount(t, h, tk.ID), "the refused reply is not stored")
	// The refused attempt is counted too, as its siblings' are.
	requireOneRow(t, h, "requester-reply:"+tk.ID.String(), 21)

	other := ticketFor(t, h, "B", h.userID)
	res, b = s.send(t, http.MethodPost, repliesPath(other.ID), map[string]any{"body": "hello"})
	require.Equal(t, http.StatusCreated, res.StatusCode, "another ticket has its own budget: %s", b)
}

// A reply refused for its shape or body is not counted: the charge comes after
// the checks that cannot be put right by waiting.
func TestRequesterReply_RefusedIsNotCharged(t *testing.T) {
	cases := []struct {
		name string
		body map[string]any
		want int
	}{
		{"blank", map[string]any{"body": ""}, http.StatusBadRequest},
		{"over the byte limit", map[string]any{"body": strings.Repeat("x", ticket.MaxReplyLength+1)}, http.StatusBadRequest},
		{"a NUL byte", map[string]any{"body": "a\x00b"}, http.StatusBadRequest},
		{"an internal note", map[string]any{"body": "note", "internal": true}, http.StatusForbidden},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h, cleanup := newHarness(t)
			defer cleanup()
			tk := ticketFor(t, h, "A", h.userID)
			s := verifiedSession(t, h, h.userID, user.RoleUser)
			res, b := s.send(t, http.MethodPost, repliesPath(tk.ID), tc.body)
			require.Equal(t, tc.want, res.StatusCode, string(b))
			require.Empty(t, rateRows(t, h, "requester-reply:"))
			require.Equal(t, 0, replyCount(t, h, tk.ID))
		})
	}
}

// Staff are not charged the requester's budget, on a requester's ticket or on
// one they filed themselves.
func TestRequesterReply_StaffAreNotCharged(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	theirs := ticketFor(t, h, "Theirs", h.userID)
	mine := ticketFor(t, h, "Mine", h.adminID)
	staff := verifiedSession(t, h, h.staffID, user.RoleStaff)

	for i := range 21 {
		res := h.doAsAdmin(t, http.MethodPost, repliesPath(theirs.ID), map[string]any{"body": fmt.Sprintf("admin %d", i)})
		res.Body.Close()
		require.Equal(t, http.StatusCreated, res.StatusCode, "admin reply %d", i)
		res, b := staff.send(t, http.MethodPost, repliesPath(theirs.ID), map[string]any{"body": fmt.Sprintf("staff %d", i)})
		require.Equal(t, http.StatusCreated, res.StatusCode, "staff reply %d: %s", i, b)
		res = h.doAsAdmin(t, http.MethodPost, repliesPath(mine.ID), map[string]any{"body": fmt.Sprintf("own %d", i)})
		res.Body.Close()
		require.Equal(t, http.StatusCreated, res.StatusCode, "admin reply on its own ticket %d", i)
	}
	require.Empty(t, rateRows(t, h, "requester-reply:"))
}

// A signed-in copy is charged its copy row's budget and not the requester's.
func TestRequesterReply_ACopyIsChargedItsRowOnly(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	setGuestPosition(t, h, posCopyOnly)
	setTicketCC(t, h, true)
	tk := ticketFor(t, h, "Account ticket", h.userID)
	cc, _, s := signedInCopyOn(t, h, tk, "signed@test.local")

	res, b := s.send(t, http.MethodPost, repliesPath(tk.ID), map[string]any{"body": "from a copy"})
	require.Equal(t, http.StatusCreated, res.StatusCode, string(b))
	requireOneRow(t, h, "cc-reply:"+cc.String(), 1)
	require.Empty(t, rateRows(t, h, "requester-reply:"))
}

// The guest's own link keeps its guest-reply budget and writes no requester row.
func TestRequesterReply_GuestLinkIsUnaffected(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	enableGuests(t, h)
	tk, token := seedGuestTicketFor(t, h, "jim@example.test")

	res := h.doGuest(t, http.MethodPost, "/api/v1/guest/replies", token, map[string]any{"body": "from the link"})
	res.Body.Close()
	require.Equal(t, http.StatusCreated, res.StatusCode)
	requireOneRow(t, h, "guest-reply:"+tk.ID.String(), 1)
	require.Empty(t, rateRows(t, h, "requester-reply:"))
}

// MCP add_reply reaches the same door, so the requester's budget is one budget
// across REST and MCP.
func TestMCPAddReply_RequesterSharesTheRESTBudget(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	tk := reporterOpenTicket(t, h)
	c := mcpTransports[0].open(t, h, h.asRequester)

	for i := range 10 {
		res := h.doAsUser(t, http.MethodPost, repliesPath(tk.ID), map[string]any{"body": fmt.Sprintf("rest %d", i)})
		res.Body.Close()
		require.Equal(t, http.StatusCreated, res.StatusCode, "REST reply %d", i)
		mcpJSON(t, c, "add_reply", map[string]any{"ticket_id": tk.ID.String(), "body": fmt.Sprintf("mcp %d", i)})
	}
	got := mcpRefused(t, c, "add_reply", map[string]any{"ticket_id": tk.ID.String(), "body": "the 21st"})
	require.Equal(t, "too many attempts; please wait and try again", got)
	require.Equal(t, 20, replyCount(t, h, tk.ID))

	res := h.doAsUser(t, http.MethodPost, repliesPath(tk.ID), map[string]any{"body": "and by REST"})
	res.Body.Close()
	require.Equal(t, http.StatusTooManyRequests, res.StatusCode)
}
