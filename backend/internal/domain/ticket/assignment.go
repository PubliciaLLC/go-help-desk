package ticket

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/notification"
)

// checkAssignable is the assignment's own refusal: the user must be somebody
// a ticket can be given to, and the group must exist and be active. An
// archived group is refused as a new pick unless it is current, the group the
// ticket holds (nil when there is none, as at create). Assign asks it on the
// locked row, where it is the guarantee; ValidateAssignment asks it ahead of
// the first write, where it is the early answer.
func checkAssignable(ctx context.Context, st Store, current, assigneeUserID, assigneeGroupID *uuid.UUID) error {
	if assigneeUserID != nil {
		ok, err := st.IsAssignableUser(ctx, *assigneeUserID)
		if err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("%w: that account cannot be given a ticket — it may be deleted, disabled, or not staff", ErrValidation)
		}
	}
	if assigneeGroupID != nil && !sameGroup(current, assigneeGroupID) {
		ok, err := st.IsAssignableGroup(ctx, *assigneeGroupID)
		if err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("%w: that group cannot be given a ticket: it does not exist or is archived", ErrValidation)
		}
	}
	return nil
}

// sameGroup reports whether group is the group a ticket already holds. Sending
// that group back is not a new pick, so an archived one is kept ("Assign to me").
func sameGroup(current, group *uuid.UUID) bool {
	return current != nil && group != nil && *current == *group
}

// ValidateAssignment runs the checks Assign makes on its assignee and group,
// without writing. A caller that applies other changes in the same request
// (the PATCH handler) calls it first, so a refused assignment leaves the whole
// request unapplied (#468). Assign still checks on the locked row, so this is
// the early answer, not the guarantee: an account disabled between the two is
// refused by Assign, after anything saved before it.
func (s *Service) ValidateAssignment(ctx context.Context, ticketID uuid.UUID, assigneeUserID, assigneeGroupID *uuid.UUID) error {
	cur, err := s.store.GetByID(ctx, ticketID)
	if err != nil {
		return err
	}
	return checkAssignable(ctx, s.store, cur.AssigneeGroupID, assigneeUserID, assigneeGroupID)
}

// Assign sets the assignee user and/or group on a ticket.
func (s *Service) Assign(ctx context.Context, ticketID uuid.UUID, assigneeUserID, assigneeGroupID *uuid.UUID, actor Actor) (Ticket, error) {
	var t Ticket

	if err := s.atomic.InTx(ctx, func(st Store, au audit.Store, ch *notification.Changes) error {
		var err error
		t, err = s.assignInTx(ctx, st, au, ch, ticketID, assigneeUserID, assigneeGroupID, actor)
		return err
	}); err != nil {
		return Ticket{}, err
	}
	return t, nil
}

// assignInTx is Assign's body for a caller that already has a transaction.
func (s *Service) assignInTx(ctx context.Context, st Store, au audit.Store, ch *notification.Changes,
	ticketID uuid.UUID, assigneeUserID, assigneeGroupID *uuid.UUID, actor Actor) (Ticket, error) {
	now := time.Now()
	t, err := st.GetByIDForUpdate(ctx, ticketID)
	if err != nil {
		return Ticket{}, err
	}
	// Checked here, inside the transaction that writes it, because the
	// caller is not the only caller.
	//
	// The REST handler checked the assignee and MCP did not, so
	// assign_ticket put tickets on deleted accounts and on reporting
	// users — and a ticket assigned to a deleted account is invisible:
	// it renders with no assignee anyone can resolve and it is missing
	// from the unassigned queue, because the column is not null. The
	// auto-assign list has the same problem, since nothing removes
	// somebody from it when they leave.
	//
	// A check the caller makes is a check every future caller has to
	// remember to make. This one is where the write is.
	if err := checkAssignable(ctx, st, t.AssigneeGroupID, assigneeUserID, assigneeGroupID); err != nil {
		return Ticket{}, err
	}
	// A person named alone (the picker sends no group) keeps the group the
	// ticket holds when that group is archived: nothing was picked, and an
	// archived group is only ever left by an explicit change to another group.
	// An active group is still cleared, as it always was.
	if assigneeUserID != nil && assigneeGroupID == nil && t.AssigneeGroupID != nil {
		active, err := st.IsAssignableGroup(ctx, *t.AssigneeGroupID)
		if err != nil {
			return Ticket{}, err
		}
		if !active {
			assigneeGroupID = t.AssigneeGroupID
		}
	}

	before := assigneeMap(t)
	previous, previousGroup := t.AssigneeUserID, t.AssigneeGroupID
	t.AssigneeUserID = assigneeUserID
	t.AssigneeGroupID = assigneeGroupID
	t.UpdatedAt = now

	if err := st.Update(ctx, t); err != nil {
		return Ticket{}, fmt.Errorf("assigning ticket: %w", err)
	}
	// "unassigned" when the new assignee is nobody, "assigned" otherwise
	// — mirroring how UnassignForUser already distinguishes the two.
	// Writing "assigned" unconditionally here made PATCH
	// {clear_assignee: true} indistinguishable in the feed from an
	// actual assignment. See #326.
	action := "assigned"
	if assigneeUserID == nil && assigneeGroupID == nil {
		action = "unassigned"
	}
	if err := au.Create(ctx, auditEntry(actor.UserID, "ticket", t.ID, action, before, assigneeMap(t))); err != nil {
		return Ticket{}, fmt.Errorf("auditing assignment: %w", err)
	}
	// Reassigned away from somebody: their follow goes with the
	// assignment (#441), written after the assignment's own entry so the
	// feed reads the reassignment first. The same person again changes
	// nothing.
	if previous != nil && (assigneeUserID == nil || *assigneeUserID != *previous) {
		if err := dropAssigneeFollow(ctx, st, au, ch, t, *previous, actor.UserID, assigneeUserID); err != nil {
			return Ticket{}, err
		}
	}

	// Nothing moved (same user and group, or a clear on an unassigned ticket):
	// nothing is announced, as for a same-status or same-priority change. The
	// audit entry above is still written, as a same-status move writes its own.
	changes := append(optIDChange("assignee_user_id", previous, assigneeUserID),
		optIDChange("assignee_group_id", previousGroup, assigneeGroupID)...)
	if len(changes) == 0 {
		return t, nil
	}
	ev := raiseOn(t, actor, now)
	ev.Kinds = []notification.EventType{notification.EventTicketAssigned}
	ev.Changes = changes
	ch.Raise(ev)
	return t, nil
}

