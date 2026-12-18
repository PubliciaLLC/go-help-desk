package server

import (
	"errors"
	"net/http"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	authmw "github.com/publiciallc/go-help-desk/backend/internal/middleware"
)

// POST /api/v1/me/cc-link {token}
//
// A signed-in person who held a copy link before the account existed trades it
// for the ticket it opened (design §2.3, route 7). Session only, behind
// RequireMFA, so a restricted session is refused before this runs. Every
// mismatch is the one generic 404, whatever the reason: the link is unknown,
// live, another account's, or its ticket is out of reach. A staff or admin
// caller is 404 too, since a copy is an account of the requester side only.
// With copy recipients off, a signed-in caller is told so in words (403). In
// Off, or on a guest's ticket short of guest submission, the ticket is out of
// reach for the copy and the answer is the generic 404.
func (s *Server) handleMeCCLink(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	a := authmw.GetActor(r)
	sw, err := s.adminSvc.ReadGuestSwitches(ctx)
	if err != nil {
		handleError(w, err)
		return
	}
	if !sw.TicketCC {
		refuseCCsOff(w)
		return
	}
	var body struct {
		Token string `json:"token"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	// A copy is an account of the requester side only. A staff or admin
	// account never holds a link that opens a ticket here.
	if a.Role != user.RoleUser {
		refuseCCLink(w)
		return
	}
	t, err := s.tickets.CCLinkTicket(ctx, body.Token, a.UserID)
	if errors.Is(err, ticket.ErrCCLinkNotFound) {
		refuseCCLink(w)
		return
	}
	if err != nil {
		handleError(w, err)
		return
	}
	// The account answers the ticket only while it can still see it as a copy
	// (DESIGN, Ticket CC recipients): the rule every other door of a copy asks.
	if !ccLinkMayReach(true, sw.Position(), guestTicket(t)) {
		refuseCCLink(w)
		return
	}
	JSON(w, http.StatusOK, map[string]any{"ticket_id": t.ID})
}

// refuseCCLink is the one answer for a link that opens nothing. It is the same
// bytes as every other generic 404 of the copy routes.
func refuseCCLink(w http.ResponseWriter) {
	Error(w, http.StatusNotFound, "not_found", "not found")
}
