package ticket

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/notification"
)

// applyStatusTimestamps keeps resolved_at, closed_at and the SLA pause fields
// consistent with the status a ticket is being moved to.
//
// Pure and taking the cached system statuses explicitly so the rule lives in
// one place rather than being re-derived at each of the five call sites that
// change a status. Called by every door that changes a status, inside its
// transaction, on the locked row.
func applyStatusTimestamps(t *Ticket, oldStatusID uuid.UUID, newStatus Status, sys *systemStatuses, now time.Time) {
	switch newStatus.ID {
	case sys.resolvedID:
		// Preserve the timestamp only when the ticket is ALREADY Resolved, so
		// re-resolving does not silently extend the reopen window. A ticket
		// arriving from any other status — notably Closed, which keeps its old
		// resolved_at — is being resolved afresh and gets a fresh stamp;
		// otherwise the reporter is judged against a window that expired
		// before this resolution happened.
		// oldStatusID, not t.StatusID: both callers assign the new status
		// before calling, so reading it here would always match.
		if oldStatusID != sys.resolvedID || t.ResolvedAt == nil {
			t.ResolvedAt = &now
		}
		t.ClosedAt = nil
	case sys.closedID:
		if t.ClosedAt == nil {
			t.ClosedAt = &now
		}
	default:
		// Any other status means the ticket is open again.
		t.ResolvedAt = nil
		t.ClosedAt = nil
	}

	// SLA pause. Decided from the ROW, not from oldStatusID: t.PendingSince
	// being set is the fact that an interval is open, so Pending→Pending is a
	// no-op, leaving Pending by any door closes the interval, and a status
	// renamed away from "Pending" still closes the interval it opened.
	entering := newStatus.Name == StatusNamePending
	switch {
	case entering && t.PendingSince == nil:
		t.PendingSince = &now
	case !entering && t.PendingSince != nil:
		// Clamped at zero: PendingSince may have been written by a different
		// app replica than the one computing now. With clock skew between
		// them, entering Pending on a fast-clocked replica and leaving on a
		// slow-clocked one within the skew window makes the delta negative,
		// which migration 000025's CHECK (sla_paused_seconds >= 0) rejects —
		// failing whichever door is leaving Pending (UpdateStatus,
		// reply-reopen, resolve, close) with a 500 until the skew elapses.
		// See #223.
		if delta := now.Sub(*t.PendingSince); delta > 0 {
			t.SLAPausedSeconds += int64(delta / time.Second)
		}
		t.PendingSince = nil
	}
}

// resolutionInstant is the instant a resolution should be recorded against
// for SLA purposes: the ticket's own ResolvedAt when it already has one
// (applyStatusTimestamps' closedID case never sets or clears it, so it holds
// whatever it held when the ticket entered — or last sat in — Resolved), and
// now only when the ticket has genuinely never been resolved. See #227.
func resolutionInstant(t Ticket, now time.Time) time.Time {
	if t.ResolvedAt != nil {
		return *t.ResolvedAt
	}
	return now
}

// UpdateStatus changes the ticket status after verifying the actor has
// permission to make that transition.
func (s *Service) UpdateStatus(ctx context.Context, ticketID, newStatusID uuid.UUID, actor Actor) (Ticket, error) {
	newStatus, err := s.statusFor(ctx, newStatusID, actor)
	if err != nil {
		return Ticket{}, err
	}
	if err := s.gateResolve(ctx, ticketID, newStatus.ID); err != nil {
		return Ticket{}, err
	}

	var t Ticket
	if err := s.atomic.InTx(ctx, func(st Store, au audit.Store, ch *notification.Changes) error {
		var err error
		t, err = s.updateStatusInTx(ctx, st, au, ch, ticketID, newStatus, actor)
		return err
	}); err != nil {
		return Ticket{}, err
	}

	return t, nil
}

// statusFor reads the status a change is to move a ticket into and checks that
// the actor's role may move tickets there. The role check does not depend on
// the row, so it stays outside the transaction and refuses without taking a
// lock.
func (s *Service) statusFor(ctx context.Context, newStatusID uuid.UUID, actor Actor) (Status, error) {
	newStatus, err := s.getStatusByID(ctx, newStatusID)
	if err != nil {
		return Status{}, err
	}
	if err := CanTransitionStatus(newStatus, actor.Role); err != nil {
		return Status{}, fmt.Errorf("status transition not allowed: %w", err)
	}
	return newStatus, nil
}

