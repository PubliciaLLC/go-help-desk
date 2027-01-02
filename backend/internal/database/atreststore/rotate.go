package atreststore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/publiciallc/go-help-desk/backend/internal/atrest"
	"github.com/publiciallc/go-help-desk/backend/internal/dbgen"
)

// Rotate moves every sealed secret from oldKey to newKey. With confirm false it
// does everything inside the transaction and then rolls it back, so the report
// says what it would do and nothing changes.
func Rotate(ctx context.Context, db *sql.DB, oldKey, newKey *atrest.Key, confirm bool) (RotateReport, error) {
	return rotate(ctx, db, oldKey, newKey, allLocations(), confirm, nil)
}

// rotate is Rotate with the locations and a step hook for the tests: step runs
// after each write with the number written so far, and an error from it stops
// the rotation. The whole rotation is one transaction, so a stop changes nothing.
func rotate(ctx context.Context, db *sql.DB, oldKey, newKey *atrest.Key, locs []location, confirm bool, step func(written int) error) (RotateReport, error) {
	tx, q, err := begin(ctx, db)
	if err != nil {
		return RotateReport{}, err
	}
	defer func() { _ = tx.Rollback() }()

	// The check row first: a save in flight finishes before the values are
	// listed, and a save that starts after waits for this rotation.
	check, err := q.GetSecretKeyCheckForUpdate(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return RotateReport{}, ErrNoCheck
	}
	if err != nil {
		return RotateReport{}, fmt.Errorf("reading secret key check: %w", err)
	}
	// Idempotent: a rerun after a success, or after a crash past the commit,
	// finds the check row already under the new key.
	if check.KeyID == newKey.ID() {
		return RotateReport{Current: true}, nil
	}
	if check.KeyID == "" {
		return RotateReport{}, ErrUnsealed
	}
	if check.KeyID != oldKey.ID() {
		return RotateReport{}, ErrNeitherKey
	}
	if _, err := oldKey.Open(canaryLocation, check.Canary); err != nil {
		return RotateReport{}, ErrNeitherKey
	}

	rep := RotateReport{ByLocation: map[string]int{}}
	written := 0
	for _, l := range locs {
		vals, err := l.list(ctx, q, true)
		if err != nil {
			return RotateReport{}, err
		}
		for _, v := range vals {
			loc := l.prefix + v.id
			var plain string
			switch v.kind {
			case unset:
				continue
			case plaintext:
				plain = v.plain
				rep.Sealed++
			case sealed:
				switch id, _ := atrest.KeyIDOf(v.env); id {
				case newKey.ID():
					// Already under the new key: leave the bytes alone, but a value
					// that does not open even so is reported.
					if _, err := newKey.Open(loc, v.env); err != nil {
						rep.Unreadable = append(rep.Unreadable, loc)
					}
					continue
				case oldKey.ID():
					p, err := oldKey.Open(loc, v.env)
					if err != nil {
						rep.Unreadable = append(rep.Unreadable, loc)
						continue
					}
					plain = p
					rep.Rotated++
				default:
					rep.Unreadable = append(rep.Unreadable, loc)
					continue
				}
			}
			env, err := newKey.Seal(loc, plain)
			if err != nil {
				return RotateReport{}, fmt.Errorf("sealing %s: %w", loc, err)
			}
			if err := l.write(ctx, q, v.id, env); err != nil {
				return RotateReport{}, fmt.Errorf("storing %s: %w", loc, err)
			}
			written++
			rep.ByLocation[l.prefix]++
			if step != nil {
				if err := step(written); err != nil {
					return RotateReport{}, fmt.Errorf("rotating %s: %w", loc, err)
				}
			}
		}
	}

	if err := writeRotatedCheck(ctx, q, newKey); err != nil {
		return RotateReport{}, err
	}
	if err := record(ctx, q, "secrets_rotated", map[string]any{
		"rotated":    rep.Rotated,
		"sealed":     rep.Sealed,
		"unreadable": len(rep.Unreadable),
		"locations":  rep.ByLocation,
	}); err != nil {
		return RotateReport{}, err
	}
	if !confirm {
		return rep, nil
	}
	if err := tx.Commit(); err != nil {
		return RotateReport{}, fmt.Errorf("committing rotation: %w", err)
	}
	rep.Applied = true
	return rep, nil
}

// writeRotatedCheck makes the check row name key, with a canary under it.
func writeRotatedCheck(ctx context.Context, q *dbgen.Queries, key *atrest.Key) error {
	canary, err := key.Seal(canaryLocation, canaryPlain)
	if err != nil {
		return fmt.Errorf("sealing key check canary: %w", err)
	}
	if err := q.RotateSecretKeyCheck(ctx, dbgen.RotateSecretKeyCheckParams{KeyID: key.ID(), Canary: canary}); err != nil {
		return fmt.Errorf("writing secret key check: %w", err)
	}
	return nil
}
