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
// the domain's. With notify_new_requester (#1124) the new requester is mailed
// the tracking number and a link, when email is on and, for a guest, guest
// submission is on too (a guest's link answers 404 while it is off). When the
// mail cannot be sent the change still happens, and the answer warns.
func (s *Server) handleChangeRequester(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ReporterUserID     *uuid.UUID `json:"reporter_user_id"`
		ReporterEmail      *string    `json:"reporter_email"`
		GuestName          string     `json:"guest_name"`
		GuestPhone         string     `json:"guest_phone"`
		NotifyNewRequester bool       `json:"notify_new_requester"`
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
	var notify bool
	if body.NotifyNewRequester {
		on, err := s.emailOn(ctx)
		if err != nil {
			handleError(w, err)
			return
		}
		notify = on
	}
	if notify && req.GuestEmail != nil {
		sw, err := s.adminSvc.ReadGuestSwitches(ctx)
		if err != nil {
			handleError(w, err)
			return
		}
		notify = sw.Submission
	}
	t, err := s.tickets.ChangeRequester(ctx, ticketIDFrom(r), req, ticket.Actor{UserID: &a.UserID, Role: a.Role}, notify)
	if err != nil {
		handleError(w, err)
		return
	}
	var ws []ticket.Warning
	if body.NotifyNewRequester && !notify {
		ws = []ticket.Warning{{Field: "notify_new_requester", Reason: warnNotifyNotSent}}
	}
	JSON(w, http.StatusOK, ticket.CreatedTicket{Ticket: viewerJSON(v, t), Warnings: ws})
}
