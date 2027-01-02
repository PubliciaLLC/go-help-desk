package ticket

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/capability"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/notification"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/viewer"
)

// Patch is the set of changes one PATCH of a ticket makes. A nil field is
// left alone.
type Patch struct {
	StatusID *uuid.UUID
	// Assign gives the ticket to somebody; Assignment{} (both nil) clears it.
	Assign   *Assignment
	CTI      *Classification
	Priority *Priority
}

// Classification is a ticket's category, type and item.
type Classification struct {
	CategoryID uuid.UUID
	TypeID     *uuid.UUID
	ItemID     *uuid.UUID
}

// ValidatePatch is every refusal a PATCH can give before anything in it is
// saved, so a refused request leaves the whole request unapplied (#421, #468).
// It is the early answer: each step checks again on the locked row.
//
// Authorisation comes first and covers every part of the request, so what a
// refusal says depends on who asks and not on what was sent: a requester who
// sends an invalid priority is refused as a requester, not told the value is
// wrong. Each part is asked of the capability table (ticket.priority,
// ticket.reclassify, ticket.assign), in the order the handler asked them. The
// status part is not asked here: a status change is judged by the status
// transition rule when it is applied.
//
// Then the request is validated, in the order the handler always did:
//
//  1. a priority that is not one (400);
//  2. a classification that does not hold together, or is archived (400), and
//     one on a ticket that is Resolved or Closed, or that the same request
//     leaves so (409 ErrClosed);
//  3. a priority on a ticket that is Resolved or Closed, or that the same
//     request leaves so (409 ErrClosed);
//  4. an assignee that a ticket cannot be given to, or a group that is not
//     there (400). One text for every account that cannot be assigned
//     (ValidateAssignment), however it came to be unassignable.
func (s *Service) ValidatePatch(ctx context.Context, v viewer.Viewer, id uuid.UUID, p Patch) error {
	if p.Priority != nil {
		if err := capability.Require(v, capability.TicketPriority); err != nil {
			return err
		}
	}
	if p.CTI != nil {
		if err := capability.Require(v, capability.TicketReclassify); err != nil {
			return err
		}
	}
	if p.Assign != nil {
		if err := capability.Require(v, capability.TicketAssign); err != nil {
			return err
		}
	}

	if p.Priority != nil && !p.Priority.Valid() {
		return refusedInput("priority must be one of critical, high, medium, low")
	}
	if p.CTI != nil {
		if p.CTI.CategoryID == uuid.Nil {
			return refusedInput("category_id is required with type_id or item_id")
		}
		if err := s.ValidateCTI(ctx, id, p.CTI.CategoryID, p.CTI.TypeID, p.CTI.ItemID); err != nil {
			return err
		}
	}
	// Priority and classification only change on an open ticket, asked here so a
	// status or assignment in the same request is not saved first.
	if p.CTI != nil || p.Priority != nil {
		if err := s.ValidateOpenAfter(ctx, id, p.StatusID); err != nil {
			return err
		}
	}
	if p.Assign != nil {
		if err := s.ValidateAssignment(ctx, id, p.Assign.UserID, p.Assign.GroupID); err != nil {
			return err
		}
	}
	return nil
}

