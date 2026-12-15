// Package groupstore implements domain/group.Store against PostgreSQL.
package groupstore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/publiciallc/go-help-desk/backend/internal/database"
	"github.com/publiciallc/go-help-desk/backend/internal/dbgen"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/group"
)

// Store implements group.Store.
type Store struct {
	q  *dbgen.Queries
	db *sql.DB // nil: writes join the transaction q is already bound to
}

// New returns a Store backed by the given Queries; its writes join the caller's transaction.
func New(q *dbgen.Queries) *Store { return &Store{q: q} }

// NewWithDB returns a Store whose archive, restore and delete run in their own transaction on db.
func NewWithDB(q *dbgen.Queries, db *sql.DB) *Store { return &Store{q: q, db: db} }

func (s *Store) Create(ctx context.Context, g group.Group) error {
	err := s.q.CreateGroup(ctx, dbgen.CreateGroupParams{
		ID:          g.ID,
		Name:        g.Name,
		Description: g.Description,
	})
	if err != nil {
		if isGroupNameTaken(err) {
			return fmt.Errorf("%w: %s", group.ErrNameTaken, g.Name)
		}
		return fmt.Errorf("creating group: %w", err)
	}
	return nil
}

func (s *Store) GetByID(ctx context.Context, id uuid.UUID) (group.Group, error) {
	r, err := s.q.GetGroup(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return group.Group{}, fmt.Errorf("group %s: %w", id, group.ErrNotFound)
		}
		return group.Group{}, fmt.Errorf("getting group %s: %w", id, err)
	}
	return group.Group{ID: r.ID, Name: r.Name, Description: r.Description, Active: r.Active}, nil
}

func (s *Store) Update(ctx context.Context, g group.Group, actor *uuid.UUID) error {
	return s.inTx(ctx, "updating group", func(q *dbgen.Queries) error {
		cur, err := lockGroup(ctx, q, g.ID)
		if err != nil {
			return err
		}
		err = q.UpdateGroup(ctx, dbgen.UpdateGroupParams{
			ID:          g.ID,
			Name:        g.Name,
			Description: g.Description,
			Active:      g.Active,
		})
		if err != nil {
			if isGroupNameTaken(err) {
				return fmt.Errorf("%w: %s", group.ErrNameTaken, g.Name)
			}
			return fmt.Errorf("updating group: %w", err)
		}
		return writeAudit(ctx, q, group.ActiveChangeEntry(actor, cur, g))
	})
}

// GroupNames names every id given in one statement, archived groups included
// (the audit view, #598). An id with no row is left out of the map; it is not
// an error.
func (s *Store) GroupNames(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]string, error) {
	rows, err := s.q.GetGroupNamesByIDs(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("getting group names: %w", err)
	}
	out := make(map[uuid.UUID]string, len(rows))
	for _, r := range rows {
		out[r.ID] = r.Name
	}
	return out, nil
}

func (s *Store) List(ctx context.Context) ([]group.Group, error) {
	rows, err := s.q.ListGroups(ctx)
	if err != nil {
		return nil, fmt.Errorf("listing groups: %w", err)
	}
	out := make([]group.Group, len(rows))
	for i, r := range rows {
		out[i] = group.Group{ID: r.ID, Name: r.Name, Description: r.Description, Active: r.Active}
	}
	return out, nil
}

func (s *Store) AddMember(ctx context.Context, groupID, userID uuid.UUID) error {
	err := s.q.AddGroupMember(ctx, dbgen.AddGroupMemberParams{GroupID: groupID, UserID: userID})
	if err != nil {
		if isGroupMemberGroupFKViolation(err) {
			return fmt.Errorf("group %s: %w", groupID, group.ErrNotFound)
		}
		if isGroupMemberUserFKViolation(err) {
			return fmt.Errorf("user %s: %w", userID, group.ErrInvalidReference)
		}
		return fmt.Errorf("adding group member: %w", err)
	}
	return nil
}

