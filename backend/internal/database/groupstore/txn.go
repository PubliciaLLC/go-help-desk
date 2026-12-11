package groupstore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/publiciallc/go-help-desk/backend/internal/database/auditstore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/dbretry"
	"github.com/publiciallc/go-help-desk/backend/internal/dbgen"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/group"
)

// inTx runs fn in one transaction on the store's database. With no database
// (the integration harness), fn joins the transaction q is already bound to.
func (s *Store) inTx(ctx context.Context, what string, fn func(q *dbgen.Queries) error) error {
	if s.db == nil {
		return fn(s.q)
	}
	return dbretry.Do(ctx, nil, func() error {
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return fmt.Errorf("beginning transaction: %w", err)
		}
		defer func() { _ = tx.Rollback() }() // a no-op once committed
		if err := fn(s.q.WithTx(tx)); err != nil {
			return err
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("committing %s: %w", what, err)
		}
		return nil
	})
}

// lockGroup reads the group FOR UPDATE: no row is group.ErrNotFound.
func lockGroup(ctx context.Context, q *dbgen.Queries, id uuid.UUID) (group.Group, error) {
	r, err := q.GetGroupForUpdate(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return group.Group{}, fmt.Errorf("group %s: %w", id, group.ErrNotFound)
		}
		return group.Group{}, fmt.Errorf("locking group %s: %w", id, err)
	}
	return group.Group{ID: r.ID, Name: r.Name, Description: r.Description, Active: r.Active}, nil
}

// writeAudit writes an entry in the caller's transaction, when there is one.
func writeAudit(ctx context.Context, q *dbgen.Queries, e *audit.Entry) error {
	if e == nil {
		return nil
	}
	if err := auditstore.New(q).Create(ctx, *e); err != nil {
		return fmt.Errorf("auditing group %s: %w", e.EntityID, err)
	}
	return nil
}
