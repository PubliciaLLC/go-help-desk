package database_test

import (
	"context"

	"github.com/google/uuid"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/viewer"
)

// The link methods take the viewer first. A test that is not about the viewer
// states its actor once and gets the viewer that goes with it, as the builder
// would have made it for an account of that role.
func viewerOfActor(a ticket.Actor) viewer.Viewer {
	v := viewer.Viewer{Kind: viewer.KindOfRole(a.Role, true)}
	if a.UserID != nil {
		v.UserID = *a.UserID
	}
	return v
}

func addLinkAs(svc *ticket.Service, ctx context.Context, src, dst uuid.UUID, lt ticket.LinkType, a ticket.Actor) error {
	return svc.AddLink(ctx, viewerOfActor(a), src, dst, lt, a)
}

func resolveAsDuplicateAs(svc *ticket.Service, ctx context.Context, src, dst uuid.UUID, notes string, a ticket.Actor) (ticket.Ticket, error) {
	return svc.ResolveAsDuplicate(ctx, viewerOfActor(a), src, dst, notes, a)
}
