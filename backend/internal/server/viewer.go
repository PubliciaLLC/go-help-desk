package server

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/catalogue"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/viewer"
	authmw "github.com/publiciallc/go-help-desk/backend/internal/middleware"
)

// viewerSettings are the settings a viewer is made from, read together in one
// statement: the four #711's catalogue policy combines, the scope switch and the
// two copy-recipient switches (1.3.0), so access checks read no setting of
// their own per request.
var viewerSettings = []string{
	admin.KeyGuestSubmissionEnabled,
	admin.KeyGuestsShowTypes,
	admin.KeyGuestsShowItems,
	admin.KeyUsersShowItems,
	admin.KeyTicketScopeEnforced,
	admin.KeyGuestCCEnabled,
	admin.KeyTicketCCEnabled,
	admin.KeyTicketCCAttachmentsEnabled,
}

// buildViewer is who is asking, worked out once for the request: the kind of
// caller, what they may see of the catalogue, the scope their groups give them,
// the door they came through and the credential they proved themselves with.
// Every rule about what a caller may see or do reads it and re-derives nothing
// from a role string.
//
// A nil actor is Anonymous, the zero Viewer, and costs nothing: it sees the
// least. An error is a fault (settings or groups could not be read), never "the
// caller is somebody with less"; authmw.BuildViewer answers it 500.
func (s *Server) buildViewer(ctx context.Context, a *authmw.Actor) (viewer.Viewer, error) {
	if a == nil {
		return viewer.Viewer{}, nil
	}
	v := viewer.Viewer{
		Kind:    viewer.KindOfRole(a.Role, a.MFAPassed && !a.MustChangePassword),
		UserID:  a.UserID,
		Machine: a.Machine,
		Scopes:  a.Scopes,
		Via:     viewer.ViaWeb,
	}
	if a.Machine {
		v.Via = viewer.ViaAPI
	}
	v.Credential, v.CredentialID = authmw.CredentialOf(a)
	return s.finish(ctx, v)
}

// buildCatalogueViewer is buildViewer for the public catalogue, the one group
// that admits a caller with no credential (only while guest submission is on).
// There a nil actor is the guest form, and sees what a guest sees; it is the
// answer the catalogue has always given, where buildViewer's Anonymous would
// empty the guest form's type and item pickers. A caller with a credential is
// built exactly as buildViewer builds them.
func (s *Server) buildCatalogueViewer(ctx context.Context, a *authmw.Actor) (viewer.Viewer, error) {
	if a != nil {
		return s.buildViewer(ctx, a)
	}
	return s.finish(ctx, viewer.Viewer{Kind: viewer.Guest, Via: viewer.ViaGuest})
}

// viewerForUser is the viewer of somebody who is not the caller: a follower
// being added, a follower being mailed. The account's role and scope as they
// are now, and no credential or door, because nothing was presented.
func (s *Server) viewerForUser(ctx context.Context, u user.User) (viewer.Viewer, error) {
	return s.finish(ctx, viewer.Viewer{Kind: viewer.KindOfRole(u.Role, true), UserID: u.ID})
}

// finish sets what comes from the settings and from group membership: the
// catalogue levels, and for staff the scope. One statement for the settings, and
// one more for the scope only when the instance enforces it. A failure returns
// no viewer, so a caller that ignores the error holds the zero one (Anonymous),
// not a half-built one.
func (s *Server) finish(ctx context.Context, v viewer.Viewer) (viewer.Viewer, error) {
	snap, err := s.adminSvc.Snapshot(ctx, viewerSettings...)
	if err != nil {
		return viewer.Viewer{}, fmt.Errorf("building viewer: %w", err)
	}
	v.Levels = catalogue.VisibleLevels(ctx, snap, v.Who())
	v.TicketCCEnabled = snap.TicketCCEnabled(ctx)
	v.TicketCCAttachmentsEnabled = snap.TicketCCAttachmentsEnabled(ctx)
	if v.Kind != viewer.Staff {
		return v, nil
	}
	v.Scope, err = s.loadScope(ctx, v.UserID, snap.TicketScopeEnforced(ctx))
	if err != nil {
		return viewer.Viewer{}, fmt.Errorf("building viewer: %w", err)
	}
	return v, nil
}

// loadScope is what a staff member's groups grant them (DESIGN.md, "Groups &
// Scope"). With enforcement off it is the zero Scope and nothing is read: staff
// see everything, as every release before enforcement behaved.
func (s *Server) loadScope(ctx context.Context, userID uuid.UUID, enforced bool) (viewer.Scope, error) {
	if !enforced {
		return viewer.Scope{}, nil
	}
	groupIDs, rules, err := s.groups.StaffScope(ctx, userID)
	if err != nil {
		return viewer.Scope{}, fmt.Errorf("loading staff scope: %w", err)
	}
	scope := viewer.Scope{Enforced: true, GroupIDs: groupIDs}
	for _, r := range rules {
		scope.Scopes = append(scope.Scopes, viewer.ScopeRule{CategoryID: r.CategoryID, TypeID: r.TypeID})
	}
	return scope, nil
}

// guestLevels is what a guest sees of the catalogue now, for the viewer
// GuestAuth builds: the same settings read as every other viewer, in one
// statement, through the same rule.
func (s *Server) guestLevels(ctx context.Context) (catalogue.Levels, error) {
	snap, err := s.adminSvc.Snapshot(ctx, viewerSettings...)
	if err != nil {
		return catalogue.Levels{}, fmt.Errorf("reading guest levels: %w", err)
	}
	return catalogue.VisibleLevels(ctx, snap, catalogue.Guest), nil
}
