package server_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// A reopen window that cannot be read is a fault, not "the window has passed":
// every requester-side write answers 500 and stores nothing. The tickets were
// resolved ten days ago under a 30-day window, so a fault read as the 7-day
// default would answer 409 reopen_window_closed.
func TestReopenWindow_AnUnreadableSettingIsAFaultNotARefusal(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	require.NoError(t, h.adminSvc.SetInt(ctx, admin.KeyReopenWindowDays, 30))

	mine, err := h.ticketSvc.Create(ctx, ticket.CreateInput{DescriptionFormat: ticket.TextFormatPlain, SourceChannel: ticket.ChannelWeb,
		Subject: "Laptop will not boot", Description: "d", CategoryID: h.catID, ReporterUserID: &h.userID})
	require.NoError(t, err)
	guests, _ := guestUploadsOn(t, h, 5, 5)
	for _, tk := range []ticket.Ticket{mine, guests} {
		_, err = h.ticketSvc.Resolve(ctx, tk.ID, "done", ticket.Actor{UserID: &h.adminID, Role: user.RoleAdmin})
		require.NoError(t, err)
		_, err = h.tx.Exec(`UPDATE tickets SET resolved_at = now() - interval '10 days' WHERE id = $1`, tk.ID)
		require.NoError(t, err)
	}
	token, err := h.ticketSvc.IssueGuestToken(ctx, guests.ID) // resolving replaced the first link
	require.NoError(t, err)
	failRead(t, h, admin.KeyReopenWindowDays)

	reply := map[string]any{"body": "still broken"}
	for name, send := range map[string]func() *http.Response{
		"reply": func() *http.Response {
			return h.doAsUser(t, http.MethodPost, "/api/v1/tickets/"+mine.ID.String()+"/replies", reply)
		},
		"upload": func() *http.Response {
			return uploadAttachmentAs(t, h, h.asRequester, mine.ID.String(), "log.txt", []byte("log"))
		},
		"guest reply": func() *http.Response {
			return h.doGuest(t, http.MethodPost, "/api/v1/guest/replies", token, reply)
		},
		"guest upload": func() *http.Response {
			return uploadGuestAttachment(t, h, token, "log.txt", []byte("log"))
		},
	} {
		t.Run(name, func(t *testing.T) {
			res := send()
			requireInternal(t, res.StatusCode, readBody(t, res))
		})
	}

	for _, tk := range []ticket.Ticket{mine, guests} {
		replies, err := h.ticketSvc.ListReplies(ctx, tk.ID)
		require.NoError(t, err)
		require.Empty(t, replies)
		require.Empty(t, attachmentsOf(t, h, tk.ID))
	}
}
