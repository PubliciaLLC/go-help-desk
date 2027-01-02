package ticket_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// WP-20: the locked insert re-decides the whole lifecycle, not only Closed, for
// every requester-side writer: a reply, an attachment, and a guest's attachment.
// The check before the write reads the ticket without a lock, so a ticket that
// is Resolved inside its window when the check reads it, and past the window
// when the insert takes the lock, must be refused at the insert. Staff are not
// asked.

// lapseBetweenCheckAndInsert makes the ticket's resolve pass its reopen window
// between the unlocked read (the check) and the locked read (the insert).
func lapseBetweenCheckAndInsert(h *harness, id uuid.UUID) {
	h.store.forUpdateReads = 0
	h.store.onRead = func(tk ticket.Ticket) ticket.Ticket {
		if tk.ID == id && h.store.forUpdateReads > 0 {
			long := time.Now().Add(-30 * 24 * time.Hour)
			tk.ResolvedAt = &long
		}
		return tk
	}
}

func TestLockedInsert_ResolvedPastWindowRefused_Reply(t *testing.T) {
	h := newHarness(t)
	reporter := uuid.New()
	seeded := h.seedResolved(reporter)
	lapseBetweenCheckAndInsert(h, seeded.ID)

	_, err := h.svc.AddReply(context.Background(), ticket.ReplyInput{
		TicketID:             seeded.ID,
		Body:                 "still broken",
		Format:               ticket.TextFormatPlain,
		Actor:                ticket.Actor{UserID: &reporter, Role: user.RoleUser},
		ReopenWindowDays:     7,
		ReopenTargetStatusID: h.newStatus.ID,
	})

	require.ErrorIs(t, err, ticket.ErrReopenWindowClosed)
	require.Empty(t, h.store.replies[seeded.ID], "no reply for a ticket past its window")
}

func TestLockedInsert_ResolvedPastWindowRefused_Attachment(t *testing.T) {
	h := newHarness(t)
	reporter := uuid.New()
	seeded := h.seedResolved(reporter)
	lapseBetweenCheckAndInsert(h, seeded.ID)

	err := h.svc.CreateAttachment(context.Background(),
		ticket.Attachment{ID: uuid.New(), TicketID: seeded.ID, Filename: "a.txt"},
		ticket.Actor{UserID: &reporter, Role: user.RoleUser}, 7)

	require.ErrorIs(t, err, ticket.ErrReopenWindowClosed)
	require.Zero(t, h.store.attachmentCreates)
}

func TestLockedInsert_ResolvedPastWindowRefused_GuestAttachment(t *testing.T) {
	h := newHarness(t)
	seeded := h.seedResolved(uuid.New())
	lapseBetweenCheckAndInsert(h, seeded.ID)

	err := h.svc.CreateGuestAttachment(context.Background(),
		ticket.Attachment{ID: uuid.New(), TicketID: seeded.ID, Filename: "a.txt", UploadedByGuest: true},
		ticket.Actor{Role: user.RoleUser}, 5, 7)

	require.ErrorIs(t, err, ticket.ErrReopenWindowClosed)
	require.Zero(t, h.store.attachmentCreates)
}

// A copy's upload is the requester's side at the insert too: a copy on a Closed
// ticket is refused whatever its persona, and the staff member in the copy
// persona is no exception.
func TestLockedInsert_CopyUploadIsLockedAndChecked(t *testing.T) {
	h := newHarness(t)
	seeded := h.seedOpenTicket(uuid.New())
	require.NoError(t, h.svc.Close(context.Background(), seeded.ID,
		ticket.Actor{UserID: ptr(uuid.New()), Role: user.RoleStaff}))
	copyID := uuid.New()
	staffID := uuid.New()

	err := h.svc.CreateAttachment(context.Background(),
		ticket.Attachment{ID: uuid.New(), TicketID: seeded.ID, Filename: "a.txt"},
		ticket.Actor{UserID: &staffID, Role: user.RoleUser, CCID: &copyID, CCTier: ticket.CCReplyNotes}, 7)

	require.ErrorIs(t, err, ticket.ErrClosed)
	require.Zero(t, h.store.attachmentCreates)
}

// Staff are not asked at the insert: a Resolved ticket past its window still
// takes a staff member's reply and file, as it did before.
func TestLockedInsert_StaffUnaffected(t *testing.T) {
	h := newHarness(t)
	seeded := h.seedResolved(uuid.New())
	lapseBetweenCheckAndInsert(h, seeded.ID)
	staff := ticket.Actor{UserID: ptr(uuid.New()), Role: user.RoleStaff}

	_, err := h.svc.AddReply(context.Background(), ticket.ReplyInput{
		TicketID:             seeded.ID,
		Body:                 "for the record",
		Format:               ticket.TextFormatPlain,
		Actor:                staff,
		ReopenWindowDays:     7,
		ReopenTargetStatusID: h.newStatus.ID,
	})
	require.NoError(t, err)

	require.NoError(t, h.svc.CreateAttachment(context.Background(),
		ticket.Attachment{ID: uuid.New(), TicketID: seeded.ID, Filename: "fix.txt"}, staff, 7))
	require.Equal(t, 1, h.store.attachmentCreates)
}
