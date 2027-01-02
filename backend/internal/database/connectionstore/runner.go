package connectionstore

import (
	"context"
	"database/sql"

	"github.com/publiciallc/go-help-desk/backend/internal/database"
	"github.com/publiciallc/go-help-desk/backend/internal/database/auditstore"
	"github.com/publiciallc/go-help-desk/backend/internal/dbgen"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/connection"
)

// Runner runs a change to connections and its audit entries in one
// transaction. It follows txrunner.Runner (begin, run, commit, rollback on
// every other path, again on a deadlock) but hands out this package's store
// and an audit store (it is a connection.Atomic), because txrunner's function is typed on the ticket store.
// An audit entry committed apart from the change it describes is not an audit
// trail.
type Runner struct{ db *sql.DB }

// NewRunner returns a Runner over the database handle.
func NewRunner(db *sql.DB) *Runner { return &Runner{db: db} }

// InTx runs fn in one transaction and commits when it returns nil.
//
// The token endpoint's outcomes (refused, replayed, in grace) are not faults:
// fn returns nil for them so the spend or the deletion they made is committed.
// Only a store fault is returned, and rolls back.
//
// Postgres may abort the transaction to break a lock cycle, a spend racing a
// delete of its connection for one; fn then runs again from the start, so it
// must keep nothing from an attempt that was rolled back.
func (r *Runner) InTx(ctx context.Context, fn func(connection.Store, audit.Store) error) error {
	return database.InTxRetry(ctx, r.db, dbgen.New(r.db), func(q *dbgen.Queries) error { return fn(New(q), auditstore.New(q)) })
}
