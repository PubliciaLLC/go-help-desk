package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"

	"github.com/google/uuid"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/notification"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/viewer"
	authmw "github.com/publiciallc/go-help-desk/backend/internal/middleware"
)

// staffScopeFor is a staff member's scope as the actor has it, for the one
// caller that has no request viewer to read it from (handleListTickets'
// assignee_group_id check, which moves onto the viewer with the list door). It
// is loadScope for a staff actor and nothing for anybody else; the caller asks
// only when enforcement is on.
func (s *Server) staffScopeFor(ctx context.Context, a *authmw.Actor) (ticket.StaffScope, error) {
	if a == nil || a.Role != user.RoleStaff {
		return ticket.StaffScope{}, nil
	}
	return s.loadScope(ctx, a.UserID, true)
}

// viewerOf is the viewer for an actor that is not necessarily this request's:
// the request's own when the context carries one built for this account (so a
// loop over a hundred tickets does not read the settings a hundred times), else
// a fresh build. A nil actor is nobody.
func (s *Server) viewerOf(ctx context.Context, a *authmw.Actor) (viewer.Viewer, error) {
	if a == nil {
		return s.buildViewer(ctx, nil)
	}
	if v, ok := authmw.ViewerFrom(ctx); ok && v.UserID == a.UserID &&
		v.Kind == viewer.KindOfRole(a.Role, a.MFAPassed && !a.MustChangePassword) {
		return v, nil
	}
	return s.buildViewer(ctx, a)
}

// CanViewTicket reports whether an actor may see a ticket.
//
// Exported and context-shaped rather than request-shaped so the MCP server can
// use the same function. Two surfaces deciding ticket visibility independently
// is what produced GHSA-2x4f-j4jv-m2cm; there is one rule, ticket.CanView, and
// this asks it of the actor's viewer.
//
// A query that can apply the rule itself does, and is held equal to this by a
// test rather than by sharing code: TicketVisibility says which mode to apply,
// and the audit view's SQL is checked against this function in
// handler_admin_audit_scope_test.go.
func (s *Server) CanViewTicket(ctx context.Context, a *authmw.Actor, t ticket.Ticket) (bool, error) {
	v, err := s.viewerOf(ctx, a)
	if err != nil {
		return false, err
	}
	return ticket.CanView(t, v), nil
}

// canViewTicket is the request-shaped form used by the HTTP handlers: it asks
// the viewer the request's group built. A route that built none has an Anonymous
// viewer, who sees nothing.
func (s *Server) canViewTicket(r *http.Request, t ticket.Ticket) (bool, error) {
	return ticket.CanView(t, authmw.GetViewer(r)), nil
}

// TicketVisibility resolves an actor's authority into the mode a listing
// applies. Paired with CanViewTicket: that answers "may this actor see this
// ticket", this answers "which tickets may a query return". They must agree,
// which is why both are ticket package functions of the same viewer. No actor,
// and a role nobody recognises, get the narrowest mode.
func (s *Server) TicketVisibility(ctx context.Context, a *authmw.Actor) (ticket.Visibility, error) {
	v, err := s.viewerOf(ctx, a)
	if err != nil {
		return ticket.VisibilityReporter, err
	}
	return ticket.TicketVisibility(v), nil
}

// AvailableQueueAllowed reports whether the actor may open the Available queue
// (scope=unassigned): administrators always, staff while available_queue_roles
// lists staff, nobody else. A nil actor is refused. It is the one answer REST
// and /me give (#676).
func (s *Server) AvailableQueueAllowed(ctx context.Context, a *authmw.Actor) bool {
	if a == nil {
		return false
	}
	return s.adminSvc.AvailableQueueAllowed(ctx, string(a.Role))
}

// StillEntitled is the send-time check on staff email (#441): whether u should
// still hear about the ticket now, however long ago the mail was queued. It
// implements notify.StaffAccess.
//
// Why the mail was queued says what has to still be true. Somebody mailed as
// the assignee must still be it; somebody mailed as a group member must still
// be in the group the ticket is assigned to; a follower (PR-D of #464) must
// still be able to see the ticket under the same rule every other surface uses
// (ticket.CanView, #391), which is the one that changes when scope enforcement
// is switched on or a group changes.
//
// A ticket that no longer exists answers false with no error: nothing to say.
func (s *Server) StillEntitled(ctx context.Context, u user.User, ticketID uuid.UUID, reason notification.StaffSwitch) (bool, error) {
	t, err := s.tickets.GetByID(ctx, ticketID)
	if err != nil {
		if errors.Is(err, ticket.ErrNotFound) {
			return false, nil
		}
		return false, err
	}
	switch reason {
	case notification.SwitchAssigned, notification.SwitchActivity:
		return t.AssigneeUserID != nil && *t.AssigneeUserID == u.ID, nil
	case notification.SwitchGroup:
		if t.AssigneeGroupID == nil {
			return false, nil
		}
		members, err := s.groups.ListMembers(ctx, *t.AssigneeGroupID)
		if err != nil {
			return false, fmt.Errorf("listing group members: %w", err)
		}
		return slices.Contains(members, u.ID), nil
	case notification.SwitchFollow:
		// Unfollowing after the mail was queued stops it: the row must still be
		// there.
		ids, err := s.tickets.ListMailableFollowerIDs(ctx, ticketID)
		if err != nil {
			return false, fmt.Errorf("listing followers: %w", err)
		}
		if !slices.Contains(ids, u.ID) {
			return false, nil
		}
		v, err := s.viewerForUser(ctx, u)
		if err != nil {
			return false, err
		}
		return ticket.CanView(t, v), nil
	}
	return false, nil
}
