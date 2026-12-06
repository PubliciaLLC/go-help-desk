package ticket

import (
	"github.com/google/uuid"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/viewer"
)

// ActorOf is the Actor the ticket service acts for on this viewer's behalf. It
// reports false for an Anonymous or Guest viewer, which have no account: the
// guest doors build the guest actor themselves, and no door may act on an
// Anonymous viewer.
//
// It also reports false for an account kind with no user id. Turned into an
// Actor that would be a nil id with a role, which is exactly what SystemActor
// is, and a request must never be mistaken for the system.
//
// The role is what the viewer's Kind grants, not what the account's row says: a
// session that is not fully signed in is a Requester (viewer.KindOfRole), so
// that is the authority it acts with.
func ActorOf(v viewer.Viewer) (Actor, bool) {
	var role user.Role
	switch v.Kind {
	case viewer.Admin:
		role = user.RoleAdmin
	case viewer.Staff:
		role = user.RoleStaff
	case viewer.Requester:
		role = user.RoleUser
	default:
		return Actor{}, false
	}
	if v.UserID == uuid.Nil {
		return Actor{}, false
	}
	id := v.UserID
	return Actor{UserID: &id, Role: role}, true
}