// gateResolve asks the resolve gate about a person's move of a ticket out of an
// open status into Resolved or Closed, and about nothing else (#603): not a move
// between open statuses, not Resolved to Closed (the ticket was resolved), not a
// reopen, and not a ticket sent the status it holds. It is called before the
// transaction, as the creation check is before a ticket is made, so a refusal
// writes and announces nothing; a value cleared between the check and the move
// lets one ticket through, which is accepted.
//
// Close, AutoClose and ResolveAsDuplicate do not call it: the scheduler has no
// actor and authorisation belongs to the caller of Close (CLAUDE.md), and a
// duplicate's work lives on the other ticket. CloseAs, an administrator's close,
// calls it and then Close. The role rule comes first at every
// call site, so a requester is refused as ever and never told which field it is.
func (s *Service) gateResolve(ctx context.Context, ticketID, newStatusID uuid.UUID) error {
	if s.resolveGate == nil || (newStatusID != s.sys.resolvedID && newStatusID != s.sys.closedID) {
		return nil
	}
	t, err := s.store.GetByID(ctx, ticketID)
	if err != nil {
		return err
	}
	if s.isFinished(t.StatusID) {
		return nil
	}
	return s.resolveGate(ctx, t)
}

// updateStatusInTx is UpdateStatus's body for a caller that already has a
// transaction. It returns the ticket as written.
//
// resolved_at and closed_at are maintained here as well as in
// Resolve/Close, because this is a second door into the same three
// states and it used to set StatusID alone.
//
// A ticket moved to Resolved this way had a NULL resolved_at, and
// lifecycleAllowsReply reads that as "resolved but no timestamp — treat as
// permanently resolved", so the reporter was refused inside an open reopen
// window. It was also invisible to ListResolvedBefore and so would never
// auto-close. Moving OFF Resolved without clearing the timestamp is the
// mirror image: once the auto-close scheduler is wired, a ticket being
// actively worked would be closed underneath whoever was working it.
func (s *Service) updateStatusInTx(ctx context.Context, st Store, au audit.Store, ch *notification.Changes,
	ticketID uuid.UUID, newStatus Status, actor Actor) (Ticket, error) {
	newStatusID := newStatus.ID
	// Read under the lock: everything below is computed from this row, so
	// a concurrent writer that committed first is seen rather than
	// overwritten.
	t, err := st.GetByIDForUpdate(ctx, ticketID)
	if err != nil {
		return Ticket{}, err
	}
	now := time.Now()
	// The status it already has: nothing to write, and nothing to announce.
	if t.StatusID == newStatusID {
		return t, nil
	}
	// Closed is terminal by default (#349): nothing leaves it by a status
	// change unless closed_reopen_policy lets this role. Decided on the
	// locked row, so a close that committed first is seen, and the policy
	// is read now. Staff and admin otherwise get a new linked ticket
	// (CreateFollowUp).
	forcedPolicy := ""
	if t.StatusID == s.sys.closedID {
		p, err := s.forceReopenGate(ctx, actor)
		if err != nil {
			return Ticket{}, err
		}
		forcedPolicy = p
	}
	// A retired status takes no new tickets, whoever asks. Decided on the
	// locked row: a ticket sitting in an inactive status may be sent the
	// status it holds (above), and may leave.
	if !newStatus.Active {
		return Ticket{}, fmt.Errorf("status %q: %w", newStatus.Name, ErrStatusInactive)
	}
	oldStatusID := t.StatusID
	reopening := s.isReopen(oldStatusID, newStatusID)
	actions := []string{"status_changed"}
	if reopening {
		// The same entry the other two doors write, so the feed and the
		// audit view's action filter find every reopen by one name.
		actions = append(actions, "reopened")
	}
	if t, err = s.moveStatus(ctx, st, au, t, newStatus, actor, now, forcedPolicy, actions...); err != nil {
		return Ticket{}, err
	}

	// A status change is something the guest is told about, so it rotates
	// the link and the notification carries the replacement. Closing is
	// the exception: it stops rotating, and leaves the links the guest
	// holds alone (#349) — the ticket is an archive they may still read,
	// until the link expires. And it tells nobody, which is what Close()
	// does. There is no new link to send, and a mail with none fell back to
	// the account URL — the guest was sent "see where it stands" pointing at
	// /tickets/<uuid>, a page they have no account to open. The two doors into
	// Closed behave the same way.
	closing := newStatusID == s.sys.closedID
	if ev := s.statusEvent(t, oldStatusID, newStatus, actor, now); len(ev.Kinds) > 0 {
		ev.Recipient = guestNotifyTarget(t, closing)
		ev.GuestLink = !closing && hasGuestRecipient(t)
		if err := copiesOf(ctx, st, t, actor, &ev); err != nil {
			return Ticket{}, err
		}
		ch.Raise(ev)
	}

	if reopening {
		// After the status is raised, so the priority it may raise is the
		// ticket's last word.
		if t, err = s.finishReopenInTx(ctx, st, au, ch, t, actor, now); err != nil {
			return Ticket{}, err
		}
	}
	return t, nil
}

