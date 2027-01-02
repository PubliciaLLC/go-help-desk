package server_test

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/ticketstore"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
)

// A copy recipient's reply, signed in or by the copy's link, puts the ticket back
// among those waiting for the help desk, as the requester's reply does.
func TestAwaitingReply_ACopysReplyCounts(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	setTicketCC(t, h, true)
	setGuestPosition(t, h, posCopyOnly)

	// answered is a ticket of somebody else's whose last word is the help desk's.
	answered := func(subject string) ticket.Ticket {
		tk := ticketFor(t, h, subject, h.adminID)
		require.NoError(t, h.ticketStore.CreateReply(ctx, ticket.Reply{ID: uuid.New(), TicketID: tk.ID,
			AuthorID: &h.staffID, Body: "answered", BodyFormat: ticket.TextFormatPlain,
			CreatedAt: time.Now().Add(-time.Minute)}))
		return tk
	}
	awaiting := func(id uuid.UUID) bool {
		res := h.doAsAdmin(t, http.MethodGet, "/api/v1/tickets?scope=all&awaiting_reply=true&limit=200", nil)
		defer res.Body.Close()
		require.Equal(t, http.StatusOK, res.StatusCode)
		var rows []struct {
			ID uuid.UUID `json:"id"`
		}
		require.NoError(t, json.NewDecoder(res.Body).Decode(&rows))
		return slices.ContainsFunc(rows, func(r struct {
			ID uuid.UUID `json:"id"`
		}) bool {
			return r.ID == id
		})
	}

	t.Run("signed in", func(t *testing.T) {
		tk := answered("Copy replies signed in")
		_, err := h.ticketStore.InsertCC(ctx, ticketstore.CC{ID: uuid.New(), TicketID: tk.ID,
			Email: "signed-in-copy@example.test", UserID: uuid.NullUUID{UUID: h.userID, Valid: true},
			AddedBy: "requester", CanReply: true})
		require.NoError(t, err)
		require.False(t, awaiting(tk.ID), "precondition: the help desk spoke last")

		res := h.doAsUser(t, http.MethodPost, "/api/v1/tickets/"+tk.ID.String()+"/replies",
			map[string]any{"body": "from the copy"})
		res.Body.Close()
		require.Equal(t, http.StatusCreated, res.StatusCode)
		require.True(t, awaiting(tk.ID))
	})

	t.Run("by the copy's link", func(t *testing.T) {
		tk := answered("Copy replies by link")
		_, link := ccLinkOn(t, h, tk.ID, "link-copy@example.test")
		require.False(t, awaiting(tk.ID), "precondition: the help desk spoke last")

		res := h.doGuest(t, http.MethodPost, "/api/v1/guest/replies", link, guestReplyBody("from the copy"))
		res.Body.Close()
		require.Equal(t, http.StatusCreated, res.StatusCode)
		require.True(t, awaiting(tk.ID))
	})
}
