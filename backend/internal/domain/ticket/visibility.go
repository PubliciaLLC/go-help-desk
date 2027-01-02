package ticket

import (
	"context"
	"fmt"
	"slices"

	"github.com/google/uuid"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/capability"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/catalogue"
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

// Access is one viewer's answer for one ticket: how far the viewer reaches it,
// and as which persona the request reads it. It is the one place that decides
// the persona (DESIGN "Party, not role"). Open is false when the ticket is out
// of reach, which every door answers as not found.
type Access struct {
	Open    bool
	Persona capability.Persona
	Party   capability.Party
	// CCRowID is the copy row the viewer reaches the ticket by. Set only for the
	// CC persona.
	CCRowID uuid.UUID
	// CCAccess is the tier that row gives on this ticket, as the viewer's kind
	// reads it (P3). Set only for the CC persona.
	CCAccess CCTier
}

// Access decides how far v reaches t. The first rule that holds decides:
//
//  1. CanView (admin, staff in scope, the reporter): the viewer's own persona.
//     Scope wins, so a staff member in scope keeps full staff rights even when
//     they are also copied.
//  2. A signed-in requester or staff member with a live copy row on t, while the
//     copy reaches t (viewer.CopyReach): the CC persona.
//  3. Otherwise out of reach.
//
// The copy row is read only after CanView has said no, so the reporter and
// staff in scope pay nothing (M12).
func (s *Service) Access(ctx context.Context, v viewer.Viewer, t Ticket) (Access, error) {
	if CanView(t, v) {
		return Access{Open: true, Persona: capability.PersonaOf(v, capability.PartyNone)}, nil
	}
	if !v.CopyReach.Reaches(t.GuestEmail != nil) || v.UserID == uuid.Nil {
		return Access{}, nil
	}
	if v.Kind != viewer.Requester && v.Kind != viewer.Staff {
		return Access{}, nil
	}
	link, ok, err := s.store.LinkedCCFor(ctx, t.ID, v.UserID)
	if err != nil {
		return Access{}, fmt.Errorf("reading the copy on the ticket: %w", err)
	}
	if !ok {
		return Access{}, nil
	}
	return Access{Open: true, Persona: capability.CC, Party: capability.PartyCC, CCRowID: link.ID,
		CCAccess: EffectiveCCAccess(link.Row, v.Kind)}, nil
}

// AsCopy is v shaped for a copy recipient (P1): a requester with the copy row
// attached and no staff scope. Its identity, credential and door are unchanged,
// so every requester rule applies to it at once and none is re-derived. For any
// other persona it returns v as it was.
func (a Access) AsCopy(v viewer.Viewer) viewer.Viewer {
	if a.Persona != capability.CC {
		return v
	}
	v.Kind = viewer.Requester
	v.Scope = viewer.Scope{}
	v.CC = &viewer.CCParty{RowID: a.CCRowID, Access: a.CCAccess}
	return v
}

// CopyViewer is AsCopy with the catalogue a copy recipient sees: the requester's
// levels, not the staff member's. Only the CC persona is reshaped.
func (s *Service) CopyViewer(ctx context.Context, v viewer.Viewer, a Access) viewer.Viewer {
	shaped := a.AsCopy(v)
	if a.Persona == capability.CC && s.copyLevels != nil {
		shaped.Levels = s.copyLevels(ctx, catalogue.Requester)
	}
	return shaped
}