// assigneeMap is ticketMap with who the ticket is assigned to, for the entries
// about an assignment.
func assigneeMap(t Ticket) map[string]any {
	m := ticketMap(t)
	m["assignee_user_id"], m["assignee_group_id"] = idString(t.AssigneeUserID), idString(t.AssigneeGroupID)
	return m
}

// UnassignForUser returns a departing user's open tickets to the queue, and
// reports how many moved.
//
// Deleting a user is a soft delete, so the assignee column kept pointing at a
// row that no longer appears in the user list: the ticket rendered as
// "Unassigned" because the lookup found nobody, was absent from the
// unassigned queue because the column was not null, and was in nobody's
// "assigned to me". It sat between the two lists with nothing to prompt
// anyone to pick it up.
//
// Open tickets only. A resolved or closed one assigned to somebody who has
// left is history, and history should record who actually handled it.
func (s *Service) UnassignForUser(ctx context.Context, actorID, userID uuid.UUID) (int, error) {
	var moved int
	// In one transaction with the audit entries, like every other assignment
	// change. Assign records who moved a ticket and what it looked like
	// before; this moved N tickets and recorded nothing, so the trail for a
	// ticket read "created, assigned to Ann" and then showed no assignee with
	// no row explaining it. An audit entry written apart from the change it
	// describes is not an audit trail, and one that is missing entirely is
	// worse.
	//
	// Each ticket is announced to webhooks as ticket.assigned, cleared, with the
	// deleting administrator as the actor (#630, D41; one event per ticket, #506).
	// Staff mail is suppressed: a mail per ticket to the people of its group and
	// its followers, "assigned to you" about a ticket nobody assigned to them,
	// is a burst about nothing.
	err := s.atomic.InTx(ctx, func(st Store, au audit.Store, ch *notification.Changes) error {
		ids, err := st.UnassignForUser(ctx, userID)
		if err != nil {
			return err
		}
		for _, id := range ids {
			before := map[string]any{"assignee_user_id": userID.String()}
			after := map[string]any{"assignee_user_id": nil}
			if err := au.Create(ctx, auditEntry(&actorID, "ticket", id, "unassigned", before, after)); err != nil {
				return fmt.Errorf("auditing unassignment: %w", err)
			}
			t, err := st.GetByID(ctx, id)
			if err != nil {
				return fmt.Errorf("reading unassigned ticket: %w", err)
			}
			if err := dropAssigneeFollow(ctx, st, au, ch, t, userID, &actorID, nil); err != nil {
				return err
			}
			raiseUnassigned(ch, t, &actorID, notification.IDChange("assignee_user_id", &userID, nil))
		}
		moved = len(ids)
		return nil
	})
	return moved, err
}

// raiseUnassigned announces a ticket the bulk unassignment took off a user:
// ticket.assigned with the field cleared, webhooks only (#630, D41).
// t is the ticket after the unassignment.
func raiseUnassigned(ch *notification.Changes, t Ticket, actorID *uuid.UUID, change notification.Change) {
	ev := raiseOn(t, Actor{UserID: actorID}, time.Now())
	ev.Kinds = []notification.EventType{notification.EventTicketAssigned}
	ev.Changes = []notification.Change{change}
	ev.SuppressStaffMail = true
	ch.Raise(ev)
}
