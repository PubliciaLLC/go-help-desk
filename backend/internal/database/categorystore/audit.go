package categorystore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/publiciallc/go-help-desk/backend/internal/database/auditstore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/dbretry"
	"github.com/publiciallc/go-help-desk/backend/internal/dbgen"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/category"
)

// Archiving, restoring and deleting a category, type or item writes its audit
// entry in the same transaction as the change (1.3.0): the row is locked, the
// change is made, and the entry is written on the same transaction. A failed
// entry fails the change. The lock is what makes two concurrent archives write
// one entry, not two.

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

// lockedErr maps the error of a FOR UPDATE read: no row is the package's
// ErrNotFound, anything else is wrapped.
func lockedErr(err error, entity string, id uuid.UUID) error {
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("%s %s: %w", entity, id, category.ErrNotFound)
	}
	return fmt.Errorf("locking %s %s: %w", entity, id, err)
}

// scopePath is the node's path as the audit log writes it ("Hardware › Laptop").
func scopePath(ctx context.Context, q *dbgen.Queries, entity string, id uuid.UUID) (string, error) {
	p, err := q.GetAssignmentScopePath(ctx, dbgen.GetAssignmentScopePathParams{ScopeType: entity, ScopeID: id})
	if err != nil {
		return "", fmt.Errorf("reading the path of %s %s: %w", entity, id, err)
	}
	return p, nil
}

// activeChange makes the change through update and, only when active changes,
// writes the archive or restore entry. Both paths are read around the change,
// so a rename in the same update shows in the entry.
func activeChange(ctx context.Context, q *dbgen.Queries, actor *uuid.UUID, entity string, id uuid.UUID, wasActive, isActive bool, update func() error) error {
	if wasActive == isActive {
		return update()
	}
	beforePath, err := scopePath(ctx, q, entity, id)
	if err != nil {
		return err
	}
	if err := update(); err != nil {
		return err
	}
	afterPath, err := scopePath(ctx, q, entity, id)
	if err != nil {
		return err
	}
	e := category.ActiveChangeEntry(actor, entity, id, wasActive, isActive, beforePath, afterPath)
	if err := auditstore.New(q).Create(ctx, *e); err != nil {
		return fmt.Errorf("auditing %s %s: %w", entity, id, err)
	}
	return nil
}

// deletedEntry writes the entry for a node that is about to be deleted, from
// the row as it is locked. The caller's delete statement runs after it.
func deletedEntry(ctx context.Context, q *dbgen.Queries, actor *uuid.UUID, entity string, id uuid.UUID, active bool) error {
	path, err := scopePath(ctx, q, entity, id)
	if err != nil {
		return err
	}
	if err := auditstore.New(q).Create(ctx, category.DeletedEntry(actor, entity, id, active, path)); err != nil {
		return fmt.Errorf("auditing deleted %s %s: %w", entity, id, err)
	}
	return nil
}
