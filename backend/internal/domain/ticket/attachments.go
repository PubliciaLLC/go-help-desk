package ticket

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/notification"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/viewer"
)

// CanUploadAttachment reports whether the viewer, as access (how the viewer
// reaches the ticket), may attach a file to it right now. It is the reply
// door's rule (CanAccessUpdate), so an attachment and a reply cannot drift
// apart: staff and administrators are not asked, the reporter and a copy are
// asked the lifecycle, and a copy at read is refused.
func (s *Service) CanUploadAttachment(ctx context.Context, ticketID uuid.UUID, access Access, reopenWindowDays int) error {
	t, status, err := s.ticketAndStatus(ctx, ticketID)
	if err != nil {
		return err
	}
	return CanAccessUpdate(t, access, status, reopenWindowDays)
}

// CopyUploadActor is the actor a copy's own link uploads as (WP-21, design §2.4
// step 3): the row the link names, on this ticket, at a tier that may attach.
// A row not on the ticket is ErrNotFound and a read-only row is ErrForbidden;
// the caller answers both with the generic 404, before any budget is spent or
// any byte of the body is read.
func (s *Service) CopyUploadActor(ctx context.Context, ticketID, ccID uuid.UUID) (Actor, error) {
	rows, err := s.store.ListCCs(ctx, ticketID)
	if err != nil {
		return Actor{}, fmt.Errorf("reading copy recipients: %w", err)
	}
	row, ok := findCC(rows, ccID)
	if !ok {
		return Actor{}, ErrNotFound
	}
	tier := EffectiveCCAccess(ccRowOf(row), viewer.Requester)
	if tier == CCRead {
		return Actor{}, ErrForbidden
	}
	id := row.ID
	return Actor{Role: user.RoleUser, CCID: &id, CCTier: tier}, nil
}

// CanGuestUploadAttachment is CanUploadAttachment for a guest. The caller has
// already resolved a token to this one ticket — see AddGuestReply — so there
// is no ownership left to check, only the lifecycle rule.
func (s *Service) CanGuestUploadAttachment(ctx context.Context, ticketID uuid.UUID, reopenWindowDays int) error {
	t, status, err := s.ticketAndStatus(ctx, ticketID)
	if err != nil {
		return err
	}
	return CanGuestUpdate(t, status, reopenWindowDays)
}

// ── Attachments ───────────────────────────────────────────────────────────────

// CreateAttachment records attachment metadata after the file has been written to disk.
//
// actor is who uploaded it. For a requester (a reporting user, or a guest, who
// is Actor{Role: RoleUser} with no UserID) the ticket is locked and checked
// again here (#349): the upload was authorised before the file was read,
// scanned and written, which is the widest gap between a check and a write in
// the system, and a close that committed in it must refuse the row. Returns
// ErrClosed, and the caller removes the file. Staff are not asked.
func (s *Service) CreateAttachment(ctx context.Context, a Attachment, actor Actor, reopenWindowDays int) error {
	return s.atomic.InTx(ctx, func(st Store, _ audit.Store, ch *notification.Changes) error {
		locked, err := s.refuseRequesterOnClosed(ctx, st, a.TicketID, actor, reopenWindowDays)
		if err != nil {
			return err
		}
		return s.addAttachment(ctx, st, ch, locked, a, actor)
	})
}

// addAttachment writes the row and raises ticket.attachment_added with its id
// (#630). No mail (D39): a file usually comes with a reply, which mails. locked
// is the ticket row when the caller already read it, and zero otherwise (staff
// are not locked), in which case it is read here, inside the transaction, so the
// event describes the ticket the row was added to.
func (s *Service) addAttachment(ctx context.Context, st Store, ch *notification.Changes, locked Ticket, a Attachment, actor Actor) error {
	// The copy the upload came through is the actor's, not the caller's: the
	// row names it so staff can tell which copy attached the file (WP-20).
	a.CCID = actor.CCID
	if err := st.CreateAttachment(ctx, a); err != nil {
		return err
	}
	if locked.ID == uuid.Nil {
		var err error
		if locked, err = st.GetByID(ctx, a.TicketID); err != nil {
			return err
		}
	}
	ev := raiseOn(locked, actor, time.Now())
	ev.Kinds = []notification.EventType{notification.EventTicketAttachmentAdded}
	ev.Payload = map[string]any{"attachment_id": a.ID}
	ch.Raise(ev)
	return nil
}

