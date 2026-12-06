// Package atreststore is the start-time guard for secrets at rest. At each start
// it checks that this process's SESSION_SECRET opens the stored secrets, using
// the secret_key_check row, and refuses to start when it does not and something
// would be lost by carrying on.
package atreststore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/publiciallc/go-help-desk/backend/internal/atrest"
	"github.com/publiciallc/go-help-desk/backend/internal/dbgen"
)

const (
	// lockKey serialises starts, so replicas that boot together write one canary.
	lockKey = 7706601

	canaryPlain    = "ghd key check"
	canaryLocation = "secret_key_check/canary"
)

// Report says what a start did to the check row.
type Report struct {
	KeyID   string // the key this start runs under
	Created bool   // the check row did not exist and was written
	Rekeyed bool   // the row named another key, and no stored value was sealed under it
}

// location is one place secrets are stored. query returns the stored text of
// each row there; a value that is not a text envelope is ignored.
type location struct {
	name  string
	query string
}

// Open checks the check row against key and, when nothing would be lost,
// brings the row up to date. It runs in one transaction under an advisory lock.
// It refuses, and writes nothing, when the row does not open under key, or when
// a stored value is sealed under another key.
func Open(ctx context.Context, db *sql.DB, key *atrest.Key) (Report, error) {
	return open(ctx, db, key, nil)
}

// open is Open with the stored locations to scan. Locations are added as each
// kind of secret starts to be sealed.
func open(ctx context.Context, db *sql.DB, key *atrest.Key, locs []location) (Report, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return Report{}, fmt.Errorf("beginning secrets check: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock($1)`, lockKey); err != nil {
		return Report{}, fmt.Errorf("locking secrets check: %w", err)
	}

	q := dbgen.New(tx)
	rep := Report{KeyID: key.ID()}
	stored, err := q.GetSecretKeyCheck(ctx)
	hasRow := err == nil
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return Report{}, fmt.Errorf("reading secret key check: %w", err)
	}

	if hasRow && stored.KeyID == key.ID() {
		if err := checkCanary(key, stored.Canary); err != nil {
			return Report{}, err
		}
		return rep, commit(tx)
	}

	foreign, found, err := foreignKeyID(ctx, tx, key.ID(), locs)
	if err != nil {
		return Report{}, err
	}
	if found {
		named := foreign
		if hasRow {
			named = stored.KeyID
		}
		return Report{}, mismatchError(named, key.ID())
	}

	canary, err := key.Seal(canaryLocation, canaryPlain)
	if err != nil {
		return Report{}, fmt.Errorf("sealing key check canary: %w", err)
	}
	if hasRow {
		err = q.RekeySecretKeyCheck(ctx, dbgen.RekeySecretKeyCheckParams{KeyID: key.ID(), Canary: canary})
		rep.Rekeyed = true
	} else {
		err = q.InsertSecretKeyCheck(ctx, dbgen.InsertSecretKeyCheckParams{KeyID: key.ID(), Canary: canary})
		rep.Created = true
	}
	if err != nil {
		return Report{}, fmt.Errorf("writing secret key check: %w", err)
	}
	return rep, commit(tx)
}

func commit(tx *sql.Tx) error {
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("committing secrets check: %w", err)
	}
	return nil
}

// checkCanary requires the canary to open under key as the canary plaintext. A
// failure means the check row was changed or damaged, not that the secret is
// wrong: a wrong secret is handled by the key id comparison above.
func checkCanary(key *atrest.Key, canary string) error {
	got, err := key.Open(canaryLocation, canary)
	if err != nil || got != canaryPlain {
		return errors.New("the secret_key_check row does not open under this SESSION_SECRET: " +
			"it was changed or damaged. Nothing was changed. Restore the database from a backup, " +
			"or run `server adopt-secrets-key` (it lists what it would discard first)")
	}
	return nil
}

// foreignKeyID returns the key id of the first stored value sealed under a key
// other than current. Values that are not v1 envelopes are not counted: they are
// unreadable, not sealed under another key, and must not block a start forever.
func foreignKeyID(ctx context.Context, tx *sql.Tx, current string, locs []location) (string, bool, error) {
	for _, l := range locs {
		vals, err := storedValues(ctx, tx, l.query)
		if err != nil {
			return "", false, fmt.Errorf("reading stored %s: %w", l.name, err)
		}
		for _, v := range vals {
			if id, ok := atrest.KeyIDOf(v); ok && id != current {
				return id, true, nil
			}
		}
	}
	return "", false, nil
}

func storedValues(ctx context.Context, tx *sql.Tx, query string) ([]string, error) {
	rows, err := tx.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var v sql.NullString
		if err := rows.Scan(&v); err != nil {
			return nil, err
		}
		if v.Valid {
			out = append(out, v.String)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// mismatchError names the two key ids, never a secret. It is the message an
// operator reads on a refused start, so it names the commands that fix it.
func mismatchError(stored, current string) error {
	return fmt.Errorf("SESSION_SECRET does not open this database's stored secrets "+
		"(stored key id %s, this SESSION_SECRET's key id %s). Nothing was changed. "+
		"If SESSION_SECRET was changed by mistake, set it back. To change it on purpose, run "+
		"`server rotate-secrets` with SESSION_SECRET set to the new value and SESSION_SECRET_PREVIOUS "+
		"to the old one. If the old value is lost, run `server adopt-secrets-key`, which discards "+
		"the stored secrets that cannot be read (it lists them first)",
		stored, current)
}
