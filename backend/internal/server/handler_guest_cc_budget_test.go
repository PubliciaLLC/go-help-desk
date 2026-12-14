package server_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/ticketstore"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/notification"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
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
	_, ok, err := h.srv.PrepareCCMail(notify.WithDeliveryForTest(context.Background(), uuid.New()), ev)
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
		_, ok, err := h.srv.PrepareCCMail(notify.WithDeliveryForTest(context.Background(), row), ev)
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

// signedInCopyOn makes an account, and copies its address on the ticket. It
// returns the copy row's id, that row's link token, and the account's session.
func signedInCopyOn(t *testing.T, h *harness, tk ticket.Ticket, email string) (uuid.UUID, string, *session) {
	t.Helper()
	ctx := context.Background()
	u, err := h.userSvc.Create(ctx, user.CreateUserInput{Email: email, DisplayName: "Signed in copy", Role: user.RoleUser})
	require.NoError(t, err)
	id := uuid.New()
	_, err = h.ticketStore.InsertCC(ctx, ticketstore.CC{ID: id, TicketID: tk.ID, Email: email,
		UserID: uuid.NullUUID{UUID: u.ID, Valid: true}, AddedBy: "requester", CanReply: true})
	require.NoError(t, err)
	raw, hashed, err := auth.GenerateToken()
	require.NoError(t, err)
	require.NoError(t, h.ticketStore.CreateCCGuestToken(ctx, uuid.New(), tk.ID, id, hashed, time.Now().Add(ticket.GuestTokenTTL)))
	return id, raw, verifiedSession(t, h, u.ID, user.RoleUser)
}

// repliesStored counts the replies on a ticket, as staff read them.
func repliesStored(t *testing.T, h *harness, tk ticket.Ticket) int {
	t.Helper()
	res := h.doAsAdmin(t, http.MethodGet, "/api/v1/tickets/"+tk.ID.String()+"/replies", nil)
	defer res.Body.Close()
	var out []map[string]any
	require.NoError(t, json.NewDecoder(res.Body).Decode(&out))
	return len(out)
}

// A signed-in copy's reply spends the copy row's hour, as its link's does: the
// twenty-first in an hour is 429 rate_limited and nothing is stored.
func TestCopyBudget_ASignedInCopysReplyIsRefusedAfterTwentyAnHour(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	setGuestPosition(t, h, posCopyOnly)
	setTicketCC(t, h, true)
	tk := ticketFor(t, h, "Account ticket", h.userID)
	cc, _, s := signedInCopyOn(t, h, tk, "signed@test.local")
	path := "/api/v1/tickets/" + tk.ID.String() + "/replies"

	for i := range 20 {
		res, b := s.send(t, http.MethodPost, path, map[string]any{"body": fmt.Sprintf("reply %d", i)})
		require.Equal(t, http.StatusCreated, res.StatusCode, "reply %d: %s", i, b)
	}
	res, b := s.send(t, http.MethodPost, path, map[string]any{"body": "one too many"})
	require.Equal(t, http.StatusTooManyRequests, res.StatusCode, "the 21st reply: %s", b)
	require.NotEmpty(t, res.Header.Get("Retry-After"))
	var v map[string]any
	require.NoError(t, json.Unmarshal(b, &v))
	require.Equal(t, "rate_limited", ccErrCode(v))
	require.Equal(t, 20, repliesStored(t, h, tk), "the refused reply is not stored")
	requireOneRow(t, h, "cc-reply:"+cc.String(), 21)
}

// The budget is per copy row and shared by that copy's link and its signed-in
// reply: ten by each door spend the twenty, and then both doors are refused.
func TestCopyBudget_TheSignedInAndLinkRepliesShareOneBudget(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	setGuestPosition(t, h, posCopyOnly)
	setTicketCC(t, h, true)
	tk := ticketFor(t, h, "Account ticket", h.userID)
	cc, copyToken, s := signedInCopyOn(t, h, tk, "shared@test.local")
	path := "/api/v1/tickets/" + tk.ID.String() + "/replies"

	for i := range 10 {
		res, b := s.send(t, http.MethodPost, path, map[string]any{"body": fmt.Sprintf("signed %d", i)})
		require.Equal(t, http.StatusCreated, res.StatusCode, "signed-in reply %d: %s", i, b)
	}
	for i := range 10 {
		r := h.doGuest(t, http.MethodPost, "/api/v1/guest/replies", copyToken, guestReplyBody(fmt.Sprintf("link %d", i)))
		require.Equal(t, http.StatusCreated, r.StatusCode, "link reply %d", i)
		r.Body.Close()
	}
	r := h.doGuest(t, http.MethodPost, "/api/v1/guest/replies", copyToken, guestReplyBody("link, the 21st"))
	require.Equal(t, http.StatusTooManyRequests, r.StatusCode, "the link's 21st reply is refused")
	r.Body.Close()
	res, _ := s.send(t, http.MethodPost, path, map[string]any{"body": "signed, the 21st"})
	require.Equal(t, http.StatusTooManyRequests, res.StatusCode, "and so is the signed-in 21st reply")
	// Both refused attempts were counted in the window, as a refused link reply is:
	// twenty stored and two refused make 22.
	requireOneRow(t, h, "cc-reply:"+cc.String(), 22)
}

