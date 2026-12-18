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
	authmw "github.com/publiciallc/go-help-desk/backend/internal/middleware"
)

// canViewTicket is the request-shaped form used by the HTTP handlers: it asks
// the viewer the request's group built. A route that built none has an Anonymous
// viewer, who sees nothing.
func (s *Server) canViewTicket(r *http.Request, t ticket.Ticket) (bool, error) {
	return ticket.CanView(t, authmw.GetViewer(r)), nil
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