// isFinished reports whether a status is Resolved or Closed: the two states in
// which a ticket's priority is frozen (#443) and its classification cannot
// change.
func (s *Service) isFinished(statusID uuid.UUID) bool {
	return statusID == s.sys.closedID || statusID == s.sys.resolvedID
}

// ValidateOpenAfter is the closed-state check ChangePriority and a
// classification change make, without writing, for a caller that will apply
// other changes first. statusAfter is the status the same request moves the
// ticket to, or nil when it leaves the status alone. The change is refused
// (ErrClosed) when the ticket would end up Resolved or Closed: either the
// request moves it there, or it is already there and the request does not move
// it out. A move out of Closed that the reopen policy refuses is UpdateStatus's
// refusal to give; here it counts as moving out. ChangePriority and classifyInTx
// still check on the locked row, so this is the early answer, not the guarantee.
func (s *Service) ValidateOpenAfter(ctx context.Context, ticketID uuid.UUID, statusAfter *uuid.UUID) error {
	if statusAfter != nil {
		if s.isFinished(*statusAfter) {
			return ErrClosed
		}
		return nil
	}
	t, err := s.store.GetByID(ctx, ticketID)
	if err != nil {
		return err
	}
	if s.isFinished(t.StatusID) {
		return ErrClosed
	}
	return nil
}

// moveStatus writes a status change of t, whose row the caller has locked in st:
// the status and what follows from it (applyStatusTimestamps, and markReopened
// when actions holds "reopened"), the history row, and one audit entry for each of actions. forcedPolicy is the
// closed_reopen_policy that let the ticket out of Closed, or "" when it was not
// asked. Who may move the ticket, and what is announced, stay with the caller.
//
// Every door into Resolved or Closed comes through here, so this is where the
// SLA resolution is recorded, in the same transaction (#1163). Recording it
// only in Resolve once left a ticket resolved by PATCH or MCP with a NULL
// resolved_at, which the evaluator reads as a breach; a ticket closed without
// ever resolving needs it too (#220). RecordResolved keeps a resolution that is
// already there. resolutionInstant, not now: a re-resolve keeps the ticket's
// original resolved_at, and so must the record (#225, #227, #234).
func (s *Service) moveStatus(ctx context.Context, st Store, au audit.Store, t Ticket, target Status, actor Actor, now time.Time,
	forcedPolicy string, actions ...string) (Ticket, error) {
	before, oldStatusID := ticketMap(t), t.StatusID
	t.StatusID = target.ID
	t.UpdatedAt = now
	applyStatusTimestamps(&t, oldStatusID, target, s.sys, now)
	// The caller says whether this is a reopen, by the entry it asks for.
	if slices.Contains(actions, "reopened") {
		markReopened(&t, now)
	}
	if err := st.Update(ctx, t); err != nil {
		return Ticket{}, fmt.Errorf("moving ticket to status %q: %w", target.Name, err)
	}
	if err := st.CreateStatusHistoryEntry(ctx, statusHistoryEntry(t.ID, &oldStatusID, target.ID, actor)); err != nil {
		return Ticket{}, fmt.Errorf("recording the move to status %q: %w", target.Name, err)
	}
	for _, action := range actions {
		after := ticketMap(t)
		if forcedPolicy != "" {
			forcedAudit(after, forcedPolicy)
		}
		if err := au.Create(ctx, auditEntry(actor.UserID, "ticket", t.ID, action, before, after)); err != nil {
			return Ticket{}, fmt.Errorf("auditing %s: %w", action, err)
		}
	}
	if s.sla != nil && s.isFinished(t.StatusID) {
		if err := s.sla.RecordResolved(ctx, st, t, resolutionInstant(t, now)); err != nil {
			return Ticket{}, fmt.Errorf("recording SLA resolution: %w", err)
		}
	}
	return t, nil
}

