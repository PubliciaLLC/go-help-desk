package group

import (
	"errors"

	"github.com/google/uuid"
)

// Group is a named pool of staff members that can be assigned tickets.
type Group struct {
	ID          uuid.UUID `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	// Active is false for an archived group: kept for the tickets that hold it,
	// never offered for a new assignment (000081).
	Active bool `json:"active"`
}

// GroupScope defines which Category/Type combinations a group handles.
// TypeID nil means the group is responsible for all Types under CategoryID.
// Items are intentionally excluded — scope is Category+Type only.
type GroupScope struct {
	GroupID    uuid.UUID  `json:"group_id"`
	CategoryID uuid.UUID  `json:"category_id"`
	TypeID     *uuid.UUID `json:"type_id,omitempty"` // nil = all Types under CategoryID
}

// IsInScope returns true if a ticket with the given CTI falls within this
// scope entry. A nil TypeID on the scope matches any typeID (including nil).
func (s GroupScope) IsInScope(categoryID uuid.UUID, typeID *uuid.UUID) bool {
	if s.CategoryID != categoryID {
		return false
	}
	if s.TypeID == nil {
		return true // matches all types
	}
	if typeID == nil {
		return false // scope requires a specific type but ticket has none
	}
	return *s.TypeID == *typeID
}

var (
	// ErrNotFound is returned when a group, member, or scope does not exist.
	ErrNotFound = errors.New("not found")
	// ErrValidation is returned when a group name is blank.
	ErrValidation = errors.New("validation error")
	// ErrNameTaken is returned when a group name is already in use.
	ErrNameTaken = errors.New("name taken")
	// ErrInvalidReference is returned when a user_id does not exist.
	ErrInvalidReference = errors.New("invalid reference")
	// ErrInUse is returned when a group a ticket holds is deleted: such a group is
	// archived instead (S-4). The database refuses it too (ON DELETE RESTRICT).
	ErrInUse = errors.New("group in use")
)
