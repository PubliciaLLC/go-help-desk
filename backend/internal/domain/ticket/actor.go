package ticket

import (
	"net/netip"
	"strings"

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
	a := Actor{UserID: &id, Role: role}
	if v.CC != nil {
		row := v.CC.RowID
		a.CCID = &row
		a.CCTier = v.CC.Access
	}
	return a, true
}

// RequesterSide reports whether the actor is on the requester side of t: the
// side that a reply or an upload from it is judged by, and that a staff member
// is not. It is true for the reporter (as a user), for a guest (who has no
// account), and for any copy recipient whatever its role (P2). Every site that
// decided the side by role reads this instead.
func (a Actor) RequesterSide(t Ticket) bool {
	if a.CCID != nil {
		return true
	}
	if a.Role != user.RoleUser {
		return false
	}
	if a.UserID == nil {
		return true
	}
	return t.ReporterUserID != nil && *t.ReporterUserID == *a.UserID
}

// requesterRole reports whether the actor acts as a requester on any ticket: a
// user-role actor, or a copy. The staff-only gates and the locks read it; the
// question about one ticket's side is RequesterSide.
func (a Actor) requesterRole() bool {
	return a.CCID != nil || a.Role == user.RoleUser
}

// plainRequester reports whether the actor is the requester role and not a copy.
// The actions a copy may never take (a follow-up) read it.
func (a Actor) plainRequester() bool {
	return a.CCID == nil && a.Role == user.RoleUser
}

// staffSide reports whether the actor acts as staff or an administrator, and
// not as a copy. A role nobody recognises is staff here, as it was before copies
// existed: only the requester role is refused a staff-only action.
func (a Actor) staffSide() bool {
	return !a.requesterRole()
}

// GuestActor is the actor a guest's own link acts as, or a copy's own link when
// ccID is that copy's row (WP-11). A guest has no account, so the actor has no
// user id; it is the requester role, so the requester rules read it through
// RequesterSide, as they read a signed-in requester.
func GuestActor(ccID uuid.UUID) Actor {
	a := Actor{Role: user.RoleUser}
	if ccID != uuid.Nil {
		a.CCID = &ccID
	}
	return a
}

// WithClientAddress is the actor with the request's client address recorded,
// as the copy budgets count it. The address is kept only as its digest.
func (a Actor) WithClientAddress(addr string) Actor {
	a.ClientKey = addressDigest(clientPrefix(addr))
	return a
}

// clientPrefix is the part of a client address that one client owns. An IPv6
// host owns a whole /64, so every address in it is the same client (WP-11b
// addendum 2, item 3); an IPv4 address is its own client. An address that does
// not parse is kept as it is.
func clientPrefix(addr string) string {
	ip, err := netip.ParseAddr(addr)
	if err != nil {
		return addr
	}
	ip = ip.Unmap()
	if ip.Is4() {
		return ip.String()
	}
	return netip.PrefixFrom(ip, 64).Masked().String()
}

// isGuest reports whether the actor is a guest's own link: the requester role
// with no account and no copy row.
func (a Actor) isGuest() bool {
	return a.UserID == nil && a.CCID == nil && a.Role == user.RoleUser
}

// budgetKey is the key the copy budgets count the actor's adds under: the
// account, or for a guest the guest address the ticket was filed under. A guest
// files for free, so a key per ticket would be a fresh budget per ticket; the
// address is the one thing a guest must hold to reach the ticket (its link is
// mailed there only), and the client address is counted beside it.
func (a Actor) budgetKey(t Ticket) string {
	if a.UserID != nil {
		return a.UserID.String()
	}
	if t.GuestEmail != nil && *t.GuestEmail != "" {
		return "guest:" + addressDigest(strings.ToLower(strings.TrimSpace(*t.GuestEmail)))
	}
	return "guest:" + t.ID.String()
}
