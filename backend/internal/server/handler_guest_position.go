package server

import (
	"errors"
	"net/http"

	"github.com/google/uuid"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	authmw "github.com/publiciallc/go-help-desk/backend/internal/middleware"
)

// Who may use a guest-token route is decided here, by three things: the
// principal (the guest's own link, or a CC's link), the guest position, and the
// kind of ticket (submitted by a guest, or by an account). The seven gate sites
// of handler_guest.go call these, and nothing else reads the switches for a
// guest route (WP-10, M10).
//
// Public routes that take no token (the form and its fields) are decided by the
// position alone, in their handlers: there is no principal to decide by.

// ccLinkMayReach is the position rule for a CC's own link on a ticket. The
// switch that turns copy recipients off ends every CC link. A guest's ticket
// needs guest submission, because a copy must not outlive the original (§2.2);
// an account's ticket needs copy recipients only or guest submission.
func ccLinkMayReach(ccOn bool, pos admin.GuestPosition, guestTicket bool) bool {
	if !ccOn || pos == admin.GuestPositionOff {
		return false
	}
	if guestTicket {
		return pos == admin.GuestPositionSubmission
	}
	return true
}

// guestTicket says whether a ticket was submitted by a guest, rather than
// opened by an account. Only a guest ticket carries a guest address.
func guestTicket(t ticket.Ticket) bool {
	return t.GuestEmail != nil
}

// ownGuestLink reports whether the request carries the guest's own link, as
// opposed to a CC's. Routes that only the guest may use check this first.
func ownGuestLink(r *http.Request) bool {
	return authmw.GetViewer(r).GuestCCID == uuid.Nil
}

// guestLinkMayReach is the gate of a read on the ticket a guest-token request
// reached. The guest's link reads in guest submission. A CC's link reads by the
// position rule for the kind of ticket it is on. own is the request carrying the
// guest's own link, as opposed to a CC's.
func guestLinkMayReach(own bool, sw admin.GuestSwitches, t ticket.Ticket) bool {
	if own {
		return sw.Submission
	}
	return ccLinkMayReach(sw.TicketCC, sw.Position(), guestTicket(t))
}

// guestUploadsMayReach is the gate of an upload through a guest-token link
// (design §2.4 step 2, GuestUploadsFor). The link must reach the ticket, as it
// does for a read. The guest's own link also needs guest_attachments_enabled
// and guest submission (through guestLinkMayReach). A copy's link needs only
// ticket_cc_attachments_enabled, and the position that admits its link (S8).
func guestUploadsMayReach(own bool, sw admin.GuestSwitches, t ticket.Ticket) bool {
	if own {
		return sw.GuestUploads && guestLinkMayReach(own, sw, t)
	}
	return sw.CCUploads && guestLinkMayReach(own, sw, t)
}

// guestCCsMayReach is the gate of a copy route a guest's link reaches: copy
// recipients are on, and the link reaches the ticket (the guest position and
// the kind of ticket, as for every guest read).
func guestCCsMayReach(own bool, sw admin.GuestSwitches, t ticket.Ticket) bool {
	return sw.TicketCC && guestLinkMayReach(own, sw, t)
}

// admitGuest is the ticket a guest-token request reached, once gate admits it.
// It returns false when it has answered: the generic 404 for every "no" (no
// ticket, or a gate that says no), and a logged 500 for a fault (the ticket or
// the switches could not be read). The switches are read here, once, for every
// guest-token route.
func (s *Server) admitGuest(w http.ResponseWriter, r *http.Request,
	gate func(own bool, sw admin.GuestSwitches, t ticket.Ticket) bool) (ticket.Ticket, bool) {
	t, err := s.guestTicketFromRequest(r)
	if errors.Is(err, ticket.ErrNotFound) {
		guestNotFound(w)
		return ticket.Ticket{}, false
	}
	if err != nil {
		handleError(w, err)
		return ticket.Ticket{}, false
	}
	sw, err := s.adminSvc.ReadGuestSwitches(r.Context())
	if err != nil {
		handleError(w, err)
		return ticket.Ticket{}, false
	}
	if !gate(ownGuestLink(r), sw, t) {
		guestNotFound(w)
		return ticket.Ticket{}, false
	}
	return t, true
}
