package atreststore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/publiciallc/go-help-desk/backend/internal/atrest"
	"github.com/publiciallc/go-help-desk/backend/internal/dbgen"
)

// Adopt makes key the one the database is sealed under, after the key it
// replaces is lost. Every stored value that key cannot open is cleared, with
// whatever depends on it (see location.discard); values it can open are left
// alone. With confirm false the report lists what would be cleared, and nothing
// changes.
func Adopt(ctx context.Context, db *sql.DB, key *atrest.Key, confirm bool) (AdoptReport, error) {
	return adopt(ctx, db, key, allLocations(), confirm)
}

func adopt(ctx context.Context, db *sql.DB, key *atrest.Key, locs []location, confirm bool) (AdoptReport, error) {
	tx, q, err := begin(ctx, db, ServerAppName)
	if err != nil {
		return AdoptReport{}, err
	}
	defer func() { _ = tx.Rollback() }()

	check, err := q.GetSecretKeyCheck(ctx)
	hasRow := err == nil
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return AdoptReport{}, fmt.Errorf("reading secret key check: %w", err)
	}
	if hasRow {
		if _, err := key.Open(canaryLocation, check.Canary); err == nil {
			return AdoptReport{}, ErrNothingToAdopt
		}
	}

	var rep AdoptReport
	for _, l := range locs {
		vals, err := l.list(ctx, q, true)
		if err != nil {
			return AdoptReport{}, err
		}
		for _, v := range vals {
			if v.kind != sealed {
				continue
			}
			loc := l.prefix + v.id
			if _, err := key.Open(loc, v.env); err == nil {
				continue
			}
			if err := l.discard(ctx, q, v.id); err != nil {
				return AdoptReport{}, fmt.Errorf("clearing %s: %w", loc, err)
			}
			rep.Discarded = append(rep.Discarded, loc)
		}
	}

	// Plaintext left in a column is sealed under the key that now applies.
	var sr Report
	if err := sealLocations(ctx, q, key, locs, &sr); err != nil {
		return AdoptReport{}, err
	}
	if len(sr.Unreadable) > 0 {
		return AdoptReport{}, fmt.Errorf("%w: %v", ErrUnreadableSecrets, sr.Unreadable)
	}
	rep.Sealed = sr.Sealed

	if err := writeAdoptedCheck(ctx, q, key, hasRow); err != nil {
		return AdoptReport{}, err
	}
	if err := record(ctx, q, "secrets_key_adopted", map[string]any{
		"discarded": rep.Discarded,
		"sealed":    rep.Sealed,
	}); err != nil {
		return AdoptReport{}, err
	}
	if !confirm {
		return rep, nil
	}
	if err := tx.Commit(); err != nil {
		return AdoptReport{}, fmt.Errorf("committing adoption: %w", err)
	}
	rep.Applied = true
	return rep, nil
}

// writeAdoptedCheck puts a canary under key: a rekey when the row exists, an
// insert when it does not. Adoption is not a rotation, so rotated_at is kept.
func writeAdoptedCheck(ctx context.Context, q *dbgen.Queries, key *atrest.Key, hasRow bool) error {
	canary, err := key.Seal(canaryLocation, canaryPlain)
	if err != nil {
		return fmt.Errorf("sealing key check canary: %w", err)
	}
	if hasRow {
		err = q.RekeySecretKeyCheck(ctx, dbgen.RekeySecretKeyCheckParams{KeyID: key.ID(), Canary: canary})
	} else {
		err = q.InsertSecretKeyCheck(ctx, dbgen.InsertSecretKeyCheckParams{KeyID: key.ID(), Canary: canary})
	}
	if err != nil {
		return fmt.Errorf("writing secret key check: %w", err)
	}
	return nil
}
