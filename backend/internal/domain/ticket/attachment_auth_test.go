package ticket_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/capability"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// CanUploadAttachment and CanGuestUploadAttachment (#315, found by an
// adversarial review of #312): handleUploadAttachment checked ownership and
// nothing else, so a reporter could attach a file to their own Closed
// ticket even though the equivalent reply was already refused.
//
// WP-20: CanUploadAttachment takes the Access the viewer holds on the ticket,
// not the reporter or the role, and asks CanAccessUpdate, the same rule the
// reply door asks. A copy at read is refused before the lifecycle is read.

func (h *harness) seedOpenTicket(reporterID uuid.UUID) ticket.Ticket {
	t := ticket.Ticket{DescriptionFormat: ticket.TextFormatPlain, SourceChannel: ticket.ChannelWeb,
		ID:             uuid.New(),
		TrackingNumber: "HD-100001",
		Subject:        "Needs a screenshot",
		ReporterUserID: &reporterID,
		StatusID:       h.newStatus.ID,
		CreatedAt:      time.Now(),
		UpdatedAt:      time.Now(),
	}
	h.store.seed(t)
	return t
}

// reporterAccess is the Access of the ticket's own reporter.
func reporterAccess() ticket.Access {
	return ticket.Access{Open: true, Persona: capability.Requester}
}

// staffAccess is the Access of a staff member in scope.
func staffAccess() ticket.Access {
	return ticket.Access{Open: true, Persona: capability.Staff}
}

// ccAccess is the Access of a copy recipient at tier.
func ccAccess(tier ticket.CCTier) ticket.Access {
	return ticket.Access{Open: true, Persona: capability.CC, CCRowID: uuid.New(), CCAccess: tier}
}

func TestCanUploadAttachment_ReporterMustOwnTheTicket(t *testing.T) {
	h := newHarness(t)
	owner := uuid.New()
	tk := h.seedOpenTicket(owner)

	require.NoError(t, h.svc.CanUploadAttachment(context.Background(), tk.ID, reporterAccess(), 7))

	// A stranger reaches no ticket: their Access is not open, and that is
	// forbidden whatever the ticket's state.
	err := h.svc.CanUploadAttachment(context.Background(), tk.ID, ticket.Access{}, 7)
	require.ErrorIs(t, err, ticket.ErrForbidden)
}

func TestCanUploadAttachment_StaffAndAdminBypassOwnership(t *testing.T) {
	h := newHarness(t)
	tk := h.seedOpenTicket(uuid.New())

	for _, a := range []ticket.Access{
		staffAccess(),
		{Open: true, Persona: capability.Admin},
	} {
		require.NoError(t, h.svc.CanUploadAttachment(context.Background(), tk.ID, a, 7),
			"persona %v must not need to own the ticket", a.Persona)
	}
}

func TestCanUploadAttachment_ObeysTheLifecycle(t *testing.T) {
	owner := uuid.New()
	staff := ticket.Actor{UserID: ptr(uuid.New()), Role: user.RoleStaff}

	t.Run("refused on a closed ticket", func(t *testing.T) {
		h := newHarness(t)
		tk := h.seedOpenTicket(owner)
		require.NoError(t, h.svc.Close(context.Background(), tk.ID, staff))

		err := h.svc.CanUploadAttachment(context.Background(), tk.ID, reporterAccess(), 7)
		require.ErrorIs(t, err, ticket.ErrClosed)
	})

	t.Run("allowed on a resolved ticket inside the reopen window", func(t *testing.T) {
		h := newHarness(t)
		tk := h.seedResolved(owner)

		err := h.svc.CanUploadAttachment(context.Background(), tk.ID, reporterAccess(), 7)
		require.NoError(t, err)
	})

	t.Run("refused on a resolved ticket past the reopen window", func(t *testing.T) {
		h := newHarness(t)
		tk := h.seedResolved(owner)

		err := h.svc.CanUploadAttachment(context.Background(), tk.ID, reporterAccess(), 0)
		require.ErrorIs(t, err, ticket.ErrReopenWindowClosed)
	})

	t.Run("staff may still attach to a closed ticket", func(t *testing.T) {
		h := newHarness(t)
		tk := h.seedOpenTicket(owner)
		require.NoError(t, h.svc.Close(context.Background(), tk.ID, staff))

		err := h.svc.CanUploadAttachment(context.Background(), tk.ID, staffAccess(), 7)
		require.NoError(t, err, "staff and admin are exempt from the lifecycle rule, same as a reply")
	})
}

