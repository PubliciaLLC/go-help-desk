package ticket

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/notification"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// AuditActionRequesterChanged is the audit action of a change of requester. Its
// fields are ids and a fixed vocabulary (requester_kind), never an address or a
// name.
const AuditActionRequesterChanged = "requester_changed"

// Requester is who a ticket is for (#857): an account (UserID) or a guest
// (GuestEmail, with GuestName required and GuestPhone optional). Exactly one of
// UserID and GuestEmail is set.
type Requester struct {
	UserID     *uuid.UUID
	GuestEmail *string // lower case, as user.ValidateEmail returns it
	GuestName  string
	GuestPhone string
}

// requesterOf reads who a ticket is for from its four requester columns.
func requesterOf(t Ticket) Requester {
	return Requester{UserID: t.ReporterUserID, GuestEmail: t.GuestEmail, GuestName: t.GuestName, GuestPhone: t.GuestPhone}
}

// validate is ErrValidation unless exactly one of the two shapes is given. A
// guest's address is normalised here, so the stored address is the one
// user.ValidateEmail accepts, whoever called. Name and phone are free text: a
// NUL is refused, as it is at create.
func (r Requester) validate() (Requester, error) {
	switch {
	case r.UserID != nil && r.GuestEmail != nil:
		return Requester{}, fmt.Errorf("%w: a requester is an account or a guest, not both", ErrValidation)
	case r.UserID != nil:
		return Requester{UserID: r.UserID}, nil
	case r.GuestEmail == nil:
		return Requester{}, fmt.Errorf("%w: a requester is an account or a guest", ErrValidation)
	}
	email, err := user.ValidateEmail(*r.GuestEmail)
	if err != nil {
		return Requester{}, fmt.Errorf("guest email: %s: %w", err, ErrValidation)
	}
	name := strings.TrimSpace(r.GuestName)
	if name == "" {
		return Requester{}, fmt.Errorf("%w: guest_name is required with a guest address", ErrValidation)
	}
	if err := CheckFreeText("guest_name", name); err != nil {
		return Requester{}, err
	}
	phone := strings.TrimSpace(r.GuestPhone)
	if err := CheckFreeText("guest_phone", phone); err != nil {
		return Requester{}, err
	}
	return Requester{GuestEmail: &email, GuestName: name, GuestPhone: phone}, nil
}

// same reports whether two requesters are the same person for a change: the
// same account, or the same address with the same name and phone. Only the
// address's case is ignored, as the stored address is lower case already.
func (r Requester) same(o Requester) bool {
	if r.UserID != nil || o.UserID != nil {
		return r.UserID != nil && o.UserID != nil && *r.UserID == *o.UserID
	}
	return r.GuestEmail != nil && o.GuestEmail != nil &&
		strings.EqualFold(*r.GuestEmail, *o.GuestEmail) &&
		r.GuestName == o.GuestName && r.GuestPhone == o.GuestPhone
}

// kind is "account" or "guest": the audit's vocabulary for a requester. Never
// an address or a name.
func (r Requester) kind() string {
	if r.UserID != nil {
		return "account"
	}
	return "guest"
}

// ChangeRequester replaces who a ticket is for (#857). Staff and administrators
// only: anyone else gets ErrForbidden, decided here so that a later caller
// cannot forget it. Any status: it changes no status, writes no status
// timestamp (updated_at is set) and reopens nothing. One transaction holds the
// row, the guest links revoked for an address that is no longer the requester's,
// the removal of a copy that is now the requester, and their audit entries. When
// notify is set and there is a new person to tell (not the same person, not the
// actor), it also queues one ticket.requester_changed event, which the worker
// makes into the new requester's mail. A change to the same requester writes
// nothing.
//
// The domain does not resolve an address to an account. A typed address that
// belongs to an account must reach here as that account's id: the REST helper
// resolveRequester does that in PR2, and the rule "an address that belongs to an
// account moves the ticket to that account" is enforced there, not here.
//
// The caller supplies the actor, with its role and its reach to the ticket. The
// domain checks only the role: a zero-value Actor counts as staff-side, by the
// codebase convention (staffSide), so a caller must pass the real actor, and
// the route must have checked that the actor can see the ticket.
func (s *Service) ChangeRequester(ctx context.Context, ticketID uuid.UUID, to Requester, actor Actor, notify bool) (Ticket, error) {
	if !actor.staffSide() {
		return Ticket{}, ErrForbidden
	}
	to, err := to.validate()
	if err != nil {
		return Ticket{}, err
	}
	var out Ticket
	if err := s.atomic.InTx(ctx, func(st Store, au audit.Store, ch *notification.Changes) error {
		var err error
		out, err = s.changeRequesterInTx(ctx, st, au, ch, ticketID, to, actor, notify)
		return err
	}); err != nil {
		return Ticket{}, err
	}
	return out, nil
}