// Staff and the requester are not charged the copy budget. The requester has a
// budget of its own instead, requester-reply (#558): 20 an hour on the ticket.
func TestCopyBudget_StaffAndTheRequesterAreNotCharged(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	setTicketCC(t, h, true)
	tk := ticketFor(t, h, "Account ticket", h.userID)
	requester := verifiedSession(t, h, h.userID, user.RoleUser)
	path := "/api/v1/tickets/" + tk.ID.String() + "/replies"

	for i := range 21 {
		res := h.doAsAdmin(t, http.MethodPost, path, map[string]any{"body": fmt.Sprintf("staff %d", i)})
		res.Body.Close()
		require.Equal(t, http.StatusCreated, res.StatusCode, "staff reply %d", i)
	}
	for i := range 20 {
		res, b := requester.send(t, http.MethodPost, path, map[string]any{"body": fmt.Sprintf("req %d", i)})
		require.Equal(t, http.StatusCreated, res.StatusCode, "requester reply %d: %s", i, b)
	}
	require.Empty(t, rateRows(t, h, "cc-reply:"), "no copy row is charged for the requester's or staff's replies")
	requireOneRow(t, h, "requester-reply:"+tk.ID.String(), 20)
}

// A signed-in copy's reply that the body rules refuse (too long, or a NUL byte)
// is refused before the copy's hour is spent, as a link reply's is: the refusal
// is 400 and no cc-reply row is written.
func TestCopyBudget_ASignedInReplyRefusedForItsBodyIsNotCharged(t *testing.T) {
	cases := []struct {
		name string
		body string
	}{
		{"over the byte limit", strings.Repeat("x", ticket.MaxReplyLength+1)},
		{"a NUL byte", "a\x00b"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h, cleanup := newHarness(t)
			defer cleanup()
			setGuestPosition(t, h, posCopyOnly)
			setTicketCC(t, h, true)
			tk := ticketFor(t, h, "Account ticket", h.userID)
			cc, _, s := signedInCopyOn(t, h, tk, "refused@test.local")
			path := "/api/v1/tickets/" + tk.ID.String() + "/replies"

			res, b := s.send(t, http.MethodPost, path, map[string]any{"body": tc.body})
			require.Equal(t, http.StatusBadRequest, res.StatusCode, "the refused reply: %s", b)
			require.Empty(t, rateRows(t, h, "cc-reply:"+cc.String()), "a refused body is not counted")
			require.Equal(t, 0, repliesStored(t, h, tk), "the refused reply is not stored")
		})
	}
}

// A signed-in copy's reply that the reply door refuses by its shape (a blank
// body, or a read-only copy row) spends nothing: the charge comes after
// ShapeReply, so the refusal is 400 or 403 and no cc-reply row is written.
func TestCopyBudget_ASignedInReplyRefusedByItsShapeIsNotCharged(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	setGuestPosition(t, h, posCopyOnly)
	setTicketCC(t, h, true)
	tk := ticketFor(t, h, "Account ticket", h.userID)
	path := "/api/v1/tickets/" + tk.ID.String() + "/replies"

	cc, _, s := signedInCopyOn(t, h, tk, "blank@test.local")
	res, b := s.send(t, http.MethodPost, path, map[string]any{"body": ""})
	require.Equal(t, http.StatusBadRequest, res.StatusCode, "the blank reply: %s", b)
	require.Empty(t, rateRows(t, h, "cc-reply:"+cc.String()), "a blank reply is not counted")

	ro, roSession := signedInReadOnlyCopyOn(t, h, tk, "readonly@test.local")
	res, b = roSession.send(t, http.MethodPost, path, map[string]any{"body": "read only"})
	require.Equal(t, http.StatusForbidden, res.StatusCode, "the read-only copy's reply: %s", b)
	require.Empty(t, rateRows(t, h, "cc-reply:"+ro.String()), "a read-only copy's refused reply is not counted")
	require.Equal(t, 0, repliesStored(t, h, tk), "no refused reply is stored")
}

// signedInReadOnlyCopyOn is signedInCopyOn for a copy that may not reply: its
// row is read-only, and its account's session is returned.
func signedInReadOnlyCopyOn(t *testing.T, h *harness, tk ticket.Ticket, email string) (uuid.UUID, *session) {
	t.Helper()
	ctx := context.Background()
	u, err := h.userSvc.Create(ctx, user.CreateUserInput{Email: email, DisplayName: "Read only copy", Role: user.RoleUser})
	require.NoError(t, err)
	id := uuid.New()
	_, err = h.ticketStore.InsertCC(ctx, ticketstore.CC{ID: id, TicketID: tk.ID, Email: email,
		UserID: uuid.NullUUID{UUID: u.ID, Valid: true}, AddedBy: "staff", CanReply: false, StaffGrant: true})
	require.NoError(t, err)
	return id, verifiedSession(t, h, u.ID, user.RoleUser)
}
