package server_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/notification"
	"github.com/publiciallc/go-help-desk/backend/internal/server/notify"
)

// The copy budgets (S1, R1): each is keyed by one copy row, and each has its own
// one-hour window. A test that uses one copy and one other copy, and never moves
// the clock, cannot tell a key on the row from a key on the ticket, or an hour
// from a minute; these do.

// ccWindow is how long the stored window of one exact rate key lasts.
func ccWindow(t *testing.T, h *harness, key string) time.Duration {
	t.Helper()
	var secs float64
	require.NoError(t, h.tx.QueryRow(
		`SELECT EXTRACT(EPOCH FROM window_end - window_start) FROM rate_limit_counters WHERE key = $1`, key).Scan(&secs))
	return time.Duration(secs * float64(time.Second))
}

// sendCopyMail runs the send-time step for one outbox row of a copy's mail, as
// the worker does on its first attempt, and reports whether the mail is sent.
func sendCopyMail(t *testing.T, h *harness, ev notification.Event) bool {
	t.Helper()
	_, ok, err := h.srv.PrepareCCMail(notify.WithDeliveryForTest(context.Background(), uuid.New(), 1), ev)
	if errors.Is(err, notify.ErrCCBudgetSpent) {
		return false
	}
	require.NoError(t, err)
	return ok
}

func TestCopyBudget_EachReplyingCopyHasItsOwnReplyBudget(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	setGuestPosition(t, h, posCopyOnly)
	setTicketCC(t, h, true)
	tk := ticketFor(t, h, "Account ticket", h.userID)
	_, copyA := ccLinkOn(t, h, tk.ID, "a@test.local")
	_, copyB := ccLinkOn(t, h, tk.ID, "b@test.local")

	for i := range 20 {
		r := ccRead(t, h.doGuest(t, http.MethodPost, "/api/v1/guest/replies", copyA, guestReplyBody(fmt.Sprintf("a %d", i))))
		require.Equal(t, http.StatusCreated, r.status, "copy A reply %d: %s", i, string(r.raw))
	}
	r := ccRead(t, h.doGuest(t, http.MethodPost, "/api/v1/guest/replies", copyA, guestReplyBody("a 20")))
	require.Equal(t, http.StatusTooManyRequests, r.status, "copy A is over its own 20 an hour")

	for i := range 20 {
		r := ccRead(t, h.doGuest(t, http.MethodPost, "/api/v1/guest/replies", copyB, guestReplyBody(fmt.Sprintf("b %d", i))))
		require.Equal(t, http.StatusCreated, r.status, "copy B reply %d after A spent its 20: %s", i, string(r.raw))
	}
}

func TestCopyBudget_EachReceivingCopyIsMailedTenTimes(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	setGuestPosition(t, h, posCopyOnly)
	setTicketCC(t, h, true)
	tk := ticketFor(t, h, "Account ticket", h.userID)
	b, _ := ccLinkOn(t, h, tk.ID, "b@test.local")
	c, _ := ccLinkOn(t, h, tk.ID, "c@test.local")

	mailed := map[uuid.UUID]int{}
	for range 15 {
		for _, id := range []uuid.UUID{b, c} {
			if sendCopyMail(t, h, notification.Event{Type: notification.EventTicketReplied, TicketID: tk.ID,
				CCMail: []uuid.UUID{id}, CCFromCopy: true, TrackingNumber: string(tk.TrackingNumber)}) {
				mailed[id]++
			}
		}
	}
	require.Equal(t, 10, mailed[b], "copy B is mailed 10 times an hour")
	require.Equal(t, 10, mailed[c], "copy C is mailed 10 times an hour, not 10 between them")
}

