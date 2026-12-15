package server

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/notification"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/server/notify"
)

// The per-copy-row budgets of a copy's mail (S1). A copy's reply mails the
// requester and every other copy, and nothing else bounded that: a copy link
// could be looped, and each reply mailed every copy again. Both figures are
// conservative defaults, recorded in DESIGN §2.9 and the upgrade notes.
//
// ccMailPerHour is the most mails one copy row is sent in an hour for a change
// a copy made (its own replies). ccStaffMailPerHour is the same for every other
// change: staff's, and the requester's. The two are separate budgets, so one
// copy's replies cannot spend the hour staff's mail to that copy is sent from
// (R2). A mail over its budget is settled unsent, and the change is still stored.
//
// ccReplyPerHour is the most replies one copy row's link may make in an hour.
// A reply over it is refused with the rate-limit answer and is not stored.
const (
	ccMailPerHour      = 10
	ccStaffMailPerHour = 10
	ccReplyPerHour     = 20

	// guestReplyPerHour is the most replies one guest's own link may make on a
	// ticket in an hour (the guest's own-link budget, guestReplyLimiter).
	guestReplyPerHour = 20

	// requesterReplyPerHour is the most replies a ticket's signed-in requester
	// may make on it in an hour, over REST and MCP together (#558,
	// requesterReplyLimiter). Staff and copies are not charged it.
	requesterReplyPerHour = 20
)

// PrepareCCMail is the send-time step for a copy's mail (#696), run by the email
// channel just before it sends, as PrepareGuestLink is for a guest's. It reads
// what is true now: the copy row, the switch, the position and the ticket's
// kind (for every copy, linked or email-only), the account for a linked one, and the requester's address for the
// dedupe. It makes the copy's own link when the copy has none of its account's.
// ok is false when nobody is to be mailed; that is settled, not retried.
func (s *Server) PrepareCCMail(ctx context.Context, ev notification.Event) (notification.Event, bool, error) {
	var ccID uuid.UUID
	switch {
	case len(ev.CCMail) > 0:
		ccID = ev.CCMail[0]
	case len(ev.CCAdded) > 0:
		ccID = ev.CCAdded[0]
	default:
		return ev, false, nil
	}
	// A switch that cannot be read is not "off": the mail is retried, not settled.
	sw, err := s.adminSvc.ReadGuestSwitches(ctx)
	if err != nil {
		return ev, false, fmt.Errorf("reading the copy switches: %w", err)
	}
	if !sw.TicketCC {
		return ev, false, nil
	}
	t, err := s.tickets.GetByID(ctx, ev.TicketID)
	if errors.Is(err, ticket.ErrNotFound) {
		return ev, false, nil
	}
	if err != nil {
		return ev, false, fmt.Errorf("reading ticket for copy mail: %w", err)
	}
	rec, found, err := s.tickets.CopyRecord(ctx, ev.TicketID, ccID)
	if err != nil {
		return ev, false, fmt.Errorf("reading copy for mail: %w", err)
	}
	if !found {
		return ev, false, nil
	}
	var acct *user.User
	if rec.UserID.Valid {
		a, err := s.users.GetByID(ctx, rec.UserID.UUID)
		switch {
		case errors.Is(err, user.ErrNotFound):
		case err != nil:
			return ev, false, fmt.Errorf("reading copy's account: %w", err)
		default:
			acct = &a
		}
	}
	// The addresses already mailed about this change: the requester's, and each
	// staff member's the change mails (staff mail wins, design §3.4). A staff
	// account is read now, as its address is what its mail goes to.
	requester, err := s.requesterAddress(ctx, t)
	if err != nil {
		return ev, false, err
	}
	taken := []string{requester}
	for _, id := range ev.CCStaff {
		a, err := s.users.GetByID(ctx, id)
		switch {
		case errors.Is(err, user.ErrNotFound):
			continue
		case err != nil:
			return ev, false, fmt.Errorf("reading staff address for copy mail: %w", err)
		}
		taken = append(taken, a.Email)
	}
	// Every copy, linked or email-only, follows the position (DESIGN: in Off no
	// copy mail is queued and queued mail is dropped at send).
	reaches := ccLinkMayReach(true, sw.Position(), guestTicket(t))
	m, mail := ticket.DecideCopyMail(rec, acct, reaches, taken...)
	if !mail {
		return ev, false, nil
	}
	// Charged once per queued row, so a retry of a row that was charged is not
	// charged again. The budget is the copy's own when a copy made the change,
	// and the staff budget otherwise. An over-budget row is settled unsent (not
	// retried): ErrCCBudgetSpent says why.
	limiter := s.ccStaffMailLimiter
	if ev.CCFromCopy {
		limiter = s.ccMailLimiter
	}
	allowed, err := allowOncePerRow(ctx, limiter, ccID.String())
	if err != nil {
		return ev, false, err
	}
	if !allowed {
		return ev, false, notify.ErrCCBudgetSpent
	}
	if m.Own {
		sent, ok, err := s.tickets.IssueCCLink(ctx, ev, ccID)
		if err != nil || !ok {
			return ev, false, err
		}
		ev = sent
	} else {
		ev.Recipient = m.Email
		ev.TrackingNumber = string(t.TrackingNumber)
	}
	ev.CCReadOnly = m.ReadOnly
	// The notice names who added the copy: the requester, or the help desk (S5).
	ev.CCAddedByRequester = ticket.CCAddedBy(rec.AddedBy) == ticket.AddedByRequester
	return ev, true, nil
}

// requesterAddress is the address the requester's mail goes to, or "" when there
// is none: a guest's own address, or the reporter account's current one.
func (s *Server) requesterAddress(ctx context.Context, t ticket.Ticket) (string, error) {
	if t.GuestEmail != nil {
		return *t.GuestEmail, nil
	}
	if t.ReporterUserID == nil {
		return "", nil
	}
	a, err := s.users.GetByID(ctx, *t.ReporterUserID)
	if errors.Is(err, user.ErrNotFound) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("reading requester's account: %w", err)
	}
	return a.Email, nil
}
