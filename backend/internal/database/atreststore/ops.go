package atreststore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/publiciallc/go-help-desk/backend/internal/database/auditstore"
	"github.com/publiciallc/go-help-desk/backend/internal/dbgen"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
)

// The operator commands below change every stored secret, so each runs in one
// transaction under the start lock, after a fence that refuses while a server
// is connected (see begin).

var (
	// ErrServerConnected means a server is connected to this database. Its
	// process holds the old key in memory and would write under it after a
	// rotation or adoption, so the command stops.
	ErrServerConnected = errors.New("a server is connected to this database, and it would write under the old key: " +
		"stop it, or restart it with the new SESSION_SECRET so it waits in maintenance mode (a waiting server does not block " +
		"rotate-secrets or adopt-secrets-key), then run the command again; nothing was changed")
	// ErrWaitingServerConnected means a server waiting for the secrets migration
	// is connected. unseal refuses while one is, because the waiting server would
	// re-seal the values under its own key as soon as the check row is gone.
	ErrWaitingServerConnected = errors.New("a server is waiting for the secrets migration: stop the servers that are waiting for the secrets migration first; nothing was changed")
	// ErrNeitherKey means the key the check row names is neither the old key
	// given nor the new one, or the old key does not open the canary.
	ErrNeitherKey = errors.New("the old SESSION_SECRET does not open the stored secrets, and they are not under SESSION_SECRET; nothing was changed. Give the value the stored secrets were sealed under")
	// ErrNothingToAdopt means the current key already opens the canary.
	ErrNothingToAdopt = errors.New("the current SESSION_SECRET already opens the stored secrets: nothing to adopt")
	// ErrUnreadableSecrets means a stored secret does not open under the key
	// given. Unseal refuses rather than restore half the values.
	ErrUnreadableSecrets = errors.New("stored secrets cannot be opened with this SESSION_SECRET; nothing was changed. " +
		"The operator must first fix each listed value through the admin API (set it again, or for a TOTP secret reset that account's factors), then run the command again")
	// ErrNoCheck means the database has no secret key check to work from.
	ErrNoCheck = errors.New("there is no secret key check, so there is nothing for rotate-secrets to rotate from; nothing was changed")
)

// RotateReport says what a rotation did, or would do when it is not applied.
type RotateReport struct {
	Current    bool           // the check row already names the new key: nothing to do
	Applied    bool           // committed; false for a dry run
	Rotated    int            // sealed under the old key, now under the new
	Sealed     int            // legacy plaintext, now sealed under the new key
	Unreadable []string       // left as they are: they open under neither key
	ByLocation map[string]int // values written, by location prefix
}

// AdoptReport says which unreadable values adoption cleared, or would clear.
type AdoptReport struct {
	Applied   bool
	Discarded []string // locations of the values cleared, which name ids, never values
	Sealed    int      // legacy plaintext sealed under the current key
}

// UnsealReport says how many values were written back as plaintext.
type UnsealReport struct {
	Applied  bool
	Unsealed int
}

// ServerAppName is the application_name of a running server's connection pool
// (cmd/server/main.go). The fence refuses while a connection carries it.
const ServerAppName = "go-help-desk"

// MaintenanceAppName is the application_name of the one connection a server
// waiting in maintenance mode holds, to poll the key verdict. The fence is an
// exact match on ServerAppName, so a waiting server does not block a command,
// and a running server still does.
const MaintenanceAppName = "go-help-desk-maintenance"

// fenceSQL counts the connections to this database under one application name,
// other than the caller's own. begin and CheckFence both run it, so the fence is
// one definition.
const fenceSQL = `SELECT count(*) FROM pg_stat_activity
	WHERE datname = current_database() AND application_name = $1 AND pid <> pg_backend_pid()`

// queryRower is what a pool and a transaction both answer queries with.
type queryRower interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// connectedCount is the number of connections under appName that fenceSQL finds.
func connectedCount(ctx context.Context, q queryRower, appName string) (int, error) {
	var n int
	if err := q.QueryRowContext(ctx, fenceSQL, appName).Scan(&n); err != nil {
		return 0, fmt.Errorf("checking for a connected server: %w", err)
	}
	return n, nil
}

