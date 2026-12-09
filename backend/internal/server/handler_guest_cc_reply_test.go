package server_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/notification"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/server/notify"
)

// A copy's reply by its own link (WP-11b 2). A copy with "Can reply" answers 201
// and its reply is the copy's; a read-only copy, a Closed ticket, and a copy link
// with copy recipients off or on a position that does not admit it are the guest's
// generic 404.

// ccReadOnlyLinkOn is ccLinkOn for a copy the staff added without "Can reply": a
// read-only row (tier 3) with its own link.
func ccReadOnlyLinkOn(t *testing.T, h *harness, ticketID uuid.UUID, email string) (uuid.UUID, string) {
	t.Helper()
	ctx := context.Background()
	id := uuid.New()
	_, err := h.ticketStore.InsertCC(ctx, ticket.CCRecord{ID: id, TicketID: ticketID, Email: email,
		AddedBy: "staff", CanReply: false, StaffGrant: true})
	require.NoError(t, err)
	raw, hashed, err := auth.GenerateToken()
	require.NoError(t, err)
	require.NoError(t, h.ticketStore.CreateCCGuestToken(ctx, uuid.New(), ticketID, id, hashed, time.Now().Add(ticket.GuestTokenTTL)))
	return id, raw
}

func guestReplyBody(body string) map[string]any { return map[string]any{"body": body} }

func TestGuestReplyByCCLink_CanReplyIsAccepted(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	setTicketCC(t, h, true)
	setGuestPosition(t, h, posCopyOnly)
	tk := ticketFor(t, h, "Account ticket", h.userID)
	row, cc := ccLinkOn(t, h, tk.ID, "copied@test.local")

	res := h.doGuest(t, http.MethodPost, "/api/v1/guest/replies", cc, guestReplyBody("from the copy"))
	res.Body.Close()
	require.Equal(t, http.StatusCreated, res.StatusCode)

	replies, err := h.ticketStore.ListReplies(context.Background(), tk.ID)
	require.NoError(t, err)
	require.Len(t, replies, 1)
	require.NotNil(t, replies[0].CCID)
	require.Equal(t, row, *replies[0].CCID, "the reply is the copy's, by its row")
	require.True(t, replies[0].ByCC)
}

func TestGuestReplyByCCLink_ReadOnlyIs404(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	setTicketCC(t, h, true)
	setGuestPosition(t, h, posSubmission)
	tk := ticketFor(t, h, "Account ticket", h.userID)
	_, cc := ccReadOnlyLinkOn(t, h, tk.ID, "read-only@test.local")

	res := h.doGuest(t, http.MethodPost, "/api/v1/guest/replies", cc, guestReplyBody("let me in"))
	res.Body.Close()
	require.Equal(t, http.StatusNotFound, res.StatusCode, "a read-only copy is refused the reply as a guest is refused what is not theirs")

	replies, err := h.ticketStore.ListReplies(context.Background(), tk.ID)
	require.NoError(t, err)
	require.Empty(t, replies)
}

func TestGuestReplyByCCLink_ClosedIs404(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	setTicketCC(t, h, true)
	setGuestPosition(t, h, posCopyOnly)
	tk := ticketFor(t, h, "Account ticket", h.userID)
	_, cc := ccLinkOn(t, h, tk.ID, "copied@test.local")
	closeGuestTicket(t, h, tk)

	res := h.doGuest(t, http.MethodPost, "/api/v1/guest/replies", cc, guestReplyBody("too late"))
	res.Body.Close()
	require.Equal(t, http.StatusNotFound, res.StatusCode)
}

func TestGuestReplyByCCLink_IsRefusedWhereTheLinkDoesNotReach(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	setTicketCC(t, h, true)
	setGuestPosition(t, h, posCopyOnly)

	t.Run("copy recipients off", func(t *testing.T) {
		tk := ticketFor(t, h, "Account ticket", h.userID)
		_, cc := ccLinkOn(t, h, tk.ID, "copied@test.local")
		setTicketCC(t, h, false)
		defer setTicketCC(t, h, true)
		res := h.doGuest(t, http.MethodPost, "/api/v1/guest/replies", cc, guestReplyBody("x"))
		res.Body.Close()
		require.Equal(t, http.StatusNotFound, res.StatusCode)
	})

	t.Run("a copy's link on a guest's ticket needs guest submission", func(t *testing.T) {
		tk, _ := guestOwnedTicket(t, h)
		_, cc := ccLinkOn(t, h, tk.ID, "copied@test.local")
		res := h.doGuest(t, http.MethodPost, "/api/v1/guest/replies", cc, guestReplyBody("x"))
		res.Body.Close()
		require.Equal(t, http.StatusNotFound, res.StatusCode, "copy recipients only: the copy's link does not reach a guest's ticket")

		setGuestPosition(t, h, posSubmission)
		res = h.doGuest(t, http.MethodPost, "/api/v1/guest/replies", cc, guestReplyBody("x"))
		res.Body.Close()
		require.Equal(t, http.StatusCreated, res.StatusCode, "guest submission: it does")
	})
}

// TestCopyMail_ACopysRepliesCannotFloodTheOtherCopies pins S1. One copy's link
// may reply as often as it likes within its reply budget (20 an hour per copy
// row, charged at the door), and each reply mails another copy only inside that
// copy row's mail budget (10 an hour per row, charged at send in PrepareCCMail).
// A reply the mail budget skips is still stored; a reply over the reply budget
// is refused with the usual rate-limit answer.
func TestCopyMail_ACopysRepliesCannotFloodTheOtherCopies(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	setGuestPosition(t, h, posCopyOnly)
	setTicketCC(t, h, true)
	tk := ticketFor(t, h, "Account ticket", h.userID)
	_, copyA := ccLinkOn(t, h, tk.ID, "a@test.local")
	otherB, _ := ccLinkOn(t, h, tk.ID, "b@test.local")
	ctx := context.Background()

	stored, mailed := 0, 0
	for i := range 50 {
		r := ccRead(t, h.doGuest(t, http.MethodPost, "/api/v1/guest/replies", copyA, map[string]any{"body": fmt.Sprintf("reply %d", i)}))
		switch r.status {
		case http.StatusCreated:
			stored++
			// One outbox row per copy mail, as the splitter queues them. The
			// change is copy-caused, so the rows spend the copy mail budget.
			ev := notification.Event{Type: notification.EventTicketReplied, TicketID: tk.ID,
				CCMail: []uuid.UUID{otherB}, CCFromCopy: true, TrackingNumber: string(tk.TrackingNumber)}
			_, ok, err := h.srv.PrepareCCMail(notify.WithDeliveryForTest(ctx, uuid.New(), 1), ev)
			if errors.Is(err, notify.ErrCCBudgetSpent) {
				err = nil // the mail budget is spent: settled unsent, as the count below asserts
			}
			require.NoError(t, err)
			if ok {
				mailed++
			}
		case http.StatusTooManyRequests:
			require.Equal(t, "rate_limited", ccErrCode(r.v), "the usual rate-limit answer: %s", string(r.raw))
		default:
			t.Fatalf("reply %d: status %d, want 201 or 429: %s", i, r.status, string(r.raw))
		}
	}
	require.Equal(t, 20, stored, "the reply budget is 20 an hour per copy row; the rest are refused")
	require.Equal(t, 10, mailed, "another copy is mailed at most 10 times an hour, whatever the replies")
}
