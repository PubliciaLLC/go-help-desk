package ticket

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/capability"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/notification"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/viewer"
)

// ResolveAsDuplicate creates a duplicate_of link and resolves the source ticket
// in one atomic transaction. It combines the link creation with the resolution,
// ensuring both succeed or both fail together.
//
// Links are staff data, so it refuses anybody else (ticket.links.write) before
// it looks at the request. A requester is refused by the status rule first, with
// the refusal they have always had (ErrForbidden); both are authorisation, and
// both come before any validation.
func (s *Service) ResolveAsDuplicate(ctx context.Context, v viewer.Viewer, sourceID, targetID uuid.UUID, notes string, actor Actor) (Ticket, error) {
	if err := CanTransitionStatus(s.sys.resolved, actor.Role); err != nil {
		return Ticket{}, fmt.Errorf("cannot resolve ticket: %w", err)
	}
	if err := capability.Require(v, capability.TicketLinksWrite); err != nil {
		return Ticket{}, err
	}
	if err := checkResolutionNotes("resolution_notes", notes); err != nil {
		return Ticket{}, err
	}
	if sourceID == targetID {
		return Ticket{}, fmt.Errorf("cannot resolve as duplicate: %w", ErrSelfLink)
	}

	var t Ticket
	var alreadyResolved bool
	var alreadyLinked bool
	now := time.Now()

	if err := s.atomic.InTx(ctx, func(st Store, au audit.Store, ch *notification.Changes) error {
		source, target, err := lockLinkPair(ctx, st, sourceID, targetID)
		if err != nil {
			return err
		}

		// Apply default notes if empty.
		resolution := notes
		if strings.TrimSpace(resolution) == "" {
			resolution = DuplicateResolutionNotes(target.TrackingNumber)
		}

		// Check for the exact link before inserting, rather than attempting the
		// insert and catching ErrLinkAlreadyExists: Postgres marks the whole
		// transaction aborted the instant one statement fails a constraint, so
		// catching that error in Go and carrying on does not work here — every
		// statement after it (resolveInTx's own reads and writes) would fail
		// with "current transaction is aborted" (25P02), turning the intended
		// 200 into a 500. A plain existence check has no such cost, and it is
		// race-safe here specifically because the FOR UPDATE locks taken above
		// already cover both sourceID and targetID: CreateLink's FK check
		// requires a FOR KEY SHARE lock on each referenced row, which
		// conflicts with the FOR UPDATE this transaction already holds, so no
		// concurrent link insert on this exact pair can land between this
		// check and this transaction's commit.
		// Captured, so decided afresh on every attempt: a retry must not
		// inherit "found" from an attempt that was rolled back.
		alreadyLinked = false
		existingLinks, err := st.ListLinks(ctx, sourceID)
		if err != nil {
			return fmt.Errorf("checking for an existing duplicate link: %w", err)
		}
		for _, l := range existingLinks {
			if l.TargetTicketID == targetID && l.LinkType == LinkDuplicateOf {
				alreadyLinked = true
				break
			}
		}
		if !alreadyLinked {
			// The identical duplicate_of link not existing yet is the normal
			// case; when it does, it is satisfied, not a conflict (#194).
			// Staff may have linked the two tickets earlier without checking
			// "resolve as duplicate", and later want to resolve — aborting
			// the whole transaction over a link that already says exactly
			// what this call asked for left the ticket stuck unresolved for
			// no reason. A same-pair link of a DIFFERENT type does not match
			// this check, so it is created normally alongside the new one,
			// with no special-casing needed.
			link := TicketLink{SourceTicketID: sourceID, TargetTicketID: targetID, LinkType: LinkDuplicateOf}
			if err := st.CreateLink(ctx, link); err != nil {
				return fmt.Errorf("creating duplicate link: %w", err)
			}
			if err := auditLink(ctx, au, actor, AuditActionLinked, link); err != nil {
				return err
			}
			// #229: announced only when a link was made — AddLink (or an
			// earlier ResolveAsDuplicate call) already announced the link that
			// existed, and announcing it again on every repeat call, including
			// a genuine double-submit, reported the same link as freshly made
			// every time. On the source ticket, in the same event as the
			// resolution below: one change, one event (#506).
			linked := raiseOn(source, actor, now)
			linked.Kinds = []notification.EventType{notification.EventTicketLinked}
			linked.Payload = map[string]any{"target_id": targetID, "link_type": LinkDuplicateOf}
			ch.Raise(linked)
		}

		// Resolve the source ticket. Link creation above is already
		// idempotent-satisfied (#194) regardless of the ticket's resolved
		// state, so it always runs; resolveInTx itself is the one that skips
		// the resolve side effects on a double-submit. See #209.
		//
		// sameTarget: alreadyLinked. #225's narrower no-op guard requires the
		// TARGET to match what's already stored, not just the notes text —
		// two custom-notes calls that happen to use identical wording but
		// name a DIFFERENT target must not be treated as a no-op merely
		// because the strings match; alreadyLinked (a new link was NOT just
		// created) is exactly "this call's target is the one already on
		// record."
		var txErr error
		t, alreadyResolved, txErr = s.resolveInTx(ctx, st, au, ch, sourceID, resolution, actor, now, alreadyLinked)
		return txErr
	}); err != nil {
		return Ticket{}, err
	}

	// True double-submit (e.g. a stale second tab): identical notes against
	// the same already-linked target, so the resolve side effects already
	// happened once. See #209 and #225.
	if alreadyResolved {
		return t, nil
	}

	s.recordResolvedAfterStatus(ctx, t, now)

	return t, nil
}

