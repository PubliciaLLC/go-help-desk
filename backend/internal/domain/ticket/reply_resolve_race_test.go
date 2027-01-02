package ticket_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/notification"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// Staff resolve the ticket after the requester's reply was checked and before it
// is written. The reply reopens it, as the same reply a moment later would: left
// Resolved, the ticket would auto-close with "still broken" as its last message.
// It holds for the retry of a rolled-back attempt too: rerunServiceWith runs the
// closure twice, and only the committed attempt counts.
func TestAddReply_AResolveThatCommitsFirstIsReopened(t *testing.T) {
	reporter, stranger := uuid.New(), uuid.New()
	for name, actor := range map[string]ticket.Actor{
		"reporter": {UserID: &reporter, Role: user.RoleUser},
		"guest":    {Role: user.RoleUser},
		"copy":     {UserID: &stranger, Role: user.RoleUser, CCID: ptr(uuid.New()), CCTier: ticket.CCReply},
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			seeded := h.seedOpen()
			seeded.ReporterUserID = &reporter
			h.store.seed(seeded)
			svc := h.rerunServiceWith(t, func() {
				resolved := seeded
				now := time.Now()
				resolved.StatusID, resolved.ResolvedAt = h.resolvedStatus.ID, &now
				h.store.seed(resolved)
			}, func() {})

			var err error
			if actor.UserID == nil {
				_, err = svc.AddGuestReply(context.Background(), ticket.ReplyInput{
					TicketID:             seeded.ID,
					Body:                 "still broken",
					Format:               ticket.TextFormatPlain,
					ReopenWindowDays:     7,
					ReopenTargetStatusID: h.pendingStatus.ID,
				})
			} else {
				_, err = svc.AddReply(context.Background(), ticket.ReplyInput{
					TicketID:             seeded.ID,
					Body:                 "still broken",
					Format:               ticket.TextFormatPlain,
					Actor:                actor,
					ReopenWindowDays:     7,
					ReopenTargetStatusID: h.pendingStatus.ID,
				})
			}
			require.NoError(t, err)

			got, err := h.store.GetByID(context.Background(), seeded.ID)
			require.NoError(t, err)
			require.Equal(t, h.pendingStatus.ID, got.StatusID)
			require.Nil(t, got.ResolvedAt)
			require.NotNil(t, got.PendingSince, "the target's own rules apply")
			require.Equal(t, 1, got.ReopenCount)
			require.Contains(t, h.dispatcher.types(), notification.EventTicketReopened)
			require.Len(t, h.store.replies[seeded.ID], 1)
		})
	}
}