func TestCopyBudget_TheStoredWindowsAreAnHour(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	setGuestPosition(t, h, posCopyOnly)
	setTicketCC(t, h, true)
	tk := ticketFor(t, h, "Account ticket", h.userID)
	b, _ := ccLinkOn(t, h, tk.ID, "b@test.local")
	copyA, cc := ccLinkOn(t, h, tk.ID, "a@test.local")

	res := ccRead(t, h.doGuest(t, http.MethodPost, "/api/v1/guest/replies", cc, guestReplyBody("hello")))
	require.Equal(t, http.StatusCreated, res.status, string(res.raw))
	require.True(t, sendCopyMail(t, h, notification.Event{Type: notification.EventTicketReplied, TicketID: tk.ID,
		CCMail: []uuid.UUID{b}, CCFromCopy: true, TrackingNumber: string(tk.TrackingNumber)}))

	require.Equal(t, time.Hour, ccWindow(t, h, "cc-reply:"+copyA.String()), "the reply budget's window")
	require.Equal(t, time.Hour, ccWindow(t, h, "cc-mail:"+b.String()), "the mail budget's window")
}

func TestCopyBudget_ARetryOfACharged_RowIsNotChargedAgain(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	setGuestPosition(t, h, posCopyOnly)
	setTicketCC(t, h, true)
	tk := ticketFor(t, h, "Account ticket", h.userID)
	b, _ := ccLinkOn(t, h, tk.ID, "b@test.local")

	row := uuid.New()
	ev := notification.Event{Type: notification.EventTicketReplied, TicketID: tk.ID,
		CCMail: []uuid.UUID{b}, CCFromCopy: true, TrackingNumber: string(tk.TrackingNumber)}
	for attempt := 1; attempt <= 3; attempt++ {
		_, ok, err := h.srv.PrepareCCMail(notify.WithDeliveryForTest(context.Background(), row, attempt), ev)
		require.NoError(t, err)
		require.True(t, ok, "attempt %d of the same row is still mailed", attempt)
	}
	requireOneRow(t, h, "cc-mail:"+b.String(), 1)
}

// A copy's replies spend the copy-caused mail budget only (R2, probe P1): after
// the copy's 10 replies have used its hour, a staff reply is still mailed to the
// other copy, on the staff budget.
func TestCopyBudget_ACopysRepliesDoNotSpendTheStaffMailBudget(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	setGuestPosition(t, h, posCopyOnly)
	setTicketCC(t, h, true)
	tk := ticketFor(t, h, "Account ticket", h.userID)
	_, copyA := ccLinkOn(t, h, tk.ID, "a@test.local")
	b, _ := ccLinkOn(t, h, tk.ID, "b@test.local")
	mailFor := func(byCopy bool) notification.Event {
		return notification.Event{Type: notification.EventTicketReplied, TicketID: tk.ID,
			CCMail: []uuid.UUID{b}, CCFromCopy: byCopy, TrackingNumber: string(tk.TrackingNumber)}
	}

	for i := range 10 {
		r := ccRead(t, h.doGuest(t, http.MethodPost, "/api/v1/guest/replies", copyA, guestReplyBody(fmt.Sprintf("a %d", i))))
		require.Equal(t, http.StatusCreated, r.status, "copy A reply %d: %s", i, string(r.raw))
		require.True(t, sendCopyMail(t, h, mailFor(true)), "copy A's reply %d is mailed to B", i)
	}
	require.False(t, sendCopyMail(t, h, mailFor(true)), "copy A's 11th mail to B is over the copy budget")

	// The staff budget is 10 an hour per copy row (R10): ten staff replies are
	// mailed to copy B, and the eleventh is not. The counter counts every attempt,
	// the refused eleventh included, so it reads 11.
	for i := range 10 {
		require.True(t, sendCopyMail(t, h, mailFor(false)), "staff reply %d is still mailed to copy B", i)
	}
	require.False(t, sendCopyMail(t, h, mailFor(false)), "the 11th staff reply to copy B is over the staff budget")
	requireOneRow(t, h, "cc-mail-staff:"+b.String(), 11)
	require.Equal(t, time.Hour, ccWindow(t, h, "cc-mail-staff:"+b.String()), "the staff budget's window")
}

