package server_test

// A copy's mail and a guest-link resend are decided at send time from the
// switches. A switch that cannot be read must come back as an error, so the
// outbox retries the mail. Read as "off" it is settled as "nobody to mail" and
// the mail is gone.

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/ticketstore"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/notification"
	"github.com/publiciallc/go-help-desk/backend/internal/server/notify"
)

func TestPrepareCCMail_AnUnreadableSwitchIsRetried(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	setGuestPosition(t, h, posCopyOnly)
	setTicketCC(t, h, true)
	tk := ticketFor(t, h, "Account ticket", h.userID)
	id := uuid.New()
	_, err := h.ticketStore.InsertCC(ctx, ticketstore.CC{ID: id, TicketID: tk.ID, Email: "copied@test.local", AddedBy: "requester", CanReply: true})
	require.NoError(t, err)
	ev := notification.Event{Type: notification.EventTicketReplied, TicketID: tk.ID,
		TrackingNumber: string(tk.TrackingNumber), Recipient: "requester@test.local",
		Kinds: []notification.EventType{notification.EventTicketReplied}, CCMail: []uuid.UUID{id}}

	_, ok, err := h.srv.PrepareCCMail(ctx, ev)
	require.NoError(t, err)
	require.True(t, ok, "healthy: the copy is mailed")

	// The faulted attempt must not spend the row's charge: the healthy retry
	// below is still mailed.
	failGuestSwitches(h)
	_, ok, err = h.srv.PrepareCCMail(ctx, ev)
	require.Error(t, err)
	require.False(t, ok)
	require.False(t, errors.Is(err, notify.ErrCCBudgetSpent))

	h.srv.SetAdminServiceForTest(h.adminSvc)
	_, ok, err = h.srv.PrepareCCMail(ctx, ev)
	require.NoError(t, err)
	require.True(t, ok, "the retry is mailed")
}

func TestPrepareGuestLink_AnUnreadableSwitchIsRetried(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	setGuestPosition(t, h, posSubmission)
	gt, _ := guestOwnedTicket(t, h)
	resend := notification.Event{Type: notification.EventGuestLinkResent, TrackingNumber: string(gt.TrackingNumber),
		Recipient: "guest@test.local", GuestLink: true}

	_, ok, err := h.srv.PrepareGuestLink(context.Background(), resend)
	require.NoError(t, err)
	require.True(t, ok, "healthy: the guest's link is sent")

	failGuestSwitches(h)
	_, ok, err = h.srv.PrepareGuestLink(context.Background(), resend)
	require.Error(t, err)
	require.False(t, ok)
}

func TestPrepareCCResend_AnUnreadableSwitchIsRetried(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	setGuestPosition(t, h, posCopyOnly)
	setTicketCC(t, h, true)
	tk := ticketFor(t, h, "Account ticket", h.userID)
	_, err := h.ticketStore.InsertCC(ctx, ticketstore.CC{ID: uuid.New(), TicketID: tk.ID, Email: "copied@test.local", AddedBy: "requester", CanReply: true})
	require.NoError(t, err)
	resend := notification.Event{Type: notification.EventGuestLinkResent, TrackingNumber: string(tk.TrackingNumber),
		Recipient: "copied@test.local", GuestLink: true}

	_, ok, err := h.srv.PrepareGuestLink(ctx, resend)
	require.NoError(t, err)
	require.True(t, ok, "healthy: the copy's link is sent")

	failGuestSwitches(h)
	_, ok, err = h.srv.PrepareGuestLink(ctx, resend)
	require.Error(t, err)
	require.False(t, ok)
}
