package server_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
)

// guestAddressCount is how many tickets name the address in the harness
// transaction.
func guestAddressCount(t *testing.T, h *harness, address string) int {
	t.Helper()
	var n int
	require.NoError(t, h.tx.QueryRow(`SELECT count(*) FROM tickets WHERE guest_email = $1`, address).Scan(&n))
	return n
}

// A staff follow-up of a ticket with a guest address mails that address a new
// link, so it takes a unit of the staff member's on-behalf budget (40 an hour).
// The 41st is 429 and files nothing; another staff member is not affected.
func TestFollowUp_StaffFollowUpOfAGuestTicketSpendsTheOnBehalfBudget(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	const address = "jim@example.test"
	tk, _ := seedGuestTicketFor(t, h, address)
	closeGuestTicket(t, h, tk)
	path := "/api/v1/tickets/" + tk.ID.String() + "/follow-up"

	for i := range 40 {
		res := h.doAsAdmin(t, http.MethodPost, path, nil)
		res.Body.Close()
		require.Equal(t, http.StatusCreated, res.StatusCode, "follow-up %d", i+1)
	}
	res := h.doAsAdmin(t, http.MethodPost, path, nil)
	defer res.Body.Close()
	require.Equal(t, http.StatusTooManyRequests, res.StatusCode)
	require.Equal(t, "rate_limited", rateLimitedCode(t, res))
	require.NotEmpty(t, res.Header.Get("Retry-After"))
	require.Equal(t, 41, guestAddressCount(t, h, address), "the original and the 40 follow-ups, and no 41st")

	// The refused attempt is counted, as every budget counts it.
	require.Equal(t, map[string]int{"on-behalf:" + h.adminID.String(): 41}, rateRows(t, h, "on-behalf:"))

	other := h.do(t, http.MethodPost, path, nil)
	other.Body.Close()
	require.Equal(t, http.StatusCreated, other.StatusCode, "another staff member has their own budget")
}

// A follow-up of an account requester's ticket is not charged: it mails no
// guest address.
func TestFollowUp_StaffFollowUpOfAnAccountTicketIsNotCharged(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	tk := ticketFor(t, h, "Account ticket", h.userID)
	closeGuestTicket(t, h, tk)

	res := h.doAsAdmin(t, http.MethodPost, "/api/v1/tickets/"+tk.ID.String()+"/follow-up", nil)
	res.Body.Close()
	require.Equal(t, http.StatusCreated, res.StatusCode)
	require.Empty(t, rateRows(t, h, "on-behalf:"))
}

// A follow-up the service refuses (the guest ticket is still open) is refused
// before the charge and spends nothing.
func TestFollowUp_RefusedGuestFollowUpSpendsNothing(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	tk, _ := seedGuestTicketFor(t, h, "jim@example.test")

	res := h.doAsAdmin(t, http.MethodPost, "/api/v1/tickets/"+tk.ID.String()+"/follow-up", nil)
	res.Body.Close()
	require.Equal(t, http.StatusConflict, res.StatusCode)
	require.Empty(t, rateRows(t, h, "on-behalf:"))
}

// MCP create_follow_up draws on the same budget, and is refused in its own words.
func TestMCPFollowUp_SharesTheOnBehalfBudget(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	tk, _ := seedGuestTicketFor(t, h, "jim@example.test")
	closeGuestTicket(t, h, tk)
	path := "/api/v1/tickets/" + tk.ID.String() + "/follow-up"
	for i := range 40 {
		res := h.do(t, http.MethodPost, path, nil)
		res.Body.Close()
		require.Equal(t, http.StatusCreated, res.StatusCode, "follow-up %d", i+1)
	}

	c := mcpTransports[0].open(t, h, h.apiKey)
	got := mcpRefused(t, c, "create_follow_up", map[string]any{"ticket_id": tk.ID.String()})
	require.Equal(t, "too many tickets filed for a guest address; please wait and try again", got)
}
