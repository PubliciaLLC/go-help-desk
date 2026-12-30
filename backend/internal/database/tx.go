package database

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"github.com/publiciallc/go-help-desk/backend/internal/database/dbretry"
	"github.com/publiciallc/go-help-desk/backend/internal/dbgen"
)

// InTx runs fn in one transaction on db and hands it the queries bound to it.
//
// With a nil db it runs fn on q as it is. That is the integration harness,
// which wraps each test in a transaction it rolls back, over the Queries it
// gives every store: a second transaction on another connection could not see
// that one's rows (customfieldstore.New documents the same trade). A nil db
// therefore does not exercise commit or rollback, or any lock between two
// connections; the tests that need one open a real pool.
func InTx(ctx context.Context, db *sql.DB, q *dbgen.Queries, fn func(q *dbgen.Queries) error) error {
	if db == nil {
		return fn(q)
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("beginning transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }() // a no-op once committed
	if err := fn(q.WithTx(tx)); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("committing: %w", err)
	}
	return nil
}

// InSnapshot runs fn in one read-only REPEATABLE READ transaction on db, so
// every query fn makes reads the database as it was when the first one began
// (the KPI reports' numbers are one snapshot, #131). It never commits anything:
// the transaction is rolled back when fn returns.
//
// With a nil db it runs fn on q as it is, for the integration harness (see
// InTx). A harness test therefore does not exercise the isolation level.
func InSnapshot(ctx context.Context, db *sql.DB, q *dbgen.Queries, fn func(q *dbgen.Queries) error) error {
	if db == nil {
		return fn(q)
	}
	tx, err := db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return fmt.Errorf("beginning snapshot: %w", err)
	}
	defer func() { _ = tx.Rollback() }() // nothing was written; this ends it
	return fn(q.WithTx(tx))
}

// LockForFactorWrite takes the account's row for a factor a session writes,
// in the transaction q runs in, and reports whether the account still has the
// security epoch of that session. False is the session having ended (a
// recovery of the account moved the epoch, or the account was deleted): the
// caller writes nothing. See the LockUserForFactorWrite query.
func LockForFactorWrite(ctx context.Context, q *dbgen.Queries, id uuid.UUID, epoch int64) (bool, error) {
	current, err := q.LockUserForFactorWrite(ctx, dbgen.LockUserForFactorWriteParams{ID: id, SessionEpoch: epoch})
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("locking account: %w", err)
	}
	return current, nil
}

// LockForCredentialWrite takes the account's row FOR SHARE for a credential a
// session of that account mints, in the transaction q runs in, and reports
// whether the account still has the security epoch of that session. False is
// the session having ended (a recovery moved the epoch, or the account was
// deleted): the caller writes nothing. See the LockUserForCredentialWrite query.
func LockForCredentialWrite(ctx context.Context, q *dbgen.Queries, id uuid.UUID, epoch int64) (bool, error) {
	current, err := q.LockUserForCredentialWrite(ctx, dbgen.LockUserForCredentialWriteParams{ID: id, SessionEpoch: epoch})
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("locking account: %w", err)
	}
	return current, nil
}

// InTxRetry is InTx, run again when Postgres aborts the transaction to break a
// lock cycle (dbretry has the rules). fn must keep no state between attempts.
func InTxRetry(ctx context.Context, db *sql.DB, q *dbgen.Queries, fn func(q *dbgen.Queries) error) error {
	return dbretry.Do(ctx, nil, func() error { return InTx(ctx, db, q, fn) })
}