func (s *Service) changeRequesterInTx(ctx context.Context, st Store, au audit.Store, ch *notification.Changes,
	ticketID uuid.UUID, to Requester, actor Actor, notify bool) (Ticket, error) {
	now := time.Now()
	t, err := st.GetByIDForUpdate(ctx, ticketID)
	if err != nil {
		return Ticket{}, err
	}
	from := requesterOf(t)
	if from.same(to) {
		return t, nil
	}
	if to.UserID != nil {
		ok, err := st.IsRequesterUser(ctx, *to.UserID)
		if err != nil {
			return Ticket{}, fmt.Errorf("checking the new requester: %w", err)
		}
		if !ok {
			return Ticket{}, fmt.Errorf("%w: reporter_user_id is not an account a ticket can be filed for", ErrValidation)
		}
	}
	if err := st.UpdateRequester(ctx, t.ID, to, now); err != nil {
		return Ticket{}, fmt.Errorf("changing the requester: %w", err)
	}
	t.ReporterUserID, t.GuestEmail = to.UserID, to.GuestEmail
	t.GuestName, t.GuestPhone = to.GuestName, to.GuestPhone
	t.UpdatedAt = now

	// The same address with a new name or phone is the same person.
	samePerson := from.GuestEmail != nil && to.GuestEmail != nil && strings.EqualFold(*from.GuestEmail, *to.GuestEmail)

	// A guest's links are for one address. Once the ticket is for another, the
	// old address's links must stop working, whatever the status. A name or
	// phone change for the same address keeps them.
	if from.GuestEmail != nil && !samePerson {
		if err := st.DeleteGuestTokensForTicket(ctx, t.ID, time.Time{}); err != nil {
			return Ticket{}, fmt.Errorf("revoking the old requester's links: %w", err)
		}
	}

	// Nobody is mailed about their own action.
	self := to.UserID != nil && actor.UserID != nil && *to.UserID == *actor.UserID
	var recipient string
	if notify && !samePerson && !self {
		if recipient, err = s.requesterAddressFor(ctx, to); err != nil {
			return Ticket{}, err
		}
	}

	before := map[string]any{"reporter_user_id": idString(from.UserID), "requester_kind": from.kind()}
	after := map[string]any{"reporter_user_id": idString(to.UserID), "requester_kind": to.kind(), "notified": recipient != ""}
	if err := au.Create(ctx, auditEntry(actor.UserID, "ticket", t.ID, AuditActionRequesterChanged, before, after)); err != nil {
		return Ticket{}, fmt.Errorf("auditing requester change: %w", err)
	}
	if err := s.dropCopiesOfRequester(ctx, st, au, t, to, actor); err != nil {
		return Ticket{}, err
	}
	if recipient != "" {
		// The mail is made from this event when the worker takes it. The guest
		// link is minted then, never here: the raw token is not stored.
		ev := raiseOn(t, actor, now)
		ev.Kinds = []notification.EventType{notification.EventTicketRequesterChanged}
		ev.Recipient, ev.GuestLink = recipient, hasGuestRecipient(t)
		ch.Raise(ev)
	}
	return t, nil
}

// dropCopiesOfRequester removes the copy rows that are now the requester: the
// row of the new account, and any row at the new requester's address. Each
// removal is audited after the change's own entry. No opt-out is recorded.
func (s *Service) dropCopiesOfRequester(ctx context.Context, st Store, au audit.Store, t Ticket, to Requester, actor Actor) error {
	rows, err := st.ListCCs(ctx, t.ID)
	if err != nil {
		return fmt.Errorf("listing copies: %w", err)
	}
	if len(rows) == 0 {
		return nil
	}
	address, err := s.requesterAddressFor(ctx, to)
	if err != nil {
		return err
	}
	for _, row := range rows {
		if !isCopyOfRequester(row, to, address) {
			continue
		}
		ok, err := st.DeleteCC(ctx, t.ID, row.ID)
		if err != nil {
			return fmt.Errorf("removing a copy that is now the requester: %w", err)
		}
		if !ok {
			// Already gone: a concurrent merge removed this copy, which is the
			// outcome wanted. No entry is written for a row this change did not
			// delete.
			continue
		}
		// RemoveCC records the row's holder and outside-scope flag when it can
		// read them; this dedupe records the row alone, so a linked row's entry
		// can carry fewer fields than RemoveCC's for the same row.
		if err := s.auditCC(ctx, au, t, actor, AuditActionCCRemoved,
			ccAuditFields(row, nil, false), map[string]any{"cc_removed_by": "staff"}); err != nil {
			return err
		}
	}
	return nil
}

// requesterAddressFor is the address a copy row would carry for the new
// requester: the guest address, or the account's own address. "" when the
// account has none to find (it was deleted), in which case only its id matches.
func (s *Service) requesterAddressFor(ctx context.Context, to Requester) (string, error) {
	if to.GuestEmail != nil {
		return *to.GuestEmail, nil
	}
	if s.userEmail == nil {
		return "", nil
	}
	email, err := s.userEmail(ctx, *to.UserID)
	if errors.Is(err, user.ErrNotFound) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("reading the new requester's address: %w", err)
	}
	return email, nil
}

// isCopyOfRequester is whether a copy row is the new requester: the same
// account, or the same address (case ignored).
func isCopyOfRequester(row CCRecord, to Requester, address string) bool {
	if to.UserID != nil && row.UserID.Valid && row.UserID.UUID == *to.UserID {
		return true
	}
	return address != "" && strings.EqualFold(row.Email, address)
}