// A copy's reply that is refused before anything is written does not spend the
// copy's reply hour (nit 2, probe P4): an empty body is 400 and a read-only
// copy's link is the generic 404. Only the link's own holder is affected, but a
// refused attempt is not a reply, so it is not counted.
func TestCopyBudget_ARefusedReplyDoesNotSpendTheHour(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	setGuestPosition(t, h, posCopyOnly)
	setTicketCC(t, h, true)
	tk := ticketFor(t, h, "Account ticket", h.userID)
	_, copyA := ccLinkOn(t, h, tk.ID, "a@test.local")
	_, readerLink := ccReadOnlyLinkOn(t, h, tk.ID, "r@test.local")

	for i := range 25 {
		r := ccRead(t, h.doGuest(t, http.MethodPost, "/api/v1/guest/replies", copyA, guestReplyBody("")))
		require.Equal(t, http.StatusBadRequest, r.status, "empty reply %d: %s", i, string(r.raw))
	}
	for i := range 25 {
		r := ccRead(t, h.doGuest(t, http.MethodPost, "/api/v1/guest/replies", readerLink, guestReplyBody("read only")))
		require.Equal(t, http.StatusNotFound, r.status, "read-only reply %d: %s", i, string(r.raw))
	}
	require.Empty(t, rateRows(t, h, "cc-reply:"), "no refused reply is counted")

	r := ccRead(t, h.doGuest(t, http.MethodPost, "/api/v1/guest/replies", copyA, guestReplyBody("a real reply")))
	require.Equal(t, http.StatusCreated, r.status, "the first real reply is still allowed: %s", string(r.raw))
}

// copyMailRows returns, for each queued change that mails copy cc, the row the
// worker would send it as, with the copy-caused flag the change carries.
func copyMailRows(evs []notification.Event, tk uuid.UUID, tn string, cc uuid.UUID) []notification.Event {
	var rows []notification.Event
	for _, ev := range evs {
		if !slices.Contains(ev.CCMail, cc) || ev.CCWriter == cc {
			continue
		}
		if ev.Recipient == "" && !ev.GuestLink {
			continue // the requester is not mailed, so no copy is
		}
		rows = append(rows, notification.Event{Type: notification.EventTicketReplied, TicketID: tk,
			CCMail: []uuid.UUID{cc}, CCFromCopy: ev.CCFromCopy, TrackingNumber: tn})
	}
	return rows
}

// R7, mutant W9: a copy's link has no account, so only the copy row marks its
// reply as copy-caused. Every reply by copy A that names copy B must carry the
// mark and spend B's copy budget (10 an hour), while a staff reply after them
// is still mailed to B on the staff budget.
func TestCopyBudget_ALinkReplyIsChargedToTheCopyBudget(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	setGuestPosition(t, h, posCopyOnly)
	setTicketCC(t, h, true)
	tk := ticketFor(t, h, "Account ticket", h.userID)
	_, copyA := ccLinkOn(t, h, tk.ID, "a@test.local")
	b, _ := ccLinkOn(t, h, tk.ID, "b@test.local")
	tn := string(tk.TrackingNumber)
	h.dispatcher.record = true

	for i := range 11 {
		mark := len(h.dispatcher.queued)
		r := ccRead(t, h.doGuest(t, http.MethodPost, "/api/v1/guest/replies", copyA, guestReplyBody(fmt.Sprintf("a %d", i))))
		require.Equal(t, http.StatusCreated, r.status, "copy A reply %d: %s", i, string(r.raw))
		rows := copyMailRows(h.dispatcher.queued[mark:], tk.ID, tn, b)
		require.Len(t, rows, 1, "copy A's reply %d queues one mail to copy B", i)
		require.True(t, rows[0].CCFromCopy, "copy A's link reply %d is copy-caused", i)
		require.Equal(t, i < 10, sendCopyMail(t, h, rows[0]), "copy A's reply %d to B is mailed only within B's copy budget", i)
	}

	mark := len(h.dispatcher.queued)
	res := h.doAsAdmin(t, http.MethodPost, "/api/v1/tickets/"+tk.ID.String()+"/replies", map[string]any{"body": "staff", "notify_customer": true})
	res.Body.Close()
	require.Equal(t, http.StatusCreated, res.StatusCode)
	rows := copyMailRows(h.dispatcher.queued[mark:], tk.ID, tn, b)
	require.Len(t, rows, 1, "the staff reply queues one mail to copy B")
	require.False(t, rows[0].CCFromCopy, "a staff reply is not copy-caused")
	require.True(t, sendCopyMail(t, h, rows[0]), "the staff reply is mailed to B on the staff budget")
	requireOneRow(t, h, "cc-mail-staff:"+b.String(), 1)
}