func (s *Store) RemoveMember(ctx context.Context, groupID, userID uuid.UUID) error {
	n, err := s.q.RemoveGroupMember(ctx, dbgen.RemoveGroupMemberParams{GroupID: groupID, UserID: userID})
	if err != nil {
		return fmt.Errorf("removing member %s from group %s: %w", userID, groupID, err)
	}
	if n == 0 {
		return fmt.Errorf("user %s is not a member of group %s: %w", userID, groupID, group.ErrNotFound)
	}
	return nil
}

func (s *Store) ListMembers(ctx context.Context, groupID uuid.UUID) ([]uuid.UUID, error) {
	return s.q.ListGroupMembers(ctx, groupID)
}

// ListMailableMembers is ListMembers without the accounts staff email must
// never go to: service accounts, disabled or deleted accounts, requesters.
func (s *Store) ListMailableMembers(ctx context.Context, groupID uuid.UUID) ([]uuid.UUID, error) {
	return s.q.ListMailableGroupMembers(ctx, groupID)
}

func (s *Store) ListGroupsForUser(ctx context.Context, userID uuid.UUID) ([]group.Group, error) {
	rows, err := s.q.ListGroupsForUser(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("listing groups for user: %w", err)
	}
	out := make([]group.Group, len(rows))
	for i, r := range rows {
		out[i] = group.Group{ID: r.ID, Name: r.Name, Description: r.Description, Active: r.Active}
	}
	return out, nil
}

// StaffScopeForUser is group.ScopeLoader: every group the user belongs to and
// every Category/Type pair those groups cover, in one statement.
func (s *Store) StaffScopeForUser(ctx context.Context, userID uuid.UUID) ([]uuid.UUID, []group.GroupScope, error) {
	rows, err := s.q.StaffScopeForUser(ctx, userID)
	if err != nil {
		return nil, nil, fmt.Errorf("loading staff scope: %w", err)
	}
	var ids []uuid.UUID
	var rules []group.GroupScope
	for _, r := range rows {
		// Rows come ordered by group, so a group is new when its id changes.
		if len(ids) == 0 || ids[len(ids)-1] != r.GroupID {
			ids = append(ids, r.GroupID)
		}
		if r.CategoryID.Valid { // a group that covers nothing joins to NULL
			rules = append(rules, group.GroupScope{
				GroupID:    r.GroupID,
				CategoryID: r.CategoryID.UUID,
				TypeID:     database.UUIDPtr(r.TypeID),
			})
		}
	}
	return ids, rules, nil
}

func (s *Store) AddScope(ctx context.Context, sc group.GroupScope) error {
	err := s.q.AddGroupScope(ctx, dbgen.AddGroupScopeParams{
		GroupID:    sc.GroupID,
		CategoryID: sc.CategoryID,
		TypeID:     database.NullUUID(sc.TypeID),
	})
	if err != nil {
		if isGroupScopeGroupFKViolation(err) {
			return fmt.Errorf("group %s: %w", sc.GroupID, group.ErrNotFound)
		}
		if isGroupScopeCategoryFKViolation(err) || isGroupScopeTypeFKViolation(err) || isGroupScopeTypeCategoryFKViolation(err) {
			return fmt.Errorf("scope reference: %w", group.ErrInvalidReference)
		}
		return fmt.Errorf("adding scope: %w", err)
	}
	return nil
}

func (s *Store) RemoveScope(ctx context.Context, groupID, categoryID uuid.UUID, typeID *uuid.UUID) error {
	n, err := s.q.RemoveGroupScope(ctx, dbgen.RemoveGroupScopeParams{
		GroupID:    groupID,
		CategoryID: categoryID,
		TypeID:     database.NullUUID(typeID),
	})
	if err != nil {
		return fmt.Errorf("removing scope from group %s: %w", groupID, err)
	}
	if n == 0 {
		return fmt.Errorf("group %s has no such scope: %w", groupID, group.ErrNotFound)
	}
	return nil
}

func (s *Store) ListScopes(ctx context.Context, groupID uuid.UUID) ([]group.GroupScope, error) {
	rows, err := s.q.ListGroupScopes(ctx, groupID)
	if err != nil {
		return nil, fmt.Errorf("listing group scopes: %w", err)
	}
	out := make([]group.GroupScope, len(rows))
	for i, r := range rows {
		out[i] = group.GroupScope{
			GroupID:    r.GroupID,
			CategoryID: r.CategoryID,
			TypeID:     database.UUIDPtr(r.TypeID),
		}
	}
	return out, nil
}