// CreateGuestAttachment is CreateAttachment for a guest, and the authority on the
// per-ticket cap (#445): the count is taken inside the transaction that holds
// the ticket's row lock, so uploads racing for the last slot cannot all pass.
// Returns ErrGuestAttachmentLimit when the ticket already holds max guest files.
//
// The closure is safe to run again (the transaction runner retries a deadlock,
// #541): it captures nothing it writes to; n and err are its own.
func (s *Service) CreateGuestAttachment(ctx context.Context, a Attachment, actor Actor, max, reopenWindowDays int) error {
	return s.atomic.InTx(ctx, func(st Store, _ audit.Store, ch *notification.Changes) error {
		// Takes the ticket's row lock (a guest is a requester), which is what
		// serialises concurrent uploads: the second one's count below waits
		// for the first to commit and sees its row.
		locked, err := s.refuseRequesterOnClosed(ctx, st, a.TicketID, actor, reopenWindowDays)
		if err != nil {
			return err
		}
		n, err := st.CountGuestAttachments(ctx, a.TicketID)
		if err != nil {
			return err
		}
		if n >= max {
			return ErrGuestAttachmentLimit
		}
		return s.addAttachment(ctx, st, ch, locked, a, actor)
	})
}

// refuseRequesterOnClosed is the lifecycle check for a requester-side write
// that is about to happen. It takes the ticket's row lock and runs
// lifecycleAllowsReply on the locked row, so a Closed ticket, and a Resolved
// one past its reopen window, refuse the insert even when the check before it
// passed (the race the reply, attachment and guest-attachment doors share).
// It returns the locked row for the caller to reuse. Staff and administrators
// take no lock and are not asked: a zero Ticket and nil. A copy is a requester
// whatever its role. The lifecycle is asked of every requester-role actor: a
// user who is not the reporter is refused upstream by Access, so nothing here
// lets one through by skipping the check.
func (s *Service) refuseRequesterOnClosed(ctx context.Context, st Store, ticketID uuid.UUID, actor Actor, reopenWindowDays int) (Ticket, error) {
	if !actor.requesterRole() {
		return Ticket{}, nil
	}
	locked, err := st.GetByIDForUpdate(ctx, ticketID)
	if err != nil {
		return Ticket{}, err
	}
	if err := lifecycleAllowsReply(locked, s.lockedStatus(locked), reopenWindowDays); err != nil {
		return Ticket{}, err
	}
	return locked, nil
}

// AttachmentOn is the attachment attID on ticket ticketID. An attachment that
// is on another ticket and one that does not exist are the same answer, word
// for word (ErrNotFound, "not found: attachment <id>"): a caller who may see
// one ticket learns nothing about an attachment id that is not theirs. The
// download and the reputation re-check both resolve through it.
func (s *Service) AttachmentOn(ctx context.Context, ticketID, attID uuid.UUID) (Attachment, error) {
	att, err := s.store.GetAttachmentByID(ctx, attID)
	if err != nil {
		return Attachment{}, err
	}
	if att.TicketID != ticketID {
		// The words the store gives a miss (ticketstore.wrapNotFound): a test in
		// the server package holds the two together.
		return Attachment{}, fmt.Errorf("%w: attachment %s", ErrNotFound, attID)
	}
	return att, nil
}

// AnyAttachmentExists reports whether any attachment is stored on the instance.
func (s *Service) AnyAttachmentExists(ctx context.Context) (bool, error) {
	return s.store.AnyAttachmentExists(ctx)
}

// CountGuestAttachments is how many files a guest has attached to the ticket
// (#445); staff and reporter uploads are not counted.
func (s *Service) CountGuestAttachments(ctx context.Context, ticketID uuid.UUID) (int, error) {
	return s.store.CountGuestAttachments(ctx, ticketID)
}

// ListAttachments returns all attachments for a ticket.
func (s *Service) ListAttachments(ctx context.Context, ticketID uuid.UUID) ([]Attachment, error) {
	return s.store.ListAttachments(ctx, ticketID)
}

// QuarantinedTicketIDs reports which of the given tickets hold a quarantined
// attachment, as a set. One query for a whole page of the ticket list.
func (s *Service) QuarantinedTicketIDs(ctx context.Context, ticketIDs []uuid.UUID) (map[uuid.UUID]bool, error) {
	if len(ticketIDs) == 0 {
		return nil, nil
	}
	ids, err := s.store.QuarantinedTicketIDs(ctx, ticketIDs)
	if err != nil {
		return nil, fmt.Errorf("finding tickets with quarantined attachments: %w", err)
	}
	out := make(map[uuid.UUID]bool, len(ids))
	for _, id := range ids {
		out[id] = true
	}
	return out, nil
}