// AddLink creates a directed link between two tickets.
//
// Links are staff data (DESIGN, "Linked Tickets"): the service refuses anybody
// but staff and administrators itself (ticket.links.write), so no second caller
// gets round the route, and it does so first, before it validates the request:
// a requester who sends a bad link type is told no, not what was wrong with it.
func (s *Service) AddLink(ctx context.Context, v viewer.Viewer, sourceID, targetID uuid.UUID, lt LinkType, actor Actor) error {
	if err := capability.Require(v, capability.TicketLinksWrite); err != nil {
		return err
	}
	if sourceID == targetID {
		return fmt.Errorf("cannot add link: %w", ErrSelfLink)
	}
	// Validate LinkType before attempting to write to the database.
	if !lt.Valid() {
		return fmt.Errorf("%q: %w", lt, ErrInvalidLinkType)
	}

	if err := s.atomic.InTx(ctx, func(st Store, au audit.Store, ch *notification.Changes) error {
		source, _, err := lockLinkPair(ctx, st, sourceID, targetID)
		if err != nil {
			return err
		}
		// Staff may link a Closed ticket: it is how a follow-up is tied to it.
		// (A requester may not link at all, so there is no closed-ticket rule
		// for one: #349's check was unreachable once the service refused them.)
		link := TicketLink{SourceTicketID: sourceID, TargetTicketID: targetID, LinkType: lt}
		if err := st.CreateLink(ctx, link); err != nil {
			return fmt.Errorf("creating link: %w", err)
		}
		if err := auditLink(ctx, au, actor, AuditActionLinked, link); err != nil {
			return err
		}
		ev := raiseOn(source, actor, time.Now())
		ev.Kinds = []notification.EventType{notification.EventTicketLinked}
		ev.Payload = map[string]any{"target_id": targetID, "link_type": lt}
		ch.Raise(ev)
		return nil
	}); err != nil {
		return err
	}
	return nil
}

// Audit actions for a link made or removed.
const (
	AuditActionLinked   = "linked"
	AuditActionUnlinked = "unlinked"
)

// auditLink records a link made or removed, on the source ticket, as the event
// is announced there. It says which ticket and what kind of link, by id.
func auditLink(ctx context.Context, au audit.Store, actor Actor, action string, l TicketLink) error {
	what := map[string]any{"target_ticket_id": l.TargetTicketID, "link_type": l.LinkType}
	before, after := map[string]any(nil), what
	if action == AuditActionUnlinked {
		before, after = what, nil
	}
	if err := au.Create(ctx, auditEntry(actor.UserID, "ticket", l.SourceTicketID, action, before, after)); err != nil {
		return fmt.Errorf("auditing a ticket link: %w", err)
	}
	return nil
}

// lockLinkPair locks both ticket rows FOR UPDATE, always the lexicographically
// smaller id first, before a link is written or deleted. Every link write goes
// through it (AddLink, RemoveLink, ResolveAsDuplicate). CreateLink's foreign keys
// alone take FOR KEY SHARE on both rows, so two opposite calls on one pair, or a
// link write beside a resolve of the source, would each wait for the other and
// Postgres would abort one with 40P01, a 500 (#196, #210). Returns the rows as
// source and target, whichever was locked first.
func lockLinkPair(ctx context.Context, st Store, sourceID, targetID uuid.UUID) (source, target Ticket, err error) {
	first, second := sourceID, targetID
	if bytes.Compare(second[:], first[:]) < 0 {
		first, second = second, first
	}
	lockedFirst, err := st.GetByIDForUpdate(ctx, first)
	if err != nil {
		return Ticket{}, Ticket{}, err
	}
	lockedSecond, err := st.GetByIDForUpdate(ctx, second)
	if err != nil {
		return Ticket{}, Ticket{}, err
	}
	source, target = lockedFirst, lockedSecond
	if source.ID != sourceID {
		source, target = lockedSecond, lockedFirst
	}
	return source, target, nil
}

// RemoveLink deletes a directed link between two tickets and announces it as
// ticket.unlinked on the source ticket, as ticket.linked is (#630). Both write
// an audit entry in the same transaction (auditLink).
//
// actor is who removed it; a credential with no person behind it passes an
// Actor with a nil UserID and the event names nobody. Removing a link that is
// not there is a success and announces nothing. Links are staff data: the
// service refuses anybody else itself, as AddLink does.
func (s *Service) RemoveLink(ctx context.Context, v viewer.Viewer, sourceID, targetID uuid.UUID, lt LinkType, actor Actor) error {
	if err := capability.Require(v, capability.TicketLinksWrite); err != nil {
		return err
	}
	return s.atomic.InTx(ctx, func(st Store, au audit.Store, ch *notification.Changes) error {
		source, _, err := lockLinkPair(ctx, st, sourceID, targetID)
		if err != nil {
			return err
		}
		removed, err := st.DeleteLink(ctx, sourceID, targetID, lt)
		if err != nil {
			return err
		}
		if !removed {
			return nil
		}
		link := TicketLink{SourceTicketID: sourceID, TargetTicketID: targetID, LinkType: lt}
		if err := auditLink(ctx, au, actor, AuditActionUnlinked, link); err != nil {
			return err
		}
		ev := raiseOn(source, actor, time.Now())
		ev.Kinds = []notification.EventType{notification.EventTicketUnlinked}
		ev.Payload = map[string]any{"target_id": targetID, "link_type": lt}
		ch.Raise(ev)
		return nil
	})
}

// ListLinks returns all links for a ticket.
func (s *Service) ListLinks(ctx context.Context, ticketID uuid.UUID) ([]TicketLink, error) {
	return s.store.ListLinks(ctx, ticketID)
}