// isReopen reports whether a status change takes a ticket out of Resolved or
// Closed to an open status (#464). Resolved to Closed, and Closed to Resolved,
// stay finished and are not reopens.
func (s *Service) isReopen(oldStatusID, newStatusID uuid.UUID) bool {
	return s.isFinished(oldStatusID) && !s.isFinished(newStatusID)
}

// markReopened counts a reopen on t, ahead of the write that saves the new
// status. The count is the whole memory of "first" (finishReopenInTx): it is
// never reset, so a later reopen flags the ticket again but is not bumped again.
//
// It also stamps the reopen as a restart point on the ticket: when it happened
// and the Pending total then. Call it after applyStatusTimestamps, so an
// interval the move just closed or opened is counted. The SLA clock resumes
// from here if a later priority change gives the ticket a record back after a
// reopen that started none (it landed on a priority with no policy).
func markReopened(t *Ticket, now time.Time) {
	t.ReopenCount++
	t.LastReopenedAt = &now
	t.PausedSecondsAtLastReopen = pausedSecondsAt(*t, now)
}

// finishReopenInTx is what every reopen does after its status write, inside the
// same transaction: raise the priority one level when this is the first reopen,
// and start the SLA over. The ticket's audit trail (reopened, priority_changed,
// sla_restarted) and the SLA rows commit with the status change or not at all.
//
// A later reopen passes the priority it already has: the clocks still start
// over (changePriorityInTx restarts them whatever the priority), and no
// priority_changed entry is written because nothing changed.
func (s *Service) finishReopenInTx(ctx context.Context, st Store, au audit.Store, ch *notification.Changes, t Ticket,
	actor Actor, now time.Time) (Ticket, error) {
	p := t.Priority
	if t.ReopenCount == 1 { // counted by markReopened just now
		p = p.Raised()
	}
	return s.changePriorityInTx(ctx, st, au, ch, t, p, PriorityChangeReopened, actor, now)
}

// checkResolutionNotes is what Resolve and ResolveAsDuplicate ask of the notes:
// storable text, no longer than a reply. field is the name the caller sent them
// under.
func checkResolutionNotes(field, notes string) error {
	if err := CheckFreeText(field, notes); err != nil {
		return err
	}
	if len(notes) > MaxReplyLength {
		return fmt.Errorf("%s must be at most %d bytes: %w", field, MaxReplyLength, ErrValidation)
	}
	return nil
}

// resolutionNotesMatch reports whether notes is exactly what a ticket already
// has recorded as its resolution notes. A nil stored value (a ticket moved to
// Resolved through a door other than Resolve/ResolveAsDuplicate — UpdateStatus
// never touches ResolutionNotes) never matches, so the first call through this
// door always writes, however coincidentally.
func resolutionNotesMatch(stored *string, notes string) bool {
	return stored != nil && *stored == notes
}

