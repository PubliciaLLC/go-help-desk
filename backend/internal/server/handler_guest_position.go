package server

import (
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

// guestOwnLinkMayReach is the gate of a route that only the guest's own link
// may use (follow-up, and until WP-21 the writes too): the link is the guest's,
// and guest submission is on.
func (s *Server) guestOwnLinkMayReach(r *http.Request) bool {
	return ownGuestLink(r) && s.adminSvc.GuestSubmissionEnabled(r.Context())
}

// guestUploadsMayReach is the gate of an upload through a guest-token link
// (design §2.4 step 2, GuestUploadsFor). The link must reach the ticket, as it
// does for a read. The guest's own link also needs guest_attachments_enabled
// and guest submission (through guestLinkMayReach). A copy's link needs only
// ticket_cc_attachments_enabled, and the position that admits its link (S8).
func (s *Server) guestUploadsMayReach(r *http.Request, t ticket.Ticket) bool {
	ctx := r.Context()
	if ownGuestLink(r) {
		return s.adminSvc.GuestUploadsSwitch(ctx) && s.guestLinkMayReach(r, t)
	}
	return s.adminSvc.TicketCCAttachmentsEnabled(ctx) && s.guestLinkMayReach(r, t)
}

// guestLinkMayReach is the gate of a read on the ticket a guest-token request
// reached. The guest's link reads in guest submission. A CC's link reads by the
// position rule for the kind of ticket it is on.
func (s *Server) guestLinkMayReach(r *http.Request, t ticket.Ticket) bool {
	ctx := r.Context()
	if ownGuestLink(r) {
		return s.adminSvc.GuestSubmissionEnabled(ctx)
	}
	return ccLinkMayReach(s.adminSvc.TicketCCEnabled(ctx), s.adminSvc.GuestPosition(ctx), guestTicket(t))
}
