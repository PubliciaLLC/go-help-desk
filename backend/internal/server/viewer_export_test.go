package server

import (
	"context"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/catalogue"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/group"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/viewer"
	authmw "github.com/publiciallc/go-help-desk/backend/internal/middleware"
)

// BuildViewerForTest, BuildCatalogueViewerForTest and ViewerForUserForTest let
// package server_test drive the three builders without a request.
func (s *Server) BuildViewerForTest(ctx context.Context, a *authmw.Actor) (viewer.Viewer, error) {
	return s.buildViewer(ctx, a)
}

func (s *Server) BuildCatalogueViewerForTest(ctx context.Context, a *authmw.Actor) (viewer.Viewer, error) {
	return s.buildCatalogueViewer(ctx, a)
}

func (s *Server) ViewerForUserForTest(ctx context.Context, u user.User) (viewer.Viewer, error) {
	return s.viewerForUser(ctx, u)
}

// SetGroupsForTest swaps the group service, to count what the scope loader sends
// the database.
func (s *Server) SetGroupsForTest(g *group.Service) { s.groups, s.ticketLookups.Groups = g, g }

// GuestLevelsForTest is the function GuestAuth is wired with.
func (s *Server) GuestLevelsForTest(ctx context.Context) (catalogue.Levels, error) {
	return s.guestLevels(ctx)
}
