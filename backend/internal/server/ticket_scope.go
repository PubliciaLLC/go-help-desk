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

// staffScopeFor resolves the groups an actor belongs to and the Category/Type
// pairs those groups cover.
//
// Two lookups per request. That is acceptable because it only runs when scope
// enforcement is switched on, and only for staff — admins short-circuit and
// reporting users are handled by the existing reporter check.
func (s *Server) staffScopeFor(ctx context.Context, a *authmw.Actor) (ticket.StaffScope, error) {
	if a == nil || a.Role != user.RoleStaff {
		return ticket.StaffScope{}, nil
	}

	groups, err := s.groups.ListGroupsForUser(ctx, a.UserID)
	if err != nil {
		return ticket.StaffScope{}, fmt.Errorf("listing groups for user: %w", err)
	}

	scope := ticket.StaffScope{GroupIDs: make([]uuid.UUID, 0, len(groups))}
	for _, g := range groups {
		scope.GroupIDs = append(scope.GroupIDs, g.ID)
		rules, err := s.groups.ListScopes(ctx, g.ID)
		if err != nil {
			return ticket.StaffScope{}, fmt.Errorf("listing scopes for group %s: %w", g.ID, err)
		}
		for _, sc := range rules {
			scope.Scopes = append(scope.Scopes, ticket.ScopeRule{
				CategoryID: sc.CategoryID,
				TypeID:     sc.TypeID,
			})
		}
	}
	return scope, nil
}

// canViewTicket reports whether the request's actor may see this ticket.
//
// When scope enforcement is off — the default, and how every release before
// this behaved — staff see everything and only the reporting-user restriction
// applies. That check lives here rather than at each call site so the two
// cannot drift apart, which is the mistake that left MCP unscoped while the
// REST API was not.
// CanViewTicket reports whether an actor may see a ticket.
//
// Exported and context-shaped rather than request-shaped so the MCP server can
// use the same function. Two surfaces deciding ticket visibility independently
// is what produced GHSA-2x4f-j4jv-m2cm; there is one rule and this is it.
//
// A query that can apply the rule itself does, and is held equal to this by a
// test rather than by sharing code: TicketVisibility says which mode to apply,
// and the audit view's SQL is checked against this function in
// handler_admin_audit_scope_test.go.
func (s *Server) CanViewTicket(ctx context.Context, a *authmw.Actor, t ticket.Ticket) (bool, error) {
	if a == nil {
		return false, nil
	}

	if !s.adminSvc.TicketScopeEnforced(ctx) {
		// Legacy behaviour: admins and staff see everything, users see their own.
		if a.Role == user.RoleUser {
			return t.ReporterUserID != nil && *t.ReporterUserID == a.UserID, nil
		}
		return true, nil
	}

	scope, err := s.staffScopeFor(ctx, a)
	if err != nil {
		return false, err
	}
	// Compile-keeping until the request viewer replaces this method (WP-A2).
	scope.Enforced = true
	v := viewer.Viewer{Kind: viewer.KindOfRole(a.Role, true), UserID: a.UserID, Scope: scope}
	return ticket.CanView(t, v), nil
}

// canViewTicket is the request-shaped wrapper used by the HTTP handlers.
func (s *Server) canViewTicket(r *http.Request, t ticket.Ticket) (bool, error) {
	return s.CanViewTicket(r.Context(), authmw.GetActor(r), t)
}

// TicketVisibility resolves an actor's authority into the mode a listing
// applies. Paired with CanViewTicket: that answers "may this actor see this
// ticket", this answers "which tickets may a query return". They must agree,
// which is why they live together.
func (s *Server) TicketVisibility(ctx context.Context, a *authmw.Actor) (ticket.Visibility, error) {
	if a == nil {
		// No actor, no tickets. Handlers reject this earlier; returning the
		// narrowest mode means a missed check still fails closed.
		return ticket.VisibilityReporter, nil
	}
	if a.Role == user.RoleUser {
		return ticket.VisibilityReporter, nil
	}
	if a.Role == user.RoleAdmin || !s.adminSvc.TicketScopeEnforced(ctx) {
		// Legacy behaviour when enforcement is off: staff see everything.
		return ticket.VisibilityAll, nil
	}
	return ticket.VisibilityScoped, nil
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
// (CanViewTicket, #391), which is the one that changes when scope enforcement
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
		return s.CanViewTicket(ctx, &authmw.Actor{UserID: u.ID, Role: u.Role}, t)
	}
	return false, nil
}