// begin opens a transaction, takes the start lock and runs the fence. The
// caller commits or rolls back. The fence matters: a server connected under the
// old key would write under it after the commit, and those values would be
// stranded.
//
// fenced names the application names whose connections refuse the command. A
// running server (ServerAppName) always refuses. A server waiting for the
// secrets migration (MaintenanceAppName) refuses only the commands that would
// leave it with values it cannot read: unseal refuses, rotate and adopt do not.
//
// The fence sees only connections open at the moment it runs. A waiting server
// that loses its connection, for up to 60 s while the database is down, is not
// counted; if it reconnects after an unseal has committed, it re-seals the
// values under its own key. So an operator stops the waiting servers before
// unseal-secrets (the rollback steps say so). Closing that window needs a fence
// that outlives a dropped connection, which this version does not have.
func begin(ctx context.Context, db *sql.DB, fenced ...string) (*sql.Tx, *dbgen.Queries, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, nil, fmt.Errorf("beginning secrets command: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock($1)`, lockKey); err != nil {
		_ = tx.Rollback()
		return nil, nil, fmt.Errorf("locking secrets: %w", err)
	}
	for _, name := range fenced {
		n, err := connectedCount(ctx, tx, name)
		if err != nil {
			_ = tx.Rollback()
			return nil, nil, err
		}
		if n == 0 {
			continue
		}
		_ = tx.Rollback()
		if name == MaintenanceAppName {
			return nil, nil, fmt.Errorf("%w (%d connection(s))", ErrWaitingServerConnected, n)
		}
		return nil, nil, fmt.Errorf("%w (%d connection(s))", ErrServerConnected, n)
	}
	return tx, dbgen.New(tx), nil
}

// CheckFence is the read-only form of the fence begin runs: it refuses while a
// running server (ServerAppName) is connected, and not for a waiting one. A
// command calls it before it asks the operator for a secret. begin fences again
// under the start lock, so this is an early refusal, not the guarantee.
func CheckFence(ctx context.Context, db *sql.DB) error {
	n, err := connectedCount(ctx, db, ServerAppName)
	if err != nil {
		return err
	}
	if n > 0 {
		return fmt.Errorf("%w (%d connection(s))", ErrServerConnected, n)
	}
	return nil
}

// CheckRowKeyID returns the key id the check row names, and whether there is a
// row. It reads only. A command uses it to see that a rotation already committed.
func CheckRowKeyID(ctx context.Context, db *sql.DB) (string, bool, error) {
	check, err := dbgen.New(db).GetSecretKeyCheck(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("reading secret key check: %w", err)
	}
	return check.KeyID, true, nil
}

// record writes the audit entry for a secrets command, inside its transaction,
// so an entry never describes a change that did not commit. The entity is the
// instance, which has no row. After holds counts and ids, never a value.
func record(ctx context.Context, q *dbgen.Queries, action string, after map[string]any) error {
	return recordVia(ctx, q, audit.ViaCLI, action, after)
}

// recordSealed writes the secrets_sealed entry a start owes when it sealed
// legacy plaintext (DESIGN 5.2). It is the server's own work, so Via is system.
func recordSealed(ctx context.Context, q *dbgen.Queries, sealed int) error {
	return recordVia(ctx, q, audit.ViaSystem, "secrets_sealed", map[string]any{"sealed": sealed})
}

func recordVia(ctx context.Context, q *dbgen.Queries, via, action string, after map[string]any) error {
	err := auditstore.New(q).Create(ctx, audit.Entry{
		ID:         uuid.New(),
		EntityType: "secrets",
		EntityID:   uuid.Nil,
		Action:     action,
		After:      after,
		CreatedAt:  time.Now(),
		Via:        via,
	})
	if err != nil {
		return fmt.Errorf("writing the %s audit entry: %w", action, err)
	}
	return nil
}