// resolveInTx is the transactional body of Resolve, extracted so ResolveAsDuplicate
// can reuse it. It transitions the ticket to Resolved, records resolution notes,
// and performs all the necessary updates in one transaction.
// Returns the updated ticket; what it did is raised into ch as one event.
//
// The call is a true no-op when the ticket was
// already Resolved AND notes (and, via sameTarget, whatever else the caller
// considers part of "what's already stored") match what is already recorded.
// A double-submit (e.g. a stale second browser tab) landing on an
// already-resolved ticket with the SAME notes must not re-run the resolve
// side effects — a second status-history row, a second audit entry, another
// guest-token rotation invalidating the link just emailed, and another
// EventTicketResolved dispatch. Checked under the same FOR UPDATE lock as
// the mutation itself, so two concurrent resolves cannot both pass it.
// Same pattern as close()'s alreadyClosed guard. See #209.
//
// Before #225's fix, this short-circuited on t.StatusID alone, so a
// LEGITIMATE re-resolve with genuinely different notes was silently dropped:
// 200 response, stale notes, no re-recorded resolution. Notes now have to
// match too, or this proceeds as a real re-resolve — updating
// ResolutionNotes and re-running the side effects — while still preserving
// the original resolved_at via applyStatusTimestamps' existing rule.
//
// sameTarget lets ResolveAsDuplicate fold its own "the link already points
// where this call asked" check into the same no-op decision: Resolve has no
// notion of a target and always passes true, so its no-op decision rests on
// notes alone. See #225's scope note on ResolveAsDuplicate.
func (s *Service) resolveInTx(ctx context.Context, st Store, au audit.Store, ch *notification.Changes, ticketID uuid.UUID, notes string, actor Actor, now time.Time, sameTarget bool) (Ticket, error) {
	t, err := st.GetByIDForUpdate(ctx, ticketID)
	if err != nil {
		return Ticket{}, err
	}
	// Resolving a Closed ticket is a door out of Closed, which is terminal
	// unless closed_reopen_policy lets this role (#349). Checked on the locked
	// row, before the no-op test: Closed is never "already resolved".
	forcedPolicy := ""
	if t.StatusID == s.sys.closedID {
		p, err := s.forceReopenGate(ctx, actor)
		if err != nil {
			return Ticket{}, err
		}
		forcedPolicy = p
	}
	if t.StatusID == s.sys.resolvedID && sameTarget && resolutionNotesMatch(t.ResolutionNotes, notes) {
		return t, nil
	}
	oldStatusID := t.StatusID
	t.ResolutionNotes = &notes
	if t, err = s.moveStatus(ctx, st, au, t, s.sys.resolved, actor, now, forcedPolicy, "resolved"); err != nil {
		return Ticket{}, err
	}
	// Rotate: the guest is told, and the link they are told with is the
	// one they need to reopen inside the window.
	ev := s.statusEvent(t, oldStatusID, s.sys.resolved, actor, now)
	if len(ev.Kinds) == 0 {
		// Resolving a ticket that is already Resolved, with new notes: not a
		// status move, but the Resolve button's resolution all the same.
		ev.Kinds = []notification.EventType{notification.EventTicketResolved}
	}
	ev.Recipient = guestRecipient(t)
	ev.GuestLink = hasGuestRecipient(t)
	if err := copiesOf(ctx, st, t, actor, &ev); err != nil {
		return Ticket{}, err
	}
	ch.Raise(ev)
	return t, nil
}

// Resolve transitions a ticket to Resolved and records resolution notes.
func (s *Service) Resolve(ctx context.Context, ticketID uuid.UUID, notes string, actor Actor) (Ticket, error) {
	if err := CanTransitionStatus(s.sys.resolved, actor.Role); err != nil {
		return Ticket{}, fmt.Errorf("cannot resolve ticket: %w", err)
	}
	if err := checkResolutionNotes("notes", notes); err != nil {
		return Ticket{}, err
	}
	if err := s.gateResolve(ctx, ticketID, s.sys.resolvedID); err != nil {
		return Ticket{}, err
	}
	var t Ticket
	now := time.Now()
	if err := s.atomic.InTx(ctx, func(st Store, au audit.Store, ch *notification.Changes) error {
		var err error
		// Resolve has no target of its own, so its no-op decision rests on
		// notes alone — sameTarget is unconditionally true.
		t, err = s.resolveInTx(ctx, st, au, ch, ticketID, notes, actor, now, true)
		return err
	}); err != nil {
		return Ticket{}, err
	}

	return t, nil
}

// Close transitions a ticket to Closed for handleCloseTicket, which has
// already checked capability.TicketClose. The auto-close scheduler does not
// call it: it calls AutoClose, which shares the same body (close).
//
// Neither consults CanTransitionStatus: the scheduler has no actor, and for
// Close the authorisation decision belongs to the caller. That is a recorded
// architecture decision, pinned by TestClose_BypassesTransitionRules.
//
// actor is used for attribution only (the status-history row and the audit
// entry), never for authorisation. AutoClose passes SystemActor;
// handleCloseTicket passes the user who pressed the button.
func (s *Service) Close(ctx context.Context, ticketID uuid.UUID, actor Actor) error {
	_, err := s.close(ctx, ticketID, actor, nil)
	return err
}

// CloseAs is a person's close: Close, after the resolve gate (#603). A ticket
// that is still open is not closed while a field required to resolve is empty,
// as a PATCH into Closed is not; one already Resolved or Closed is closed as
// Close does. It is for a caller with an actor (handleCloseTicket); the
// scheduler calls AutoClose, and Close itself stays ungated.
func (s *Service) CloseAs(ctx context.Context, ticketID uuid.UUID, actor Actor) error {
	if err := s.gateResolve(ctx, ticketID, s.sys.closedID); err != nil {
		return err
	}
	return s.Close(ctx, ticketID, actor)
}

