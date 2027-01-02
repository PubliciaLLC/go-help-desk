package group

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
)

// Service manages groups, memberships, and scopes.
type Service struct{ store Store }

// NewService returns a Service backed by the given Store.
func NewService(store Store) *Service { return &Service{store: store} }

func (s *Service) Create(ctx context.Context, name, description string) (Group, error) {
	name = strings.TrimSpace(name)
	if err := checkText(name, description); err != nil {
		return Group{}, err
	}
	g := Group{ID: uuid.New(), Name: name, Description: description, Active: true}
	if err := s.store.Create(ctx, g); err != nil {
		return Group{}, fmt.Errorf("creating group: %w", err)
	}
	return g, nil
}

// checkText refuses a blank name, and a NUL in the name or the description:
// Postgres cannot store the character (SQLSTATE 22021).
func checkText(name, description string) error {
	if name == "" {
		return fmt.Errorf("group name: %w", ErrValidation)
	}
	if strings.ContainsRune(name, 0) {
		return fmt.Errorf("group name must not contain a NUL character: %w", ErrValidation)
	}
	if strings.ContainsRune(description, 0) {
		return fmt.Errorf("group description must not contain a NUL character: %w", ErrValidation)
	}
	return nil
}

func (s *Service) GetByID(ctx context.Context, id uuid.UUID) (Group, error) {
	return s.store.GetByID(ctx, id)
}

func (s *Service) Update(ctx context.Context, g Group, actor *uuid.UUID) error {
	g.Name = strings.TrimSpace(g.Name)
	if err := checkText(g.Name, g.Description); err != nil {
		return err
	}
	return s.store.Update(ctx, g, actor)
}

func (s *Service) List(ctx context.Context) ([]Group, error) {
	return s.store.List(ctx)
}

// GroupNames names many ids with one statement (the audit view, #598). An id
// with no row is not in the map.
func (s *Service) GroupNames(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]string, error) {
	return s.store.GroupNames(ctx, ids)
}

func (s *Service) AddMember(ctx context.Context, groupID, userID uuid.UUID) error {
	return s.store.AddMember(ctx, groupID, userID)
}

func (s *Service) RemoveMember(ctx context.Context, groupID, userID uuid.UUID) error {
	return s.store.RemoveMember(ctx, groupID, userID)
}

// ListMailableMembers returns the members staff email can go to (#441).
func (s *Service) ListMailableMembers(ctx context.Context, groupID uuid.UUID) ([]uuid.UUID, error) {
	return s.store.ListMailableMembers(ctx, groupID)
}

func (s *Service) ListMembers(ctx context.Context, groupID uuid.UUID) ([]uuid.UUID, error) {
	return s.store.ListMembers(ctx, groupID)
}

func (s *Service) ListGroupsForUser(ctx context.Context, userID uuid.UUID) ([]Group, error) {
	return s.store.ListGroupsForUser(ctx, userID)
}

// StaffScope is what a user's group membership grants them: the groups they
// belong to and the Category/Type pairs those groups cover, in one statement when
// the store can (ScopeLoader), group by group when it cannot. It is the request
// viewer's scope (DESIGN.md, "Groups & Scope").
func (s *Service) StaffScope(ctx context.Context, userID uuid.UUID) ([]uuid.UUID, []GroupScope, error) {
	if l, ok := s.store.(ScopeLoader); ok {
		return l.StaffScopeForUser(ctx, userID)
	}
	groups, err := s.store.ListGroupsForUser(ctx, userID)
	if err != nil {
		return nil, nil, fmt.Errorf("listing groups for user: %w", err)
	}
	ids := make([]uuid.UUID, 0, len(groups))
	var rules []GroupScope
	for _, g := range groups {
		ids = append(ids, g.ID)
		rs, err := s.store.ListScopes(ctx, g.ID)
		if err != nil {
			return nil, nil, fmt.Errorf("listing scopes for group %s: %w", g.ID, err)
		}
		rules = append(rules, rs...)
	}
	return ids, rules, nil
}

func (s *Service) AddScope(ctx context.Context, sc GroupScope) error {
	return s.store.AddScope(ctx, sc)
}

func (s *Service) RemoveScope(ctx context.Context, groupID, categoryID uuid.UUID, typeID *uuid.UUID) error {
	return s.store.RemoveScope(ctx, groupID, categoryID, typeID)
}

func (s *Service) ListScopes(ctx context.Context, groupID uuid.UUID) ([]GroupScope, error) {
	return s.store.ListScopes(ctx, groupID)
}

// GetGroupsForTicket returns groups whose scope covers the given CTI.
func (s *Service) GetGroupsForTicket(ctx context.Context, categoryID uuid.UUID, typeID *uuid.UUID) ([]Group, error) {
	return s.store.ListGroupsInScope(ctx, categoryID, typeID)
}

// ListGroupsForExactScope returns groups assigned to exactly this scope node
// (category-level when typeID is nil, type-specific otherwise).
func (s *Service) ListGroupsForExactScope(ctx context.Context, categoryID uuid.UUID, typeID *uuid.UUID) ([]Group, error) {
	return s.store.ListGroupsForExactScope(ctx, categoryID, typeID)
}

// Delete removes a group no ticket holds. See Store.Delete.
func (s *Service) Delete(ctx context.Context, id uuid.UUID, actor *uuid.UUID) error {
	if err := s.store.Delete(ctx, id, actor); err != nil {
		return fmt.Errorf("deleting group: %w", err)
	}
	return nil
}
