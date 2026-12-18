package group

import (
	"context"

	"github.com/google/uuid"
)

// Store is the persistence interface for groups and their memberships/scopes.
type Store interface {
	// Groups
	Create(ctx context.Context, g Group) error
	GetByID(ctx context.Context, id uuid.UUID) (Group, error)
	Update(ctx context.Context, g Group, actor *uuid.UUID) error
	List(ctx context.Context) ([]Group, error)
	// GroupNames names every id given in one statement, archived groups
	// included. An id with no row is left out of the map; it is not an error.
	GroupNames(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]string, error)

	// Members
	AddMember(ctx context.Context, groupID, userID uuid.UUID) error
	RemoveMember(ctx context.Context, groupID, userID uuid.UUID) error
	ListMembers(ctx context.Context, groupID uuid.UUID) ([]uuid.UUID, error)
	ListGroupsForUser(ctx context.Context, userID uuid.UUID) ([]Group, error)
	// ListMailableMembers is the members staff email can go to: active staff
	// and administrators, never a service account (#441, #490).
	ListMailableMembers(ctx context.Context, groupID uuid.UUID) ([]uuid.UUID, error)

	// Scopes
	AddScope(ctx context.Context, s GroupScope) error
	RemoveScope(ctx context.Context, groupID, categoryID uuid.UUID, typeID *uuid.UUID) error
	ListScopes(ctx context.Context, groupID uuid.UUID) ([]GroupScope, error)

	// ListGroupsInScope returns all groups whose scope covers the given CTI.
	ListGroupsInScope(ctx context.Context, categoryID uuid.UUID, typeID *uuid.UUID) ([]Group, error)

	// ListGroupsForExactScope returns groups with exactly this scope entry
	// (type_id=nil means category-level only; non-nil means that specific type).
	ListGroupsForExactScope(ctx context.Context, categoryID uuid.UUID, typeID *uuid.UUID) ([]Group, error)

	// Delete removes a group that no ticket holds, with its members and scope rows,
	// and audits it with actor (nil when no person is behind the call). A group a
	// ticket holds answers ErrInUse and changes nothing.
	Delete(ctx context.Context, id uuid.UUID, actor *uuid.UUID) error
}

// ScopeLoader is what a Store implements to answer a staff member's whole scope
// in one statement (Service.StaffScope). It is optional, as admin.ManyGetter is:
// a Store without it is read group by group.
//
// groupIDs is every group the user belongs to, each once, including a group
// that covers nothing. rules is every Category/Type pair those groups cover, one
// GroupScope per pair, with the group it came from.
type ScopeLoader interface {
	StaffScopeForUser(ctx context.Context, userID uuid.UUID) (groupIDs []uuid.UUID, rules []GroupScope, err error)
}
