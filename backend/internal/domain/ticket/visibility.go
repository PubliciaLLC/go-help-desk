package ticket

import (
	"slices"

	"github.com/google/uuid"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/viewer"
)

// StaffScope and ScopeRule are what a staff member's group membership grants
// them (DESIGN.md, "Groups & Scope"). They live in the viewer package, which
// carries them on every request; these names stay for the callers that predate
// it.
type (
	StaffScope = viewer.Scope
	ScopeRule  = viewer.ScopeRule
)

// covers reports whether a rule admits a ticket's CTI.
//
// Items deliberately do not factor in: DESIGN.md says staff in-scope for a Type
// see every Item under it.
func covers(r ScopeRule, categoryID uuid.UUID, typeID *uuid.UUID) bool {
	if r.CategoryID != categoryID {
		return false
	}
	if r.TypeID == nil {
		return true // category-level scope covers every type
	}
	return typeID != nil && *r.TypeID == *typeID
}

// CanView reports whether the viewer may see a ticket.
//
// DESIGN.md describes staff visibility twice and not identically — "tickets
// within their scope" in the roles table, "assigned to them and their groups"
// in the search section. This implements the union, which is the only reading
// that satisfies both: a ticket in your area that nobody has picked up yet is
// visible, and so is one assigned to you outside your usual area.
//
// Enforcement is opt-in per instance (v.Scope.Enforced); when it is off staff
// see everything, which is how every release before this behaved.
//
// Anonymous and Guest see nothing here. The guest token routes check
// GuestTicketID themselves.
func CanView(t Ticket, v viewer.Viewer) bool {
	switch v.Kind {
	case viewer.Admin:
		return true

	case viewer.Requester:
		// Unchanged: a reporting user sees only what they reported.
		return v.UserID != uuid.Nil && t.ReporterUserID != nil && *t.ReporterUserID == v.UserID

	case viewer.Staff:
		if !v.Scope.Enforced {
			return true
		}
		if v.UserID == uuid.Nil {
			return false
		}
		// Reported by them.
		if t.ReporterUserID != nil && *t.ReporterUserID == v.UserID {
			return true
		}
		// Assigned to them directly.
		if t.AssigneeUserID != nil && *t.AssigneeUserID == v.UserID {
			return true
		}
		// Assigned to one of their groups.
		if t.AssigneeGroupID != nil && slices.Contains(v.Scope.GroupIDs, *t.AssigneeGroupID) {
			return true
		}
		// Falls inside a Category/Type their groups cover.
		for _, rule := range v.Scope.Scopes {
			if covers(rule, t.CategoryID, t.TypeID) {
				return true
			}
		}
		return false

	default:
		return false
	}
}

// TicketVisibility is CanView's pair: it says which mode a listing applies,
// where CanView decides one ticket. They must agree, which is why they live
// together.
//
// Anybody who is not staff or an administrator gets VisibilityReporter,
// including a role the code does not recognise (KindOfRole makes that a
// requester) and a viewer with no kind at all: no actor, no tickets beyond
// their own.
func TicketVisibility(v viewer.Viewer) Visibility {
	switch v.Kind {
	case viewer.Admin:
		return VisibilityAll
	case viewer.Staff:
		if v.Scope.Enforced {
			return VisibilityScoped
		}
		return VisibilityAll
	}
	return VisibilityReporter
}
