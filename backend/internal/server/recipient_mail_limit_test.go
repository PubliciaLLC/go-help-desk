package server_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/notification"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
)

// The budget is per address, whatever its letter case. Over it the answer is the
// same 202, and the link already mailed still works.
func TestSignup_MailPerAddressIsLimited(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	h.openSignup(t)
	for range 9 {
		h.signupFor(t, "eve@signup.test")
	}
	h.signupFor(t, "EVE@signup.test")
	last := h.verifyMail.latest(t)

	h.signupFor(t, "eve@signup.test")

	require.Equal(t, last, h.verifyMail.latest(t), "nothing more is sent")
	status, email := h.lookupLink(t, last)
	require.Equal(t, http.StatusOK, status, "and the live link is left alone")
	require.Equal(t, "eve@signup.test", strings.ToLower(email))

	h.signupFor(t, "ada@signup.test")
	require.NotEqual(t, last, h.verifyMail.latest(t), "another address is not affected")
}

func TestGuestFiling_MailPerAddressIsLimited(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	require.NoError(t, h.adminSvc.SetBool(ctx, admin.KeyGuestSubmissionEnabled, true))
	h.dispatcher.record = true // filing only queues; the calls below are the sends
	file := func(channel ticket.SourceChannel) ticket.Ticket {
		email := "guest@test.local"
		tk, err := h.ticketSvc.Create(ctx, ticket.CreateInput{
			DescriptionFormat: ticket.TextFormatPlain, SourceChannel: channel,
			Subject: "Printer jammed", Description: "again", CategoryID: h.catID, GuestEmail: &email, GuestName: "Ada"})
		require.NoError(t, err)
		return tk
	}
	mailed := func(tk ticket.Ticket) bool {
		_, ok, err := h.srv.PrepareGuestLink(ctx, notification.Event{
			Type: notification.EventTicketCreated, TicketID: tk.ID, Recipient: "guest@test.local", GuestLink: true})
		require.NoError(t, err)
		return ok
	}

	var last ticket.Ticket
	for range 10 {
		last = file(ticket.ChannelGuest)
		require.True(t, mailed(last))
	}
	require.False(t, mailed(file(ticket.ChannelGuest)), "over the budget: filed, not mailed")
	require.True(t, mailed(file(ticket.ChannelWeb)), "a ticket staff file is not charged")

	_, ok, err := h.srv.PrepareGuestLink(ctx, resendEvent(string(last.TrackingNumber), "guest@test.local"))
	require.NoError(t, err)
	require.True(t, ok, "a link asked for has its own count")

	h.openSignup(t)
	h.signupFor(t, "guest@test.local")
	require.NotEmpty(t, h.verifyMail.latest(t), "and so has signup")
}

func TestGuestResend_MailPerAddressIsLimited(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	sent := 0
	for range 11 { // one resend for each of eleven tickets, so the per-ticket limit never applies
		tk, _ := seedGuestTicket(t, h)
		_, ok, err := h.srv.PrepareGuestLink(ctx, resendEvent(string(tk.TrackingNumber), "guest@test.local"))
		require.NoError(t, err)
		if ok {
			sent++
		}
	}
	require.Equal(t, 10, sent)
}

// A copy asking for its own link is held to the same count.
func TestGuestResend_ACopysMailPerAddressIsLimited(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	setTicketCC(t, h, true)
	setGuestPosition(t, h, posSubmission)
	sent := 0
	for range 11 {
		tk, _ := guestOwnedTicket(t, h)
		ccLinkOn(t, h, tk.ID, "copied@test.local")
		_, ok, err := h.srv.PrepareGuestLink(ctx, resendEvent(string(tk.TrackingNumber), "copied@test.local"))
		require.NoError(t, err)
		if ok {
			sent++
		}
	}
	require.Equal(t, 10, sent)
}
