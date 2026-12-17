package server

import (
	"net/http"

	"github.com/google/uuid"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/capability"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	authmw "github.com/publiciallc/go-help-desk/backend/internal/middleware"
)

// PUT /api/v1/tickets/{id}/requester (#857): who a ticket is for. The body is
// either {reporter_user_id} or {reporter_email, guest_name, guest_phone}, the
// fields of create. The picker's rule is resolveRequester's, and the change is
// the domain's. Nobody is mailed, and the guest submission switch is not read:
// a change mails no link, so there is no dead link to prevent.
func (s *Server) handleChangeRequester(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ReporterUserID *uuid.UUID `json:"reporter_user_id"`
		ReporterEmail  *string    `json:"reporter_email"`
		GuestName      string     `json:"guest_name"`
		GuestPhone     string     `json:"guest_phone"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	if !s.requireUserIdentity(w, r) {
		return
	}
	v := authmw.GetViewer(r)
	if err := capability.Require(v, capability.TicketRequester); err != nil {
		handleError(w, err)
		return
	}
	switch {
	case body.ReporterUserID == nil && body.ReporterEmail == nil:
		Error(w, http.StatusBadRequest, "bad_request", "one of reporter_user_id and reporter_email is required")
		return
	case body.ReporterUserID != nil && body.ReporterEmail != nil:
		Error(w, http.StatusBadRequest, "bad_request", "only one of reporter_user_id and reporter_email may be given")
		return
	}
	a := authmw.GetActor(r)
	ctx := r.Context()
	// No self-exemption here: naming yourself is a requester like any other, so
	// a service account can never become the requester of a ticket.
	req, err := s.resolveRequester(ctx, a.UserID, body.ReporterUserID, body.ReporterEmail, body.GuestName, body.GuestPhone)
	if err != nil {
		writeDoorError(w, err)
		return
	}
	t, err := s.tickets.ChangeRequester(ctx, ticketIDFrom(r), req, ticket.Actor{UserID: &a.UserID, Role: a.Role})
	if err != nil {
		handleError(w, err)
		return
	}
	JSON(w, http.StatusOK, viewerJSON(v, t))
}