// autoClosePage is how many candidates are read at a time. It bounds what is
// held in memory, not what is closed: AutoClose reads page after page until the
// candidates are used up.
const autoClosePage = 500

// AutoClose closes every ticket whose Resolved state has outlived the reopen
// window, attributed to SystemActor, however many there are. The candidates are
// read a page at a time, each page after the last row of the one before, so a
// ticket that cannot be closed (and so stays Resolved) is passed once and not
// listed again. Each ticket closes in a transaction of its own.
// Returns the number closed and the joined per-ticket errors; a failure on
// one ticket does not stop the others. A cancelled context ends the sweep at the
// next ticket.
func (s *Service) AutoClose(ctx context.Context, reopenWindowDays int) (int, error) {
	cutoff := time.Now().AddDate(0, 0, -reopenWindowDays)
	stillEligible := func(t Ticket) bool {
		return t.StatusID == s.sys.resolvedID && t.ResolvedAt != nil && t.ResolvedAt.Before(cutoff)
	}
	var closed int
	var errs []error
	var after ResolvedCursor
	for {
		candidates, err := s.store.ListResolvedBefore(ctx, cutoff, s.sys.resolvedID, after, autoClosePage)
		if err != nil {
			errs = append(errs, fmt.Errorf("listing tickets to auto-close: %w", err))
			return closed, errors.Join(errs...)
		}
		for _, c := range candidates {
			if err := ctx.Err(); err != nil {
				errs = append(errs, err)
				return closed, errors.Join(errs...)
			}
			n, err := s.close(ctx, c.ID, SystemActor, stillEligible)
			if err != nil {
				errs = append(errs, fmt.Errorf("auto-closing %s: %w", c.TrackingNumber, err))
				continue
			}
			closed += n
		}
		if len(candidates) < autoClosePage {
			return closed, errors.Join(errs...)
		}
		last := candidates[len(candidates)-1]
		after = ResolvedCursor{ResolvedAt: *last.ResolvedAt, ID: last.ID}
	}
}

// close is Close's body. eligible, when non-nil, is re-evaluated on the row
// read under FOR UPDATE; a ticket that no longer qualifies is left untouched:
// no write, no history row, no notification. Returns (0, error) if skipped
// or already closed, (1, error) if successfully closed.
func (s *Service) close(ctx context.Context, ticketID uuid.UUID, actor Actor, eligible func(Ticket) bool) (int, error) {
	var t Ticket
	var closed int
	now := time.Now()

	if err := s.atomic.InTx(ctx, func(st Store, au audit.Store, ch *notification.Changes) error {
		// Captured, so decided afresh on every attempt: a retry must not
		// inherit a verdict from an attempt that was rolled back.
		closed = 0
		var err error
		t, err = st.GetByIDForUpdate(ctx, ticketID)
		if err != nil {
			return err
		}
		if eligible != nil && !eligible(t) {
			// Listed as a candidate, then moved by someone else before the lock was
			// taken. The row that decided this is the row being written, so the
			// decision holds: no write, no dispatch.
			return nil
		}
		if t.StatusID == s.sys.closedID {
			// Already closed. Without this, re-closing appends a duplicate
			// Closed→Closed history row and re-fires the notification.
			// Checked under the lock so two concurrent closes cannot both
			// pass it.
			return nil
		}
		oldStatusID := t.StatusID
		if t, err = s.moveStatus(ctx, st, au, t, s.sys.closed, actor, now, "", "closed"); err != nil {
			return err
		}
		// No recipient: closing tells nobody, whichever door closed it.
		ch.Raise(s.statusEvent(t, oldStatusID, s.sys.closed, actor, now))
		// Neither rotate nor revoke (#349). A closed ticket accepts nothing
		// from its requester, but they may still READ it: the link they were
		// last sent keeps working until it expires (GuestTokenTTL), which is
		// what bounds how long an archive stays open to a bearer credential.
		// Revoking here is what made a guest unable to read the answer on a
		// ticket closed straight after it.
		closed = 1
		return nil
	}); err != nil {
		return 0, err
	}

	return closed, nil
}