// TestCanUploadAttachment_CopyTiers: a copy attaches at reply and reply_notes,
// never at read, and the copy's lifecycle is the requester's.
func TestCanUploadAttachment_CopyTiers(t *testing.T) {
	t.Run("reply tier on an open ticket", func(t *testing.T) {
		h := newHarness(t)
		tk := h.seedOpenTicket(uuid.New())
		require.NoError(t, h.svc.CanUploadAttachment(context.Background(), tk.ID, ccAccess(ticket.CCReply), 7))
	})

	t.Run("reply_notes tier on an open ticket", func(t *testing.T) {
		h := newHarness(t)
		tk := h.seedOpenTicket(uuid.New())
		require.NoError(t, h.svc.CanUploadAttachment(context.Background(), tk.ID, ccAccess(ticket.CCReplyNotes), 7))
	})

	t.Run("read tier is forbidden on an open ticket", func(t *testing.T) {
		h := newHarness(t)
		tk := h.seedOpenTicket(uuid.New())
		err := h.svc.CanUploadAttachment(context.Background(), tk.ID, ccAccess(ticket.CCRead), 7)
		require.ErrorIs(t, err, ticket.ErrForbidden)
	})

	t.Run("read tier on a closed ticket is forbidden, not closed", func(t *testing.T) {
		h := newHarness(t)
		tk := h.seedOpenTicket(uuid.New())
		require.NoError(t, h.svc.Close(context.Background(), tk.ID, ticket.Actor{UserID: ptr(uuid.New()), Role: user.RoleStaff}))
		err := h.svc.CanUploadAttachment(context.Background(), tk.ID, ccAccess(ticket.CCRead), 7)
		require.ErrorIs(t, err, ticket.ErrForbidden, "a read-only copy learns nothing about the ticket's state")
	})

	t.Run("reply tier on a closed ticket", func(t *testing.T) {
		h := newHarness(t)
		tk := h.seedOpenTicket(uuid.New())
		require.NoError(t, h.svc.Close(context.Background(), tk.ID, ticket.Actor{UserID: ptr(uuid.New()), Role: user.RoleStaff}))
		err := h.svc.CanUploadAttachment(context.Background(), tk.ID, ccAccess(ticket.CCReply), 7)
		require.ErrorIs(t, err, ticket.ErrClosed)
	})

	t.Run("staff in the copy persona on a closed ticket is refused", func(t *testing.T) {
		h := newHarness(t)
		tk := h.seedOpenTicket(uuid.New())
		require.NoError(t, h.svc.Close(context.Background(), tk.ID, ticket.Actor{UserID: ptr(uuid.New()), Role: user.RoleStaff}))
		err := h.svc.CanUploadAttachment(context.Background(), tk.ID, ccAccess(ticket.CCReplyNotes), 7)
		require.ErrorIs(t, err, ticket.ErrClosed, "a staff member outside scope is a copy, and a copy is the requester's side")
	})

	t.Run("reply tier on a resolved ticket past the window", func(t *testing.T) {
		h := newHarness(t)
		tk := h.seedResolved(uuid.New())
		err := h.svc.CanUploadAttachment(context.Background(), tk.ID, ccAccess(ticket.CCReply), 0)
		require.ErrorIs(t, err, ticket.ErrReopenWindowClosed)
	})
}

func TestCanGuestUploadAttachment_HasNoOwnershipCheckButObeysTheLifecycle(t *testing.T) {
	owner := uuid.New()
	staff := ticket.Actor{UserID: ptr(uuid.New()), Role: user.RoleStaff}

	t.Run("a guest with no reporter account may still attach", func(t *testing.T) {
		h := newHarness(t)
		email := "guest@example.test"
		tk, err := h.svc.Create(context.Background(), ticket.CreateInput{DescriptionFormat: ticket.TextFormatPlain, SourceChannel: ticket.ChannelWeb,
			Subject: "No account", Description: "guest ticket", CategoryID: uuid.New(),
			GuestEmail: &email, GuestName: "Ada",
		})
		require.NoError(t, err)

		require.NoError(t, h.svc.CanGuestUploadAttachment(context.Background(), tk.ID, 7))
	})

	t.Run("refused on a closed ticket", func(t *testing.T) {
		h := newHarness(t)
		tk := h.seedOpenTicket(owner)
		require.NoError(t, h.svc.Close(context.Background(), tk.ID, staff))

		err := h.svc.CanGuestUploadAttachment(context.Background(), tk.ID, 7)
		require.ErrorIs(t, err, ticket.ErrClosed)
	})

	t.Run("allowed on a resolved ticket inside the reopen window", func(t *testing.T) {
		h := newHarness(t)
		tk := h.seedResolved(owner)

		require.NoError(t, h.svc.CanGuestUploadAttachment(context.Background(), tk.ID, 7))
	})

	t.Run("refused on a resolved ticket past the reopen window", func(t *testing.T) {
		h := newHarness(t)
		tk := h.seedResolved(owner)

		err := h.svc.CanGuestUploadAttachment(context.Background(), tk.ID, 0)
		require.ErrorIs(t, err, ticket.ErrReopenWindowClosed)
	})
}