func (s *Store) ListGroupsInScope(ctx context.Context, categoryID uuid.UUID, typeID *uuid.UUID) ([]group.Group, error) {
	rows, err := s.q.ListGroupsInScope(ctx, dbgen.ListGroupsInScopeParams{
		CategoryID: categoryID,
		TypeID:     database.NullUUID(typeID),
	})
	if err != nil {
		return nil, fmt.Errorf("listing groups in scope: %w", err)
	}
	out := make([]group.Group, len(rows))
	for i, r := range rows {
		out[i] = group.Group{ID: r.ID, Name: r.Name, Description: r.Description, Active: r.Active}
	}
	return out, nil
}

func (s *Store) ListGroupsForExactScope(ctx context.Context, categoryID uuid.UUID, typeID *uuid.UUID) ([]group.Group, error) {
	rows, err := s.q.ListGroupsForExactScope(ctx, dbgen.ListGroupsForExactScopeParams{
		CategoryID: categoryID,
		TypeID:     database.NullUUID(typeID),
	})
	if err != nil {
		return nil, fmt.Errorf("listing groups for exact scope: %w", err)
	}
	out := make([]group.Group, len(rows))
	for i, r := range rows {
		out[i] = group.Group{ID: r.ID, Name: r.Name, Description: r.Description, Active: r.Active}
	}
	return out, nil
}

func isGroupNameTaken(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "groups_name_key"
}

func isGroupMemberGroupFKViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23503" && pgErr.ConstraintName == "group_members_group_id_fkey"
}

func isGroupMemberUserFKViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23503" && pgErr.ConstraintName == "group_members_user_id_fkey"
}

func isGroupScopeGroupFKViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23503" && pgErr.ConstraintName == "group_scopes_group_id_fkey"
}

func isGroupScopeCategoryFKViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23503" && pgErr.ConstraintName == "group_scopes_category_id_fkey"
}

func isGroupScopeTypeFKViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23503" && pgErr.ConstraintName == "group_scopes_type_id_fkey"
}

// group_scopes_type_category_fk (migration 13) fires when the type exists but
// belongs to a different category than the one in the request body.
func isGroupScopeTypeCategoryFKViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23503" && pgErr.ConstraintName == "group_scopes_type_category_fk"
}

// Delete removes a group no ticket holds, with its members and scope rows (they
// cascade), and writes its group_deleted entry in the same transaction. The row is
// locked first and the count runs after the lock, so a ticket assigned in the
// meantime is seen. The database's RESTRICT (000081) refuses a delete a ticket
// still holds, and that is mapped to the same answer.
func (s *Store) Delete(ctx context.Context, id uuid.UUID, actor *uuid.UUID) error {
	return s.inTx(ctx, "deleting group", func(q *dbgen.Queries) error {
		cur, err := lockGroup(ctx, q, id)
		if err != nil {
			return err
		}
		n, err := q.CountTicketsByGroup(ctx, database.NullUUID(&id))
		if err != nil {
			return fmt.Errorf("counting tickets for group %s: %w", id, err)
		}
		if n > 0 {
			return fmt.Errorf("%w: it is used by %d ticket(s); archive it instead", group.ErrInUse, n)
		}
		entry := group.DeletedEntry(actor, cur)
		if err := writeAudit(ctx, q, &entry); err != nil {
			return err
		}
		rows, err := q.DeleteGroup(ctx, id)
		if err != nil {
			if isTicketGroupFKViolation(err) {
				return fmt.Errorf("%w: a ticket was assigned to it while it was being deleted", group.ErrInUse)
			}
			return fmt.Errorf("deleting group %s: %w", id, err)
		}
		if rows == 0 {
			return fmt.Errorf("group %s: %w", id, group.ErrNotFound)
		}
		return nil
	})
}

func isTicketGroupFKViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23503" && pgErr.ConstraintName == "tickets_assignee_group_id_fkey"
}