// Reopen force-reopens a Closed ticket into targetStatusID. Staff and admin
// only, and only when closed_reopen_policy lets the actor's role: Closed is
// terminal by default (#349), a requester can never (ErrForbidden), and a
// refusal by the setting is a *ReopenRefusedError (an ErrClosed) that says why.
//
// Restored from before #349 with the policy in front of it and nothing else
// changed: the same target status, history row, reopen notification and
// guest link issued at send time, and the shared timestamp rule that carries
// the SLA pause forward. What is new is that the audit entry says it was
// forced and under which policy. The guest's links are not touched here —
// closing no longer revokes them — and the ticket is writable through them again
// as soon as it is not Closed.
func (s *Service) Reopen(ctx context.Context, ticketID uuid.UUID, targetStatusID uuid.UUID, actor Actor) (Ticket, error) {
	if !actor.staffSide() {
		return Ticket{}, ErrForbidden
	}
	t, err := s.store.GetByID(ctx, ticketID)
	if err != nil {
		return Ticket{}, err
	}
	if t.StatusID != s.sys.closedID {
		return Ticket{}, fmt.Errorf("%w: ticket is not closed", ErrNotClosed)
	}
	// Same guard as AddReply's auto-reopen: an unresolvable configured status
	// arrives as uuid.Nil and would otherwise fail the status_id foreign key
	// mid-transaction.
	if targetStatusID == uuid.Nil {
		return Ticket{}, fmt.Errorf("no valid reopen target status is configured: %w", ErrValidation)
	}
	target, err := s.getStatusByID(ctx, targetStatusID)
	if err != nil {
		return Ticket{}, err
	}

	var now time.Time // taken under the row lock, like ChangePriority's

	if err := s.atomic.InTx(ctx, func(st Store, au audit.Store, ch *notification.Changes) error {
		// Re-read under the lock. The check above answered the precondition on
		// an unlocked copy; this is the row actually being overwritten, and a
		// concurrent close or resolve may have landed in between.
		t, err = st.GetByIDForUpdate(ctx, ticketID)
		if err != nil {
			return err
		}
		now = time.Now()
		if t.StatusID != s.sys.closedID {
			return fmt.Errorf("%w: ticket is not closed", ErrNotClosed)
		}
		// The policy, read now that the row is locked: a setting flipped to
		// off since the request began is the one that applies.
		policy, err := s.forceReopenGate(ctx, actor)
		if err != nil {
			return err
		}
		if t, err = s.moveStatus(ctx, st, au, t, target, actor, now, policy, "reopened"); err != nil {
			return err
		}
		// The guest is told, with a link issued when the mail is sent.
		ev := s.statusEvent(t, s.sys.closedID, target, actor, now)
		ev.Recipient = guestRecipient(t)
		ev.GuestLink = hasGuestRecipient(t)
		if err := copiesOf(ctx, st, t, actor, &ev); err != nil {
			return err
		}
		ch.Raise(ev)
		// After the status is raised, so the priority it may raise is the
		// ticket's last word.
		if t, err = s.finishReopenInTx(ctx, st, au, ch, t, actor, now); err != nil {
			return err
		}
		return nil
	}); err != nil {
		return Ticket{}, err
	}

	return t, nil
}

// statusHistoryEntry builds the history row for a transition.
func statusHistoryEntry(ticketID uuid.UUID, fromStatusID *uuid.UUID, toStatusID uuid.UUID, actor Actor) StatusHistoryEntry {
	return StatusHistoryEntry{
		ID:              uuid.New(),
		TicketID:        ticketID,
		FromStatusID:    fromStatusID,
		ToStatusID:      toStatusID,
		ChangedByUserID: actor.UserID,
		CreatedAt:       time.Now(),
	}
}

// ListStatusHistory returns the status transition history for a ticket.
func (s *Service) ListStatusHistory(ctx context.Context, ticketID uuid.UUID) ([]StatusHistoryEntry, error) {
	return s.store.ListStatusHistory(ctx, ticketID)
}

// lockedStatus is the Status of a ticket's row for the lifecycle rule: the two
// names it reads, from the ids the service fixed at start-up. The lock is held
// while it is read, so it reads no table.
func (s *Service) lockedStatus(t Ticket) Status {
	st := Status{ID: t.StatusID}
	switch t.StatusID {
	case s.sys.closedID:
		st.Name = StatusNameClosed
	case s.sys.resolvedID:
		st.Name = StatusNameResolved
	}
	return st
}