// Update applies a PATCH in ONE transaction (#506): the status, the
// assignment, the classification and the priority, in that order, each by the
// same step that changes it alone. They commit together or not at all, and
// announce one event for the ticket, however many of them there are. The
// Validate* checks a caller makes up front stay the early answer; every step
// still checks on the locked row, as it does alone.
//
// The priority is last so that a category changed in the same request is the
// one its SLA policy is matched against.
func (s *Service) Update(ctx context.Context, ticketID uuid.UUID, p Patch, actor Actor) (Ticket, error) {
	var newStatus Status
	if p.StatusID != nil {
		var err error
		if newStatus, err = s.statusFor(ctx, *p.StatusID, actor); err != nil {
			return Ticket{}, err
		}
		if err = s.gateResolve(ctx, ticketID, newStatus.ID); err != nil {
			return Ticket{}, err
		}
	}
	if p.CTI != nil {
		if err := s.ValidateCTI(ctx, ticketID, p.CTI.CategoryID, p.CTI.TypeID, p.CTI.ItemID); err != nil {
			return Ticket{}, err
		}
	}

	var (
		statusTicket Ticket
		statusAt     time.Time
	)
	if err := s.atomic.InTx(ctx, func(st Store, au audit.Store, ch *notification.Changes) error {
		var err error
		if p.StatusID != nil {
			if statusTicket, statusAt, err = s.updateStatusInTx(ctx, st, au, ch, ticketID, newStatus, actor); err != nil {
				return err
			}
		}
		if p.Assign != nil {
			if _, err = s.assignInTx(ctx, st, au, ch, ticketID, p.Assign.UserID, p.Assign.GroupID, actor); err != nil {
				return err
			}
		}
		if p.CTI != nil {
			if _, err = s.classifyInTx(ctx, st, au, ch, ticketID, *p.CTI, actor); err != nil {
				return err
			}
		}
		if p.Priority != nil {
			if _, err = s.changePriorityLocked(ctx, st, au, ch, ticketID, *p.Priority, actor); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return Ticket{}, err
	}

	if p.StatusID != nil {
		s.recordResolvedAfterStatus(ctx, statusTicket, statusAt)
	}
	return s.store.GetByID(ctx, ticketID)
}

// ChangePriority sets a ticket's priority and re-matches its SLA policy for the
// new priority (#443). Staff and admin only: anyone else gets ErrForbidden,
// decided here so that a caller added later cannot forget it. Whether the
// caller may see the ticket at all is the route's question.
//
// A Resolved or Closed ticket is refused outright, priority included
// (ErrClosed, the same 409 every other write to a closed ticket gets): a
// finished ticket's priority is part of what its SLA was measured against.
// Checked on the locked row.
//
// A staff change never restarts an SLA clock; see planSLARematch. Everything
// happens in one transaction: the priority, the SLA rows and the audit entry
// commit together or not at all. See changePriorityInTx.
func (s *Service) ChangePriority(ctx context.Context, ticketID uuid.UUID, p Priority, actor Actor) (Ticket, error) {
	var out Ticket

	if err := s.atomic.InTx(ctx, func(st Store, au audit.Store, ch *notification.Changes) error {
		var err error
		out, err = s.changePriorityLocked(ctx, st, au, ch, ticketID, p, actor)
		return err
	}); err != nil {
		return Ticket{}, err
	}
	return out, nil
}

// changePriorityLocked is ChangePriority's body for a caller that already has a
// transaction: Update runs it as the last step of a PATCH.
func (s *Service) changePriorityLocked(ctx context.Context, st Store, au audit.Store, ch *notification.Changes,
	ticketID uuid.UUID, p Priority, actor Actor) (Ticket, error) {
	t, err := st.GetByIDForUpdate(ctx, ticketID)
	if err != nil {
		return Ticket{}, err
	}
	// Taken under the row lock, not before it: a change that waited behind
	// another one must not stamp the record it supersedes with a time from
	// before that record existed. superseded_at orders a ticket's history.
	now := time.Now()
	if err := CanChangePriority(actor.Role); err != nil {
		return Ticket{}, err
	}
	if s.isFinished(t.StatusID) {
		return Ticket{}, ErrClosed
	}
	return s.changePriorityInTx(ctx, st, au, ch, t, p, PriorityChangeManual, actor, now)
}

// changePriorityInTx is ChangePriority's body for a caller that already holds
// the ticket's row lock in its own transaction and has written its own changes
// to t. It checks no role and no status: the caller decided this change is
// allowed, and for a reopen has just moved the ticket out of Closed in this
// same transaction. Unexported because ChangePriority and the reopen paths
// (finishReopenInTx, from addReply, UpdateStatus and Reopen) are its only callers.
//
// reason decides what the change does to the SLA:
//
//   - PriorityChangeManual (ChangePriority): the same priority is a no-op, with
//     no write, no audit entry and no re-match. Otherwise the policy is
//     re-matched and the clock is kept (planSLARematch).
//   - PriorityChangeReopened (a reopen, by any door): the clocks always start
//     over from now (planSLARestart), even when the priority does not change,
//     which is the case for a ticket already at the highest priority and for
//     every reopen after the first. The caller makes one call whatever the
//     priority (finishReopenInTx): the raised priority on the first reopen, the
//     current one after.
//     With the SLA switched off no record is created or superseded.
func (s *Service) changePriorityInTx(ctx context.Context, st Store, au audit.Store, ch *notification.Changes, t Ticket,
	p Priority, reason PriorityChangeReason, actor Actor, now time.Time) (Ticket, error) {
	if !p.Valid() {
		return Ticket{}, fmt.Errorf("%w: priority must be one of critical, high, medium, low", ErrValidation)
	}
	reopen := reason == PriorityChangeReopened
	changed := p != t.Priority
	if !changed && !reopen {
		return t, nil
	}

	before := ticketMap(t)
	oldPriority := t.Priority
	if changed {
		t.Priority = p
		t.UpdatedAt = now
		if err := st.Update(ctx, t); err != nil {
			return Ticket{}, fmt.Errorf("changing priority: %w", err)
		}
	}

	cur, outcome, start, err := s.rematchSLA(ctx, st, t, reopen, now)
	if err != nil {
		return Ticket{}, err
	}

	if changed {
		if cur != nil {
			before["sla_policy_id"] = cur.PolicyID
			before["sla_record_id"] = cur.ID
		}
		after := ticketMap(t)
		after["priority_change_reason"] = reason
		after["sla_outcome"] = outcome
		if start != nil {
			after["sla_policy_id"] = start.PolicyID
			after["sla_record_id"] = start.ID
		}
		if err := au.Create(ctx, auditEntry(actor.UserID, "ticket", t.ID, "priority_changed", before, after)); err != nil {
			return Ticket{}, fmt.Errorf("auditing priority change: %w", err)
		}
		// A priority change announced nothing before #506. Only a change that
		// moved the priority does: a reopen that restarts the clocks at the same
		// priority has nothing to say about it.
		ev := raiseOn(t, actor, now)
		ev.Kinds = []notification.EventType{notification.EventTicketPriorityChanged}
		ev.Changes = []notification.Change{notification.ValueChange("priority", string(oldPriority), string(p))}
		ch.Raise(ev)
	}

	// A reopen that replaced a clock says so in an entry of its own, so the
	// audit view's action filter finds the moments a clock started again, and so
	// a restart at an unchanged priority is not silent. Only when a record was
	// superseded (Erik, 2026-10-15): a reopen that starts a first clock on a
	// ticket with none replaced nothing, and a priority with no policy still
	// supersedes the old record (and starts none). With the SLA off nothing was
	// superseded either.
	if reopen && (outcome == SLARestarted || outcome == SLARemoved) {
		prev := map[string]any{"sla_record_id": cur.ID, "sla_policy_id": cur.PolicyID}
		next := map[string]any{"previous_sla_record_id": cur.ID}
		if start != nil {
			next["sla_record_id"] = start.ID
			next["sla_policy_id"] = start.PolicyID
		}
		if err := au.Create(ctx, auditEntry(actor.UserID, "ticket", t.ID, "sla_restarted", prev, next)); err != nil {
			return Ticket{}, fmt.Errorf("auditing SLA restart: %w", err)
		}
	}
	return t, nil
}

// rematchSLA matches the ticket's SLA policy again, on its priority and category
// as t now has them, and writes what that decides: the old record superseded
// and the new one started. It is the SLA half of a priority change, of a reopen
// (restart: both clocks start over) and of a reclassification, all inside the
// caller's transaction and under the ticket's row lock. It returns the record it
// found current (nil if none), the outcome, and the record it started (nil if
// none) so the caller can say what happened in its audit entry.
//
// reopen picks the restart plan; otherwise the clock is kept (planSLARematch).
// With SLA tracking off nothing is read into a decision and nothing is written.
func (s *Service) rematchSLA(ctx context.Context, st Store, t Ticket, reopen bool, now time.Time) (*SLARecordState, SLAOutcome, *SLARecordStart, error) {
	cur, err := st.CurrentSLARecordForUpdate(ctx, t.ID)
	if err != nil {
		return nil, "", nil, fmt.Errorf("reading SLA record: %w", err)
	}
	matched, err := st.MatchSLAPolicy(ctx, t.Priority, t.CategoryID)
	if err != nil {
		return nil, "", nil, fmt.Errorf("matching SLA policy: %w", err)
	}
	enabled := s.slaEnabled != nil && s.slaEnabled(ctx)
	plan := planSLARematch
	if reopen {
		plan = planSLARestart
	}
	outcome, start := plan(enabled, cur, matched, t, now)
	// A staff change that gives a record to a ticket that has none: the clock
	// resumes from the later of the ticket's last reopen and the newest
	// superseded record's start, with the pause base that goes with it and none
	// of the old record's facts. A restart is not lost to a trip through a
	// priority with no policy, whether the restart was a record or only a
	// reopen that landed on such a priority, and the time spent there still
	// counts. A ticket that never had a record and was never reopened keeps the
	// plan's NULL start, the ticket's creation.
	if outcome == SLAAttached && !reopen {
		prior, err := st.LatestSupersededSLARecord(ctx, t.ID)
		if err != nil {
			return nil, "", nil, fmt.Errorf("reading superseded SLA record: %w", err)
		}
		if prior != nil {
			start.StartedAt, start.PausedSecondsAtStart = prior.StartedAt, prior.PausedSecondsAtStart
		}
		// A NULL start is the ticket's creation, earlier than any reopen.
		if t.LastReopenedAt != nil && (start.StartedAt == nil || t.LastReopenedAt.After(*start.StartedAt)) {
			start.StartedAt, start.PausedSecondsAtStart = t.LastReopenedAt, t.PausedSecondsAtLastReopen
		}
	}

	// The old record first: a ticket has one current record at most.
	switch outcome {
	case SLARematched, SLARestarted, SLARemoved:
		if err := st.SupersedeSLARecord(ctx, cur.ID, now); err != nil {
			return nil, "", nil, fmt.Errorf("superseding SLA record: %w", err)
		}
	}
	if start != nil {
		if err := st.StartSLARecord(ctx, *start); err != nil {
			return nil, "", nil, fmt.Errorf("starting SLA record: %w", err)
		}
	}

	return cur, outcome, start, nil
}

// refuseArchivedPick is ErrValidation when a classification being picked
// includes an archived category, type or item. It is the one place the rule
// lives, so REST, MCP and the guest form all obey it, and it holds for every
// role: a retired node is out of circulation for staff and administrators too
// (#421).
//
// current is the ticket's existing classification when this is a reclassify,
// nil for a new ticket. A level that is unchanged is not a new pick and is not
// checked, so a ticket already sitting in an archived node keeps it through any
// edit that leaves that level alone.
func (s *Service) refuseArchivedPick(ctx context.Context, categoryID uuid.UUID, typeID, itemID *uuid.UUID, current *Ticket) error {
	var cat *uuid.UUID
	if current == nil || current.CategoryID != categoryID {
		cat = &categoryID
	}
	if current != nil {
		if sameID(typeID, current.TypeID) {
			typeID = nil
		}
		if sameID(itemID, current.ItemID) {
			itemID = nil
		}
	}
	level, err := s.store.ArchivedCTINode(ctx, cat, typeID, itemID)
	if err != nil {
		return err
	}
	if level != "" {
		return fmt.Errorf("%w: %s_id is not an active %s", ErrValidation, level, level)
	}
	return nil
}

// ArchivedLevel names the first archived level of a classification, highest
// first: "category", "type" or "item", or "" when none is archived. Unlike
// refuseArchivedPick it is a question and not a refusal, for the callers that
// ask about a form (a new ticket's fields, which an archived node offers a
// requester none of) rather than pick a classification: every level given is
// looked at, since the classification is being picked afresh.
func (s *Service) ArchivedLevel(ctx context.Context, categoryID uuid.UUID, typeID, itemID *uuid.UUID) (string, error) {
	level, err := s.store.ArchivedCTINode(ctx, &categoryID, typeID, itemID)
	if err != nil {
		return "", fmt.Errorf("checking the classification for an archived level: %w", err)
	}
	return level, nil
}

// UpdateCTI changes the category/type/item classification of a ticket.
// Only staff and admin may call this; enforcement is at the handler layer.
// Moving INTO an archived node is refused for them too (refuseArchivedPick).
//
// actor is who reclassified it, for the event (#506): a reclassification
// announced nothing before, and now raises ticket.classified.
func (s *Service) UpdateCTI(ctx context.Context, id, categoryID uuid.UUID, typeID, itemID *uuid.UUID, actor Actor) (Ticket, error) {
	c := Classification{CategoryID: categoryID, TypeID: typeID, ItemID: itemID}
	if err := s.ValidateCTI(ctx, id, categoryID, typeID, itemID); err != nil {
		return Ticket{}, err
	}
	var out Ticket
	if err := s.atomic.InTx(ctx, func(st Store, au audit.Store, ch *notification.Changes) error {
		var err error
		out, err = s.classifyInTx(ctx, st, au, ch, id, c, actor)
		return err
	}); err != nil {
		return Ticket{}, err
	}
	return out, nil
}

// classifyInTx is UpdateCTI's write for a caller that already has a
// transaction. A change is audited (`classified`) and re-matches the ticket's SLA
// policy, in the same transaction, so a reclassification and what it did to the
// SLA are in the trail together or not at all (1.3.0 audit D3, #468's gap).
//
// Classification only happens to an open ticket: a Resolved or Closed one
// refuses it (ErrClosed, the 409 every other write to a finished ticket gets),
// for every role, checked on the locked row. A request that reopens the ticket
// and reclassifies it in one transaction passes, since its status step ran
// first. This is also why no finished ticket's SLA is ever re-matched.
//
// The category is the only level a policy is matched on, so only a change of
// category can change the match. The re-match is the one a staff priority change
// makes (rematchSLA, planSLARematch): the clock keeps its start and a target
// already met stays met.
//
// A reclassification that changed nothing on an open ticket writes nothing and
// announces nothing.
func (s *Service) classifyInTx(ctx context.Context, st Store, au audit.Store, ch *notification.Changes,
	id uuid.UUID, c Classification, actor Actor) (Ticket, error) {
	t, err := st.GetByIDForUpdate(ctx, id)
	if err != nil {
		return Ticket{}, err
	}
	if s.isFinished(t.StatusID) {
		return Ticket{}, ErrClosed
	}
	now := time.Now()
	was := t
	t.CategoryID, t.TypeID, t.ItemID = c.CategoryID, c.TypeID, c.ItemID
	ev := raiseOn(t, actor, now)
	ev.Kinds = []notification.EventType{notification.EventTicketClassified}
	ev.Changes = append(append(
		[]notification.Change(nil),
		optIDChange("category_id", &was.CategoryID, &t.CategoryID)...),
		append(optIDChange("type_id", was.TypeID, t.TypeID), optIDChange("item_id", was.ItemID, t.ItemID)...)...)
	if len(ev.Changes) == 0 {
		return t, nil
	}
	if err := st.UpdateCTI(ctx, id, c.CategoryID, c.TypeID, c.ItemID); err != nil {
		return Ticket{}, fmt.Errorf("updating ticket CTI: %w", err)
	}

	before, after := classificationMap(was), classificationMap(t)
	if was.CategoryID != t.CategoryID {
		cur, outcome, start, err := s.rematchSLA(ctx, st, t, false, now)
		if err != nil {
			return Ticket{}, err
		}
		if cur != nil {
			before["sla_policy_id"] = cur.PolicyID
			before["sla_record_id"] = cur.ID
		}
		after["sla_outcome"] = outcome
		if start != nil {
			after["sla_policy_id"] = start.PolicyID
			after["sla_record_id"] = start.ID
		}
	}
	if err := au.Create(ctx, auditEntry(actor.UserID, "ticket", t.ID, "classified", before, after)); err != nil {
		return Ticket{}, fmt.Errorf("auditing reclassification: %w", err)
	}
	ch.Raise(ev)
	return t, nil
}

// classificationMap is ticketMap with the classification: the ids only, never a
// name, so nothing in it can carry ticket content.
func classificationMap(t Ticket) map[string]any {
	m := ticketMap(t)
	m["category_id"] = t.CategoryID
	m["type_id"], m["item_id"] = idOrNil(t.TypeID), idOrNil(t.ItemID)
	return m
}

// ValidateCTI runs every check UpdateCTI makes, without writing. A caller that
// applies other changes in the same request (the PATCH handler) calls it first,
// so a refused classification leaves the whole request unapplied rather than
// half done.
func (s *Service) ValidateCTI(ctx context.Context, id, categoryID uuid.UUID, typeID, itemID *uuid.UUID) error {
	// The same checks Create makes, because reclassifying is creating a
	// classification.
	//
	// They were on the create path only, so the pairing that path refuses was
	// one PATCH away: a category from one tree with an item from another
	// stored happily, and an item with no type at all. Group routing keys on
	// this triple, so a ticket could be routed on a pairing that does not
	// exist. An unknown id answered 500 from the foreign key rather than
	// saying which id was wrong.
	if ok, err := s.store.CategoryExists(ctx, categoryID); err != nil {
		return err
	} else if !ok {
		return fmt.Errorf("%w: category_id is not a category on this help desk", ErrValidation)
	}
	if ok, err := s.store.CTIIsCoherent(ctx, categoryID, typeID, itemID); err != nil {
		return err
	} else if !ok {
		return fmt.Errorf(
			"%w: type_id and item_id must belong to the category and to each other", ErrValidation)
	}
	current, err := s.store.GetByID(ctx, id)
	if err != nil {
		return err
	}
	return s.refuseArchivedPick(ctx, categoryID, typeID, itemID, &current)
}
