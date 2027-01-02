package atreststore

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/publiciallc/go-help-desk/backend/internal/atrest"
)

// Unseal writes every sealed secret back as plaintext and leaves the unseal
// marker in the check row (no key, no canary). It is the way back to a release
// that does not seal. The marker is what keeps a start from sealing the values
// again: a start waits until adopt-secrets-key. It refuses, and changes nothing,
// when any value does not open under key: restoring some of them would let a
// rollback run with silently broken secrets.
func Unseal(ctx context.Context, db *sql.DB, key *atrest.Key, confirm bool) (UnsealReport, error) {
	return unseal(ctx, db, key, allLocations(), confirm)
}

func unseal(ctx context.Context, db *sql.DB, key *atrest.Key, locs []location, confirm bool) (UnsealReport, error) {
	tx, q, err := begin(ctx, db)
	if err != nil {
		return UnsealReport{}, err
	}
	defer func() { _ = tx.Rollback() }()
	if err := lockCheck(ctx, q); err != nil {
		return UnsealReport{}, err
	}

	type pending struct {
		l     location
		id    string
		plain string
	}
	var todo []pending
	var unreadable []string
	for _, l := range locs {
		vals, err := l.list(ctx, q, true)
		if err != nil {
			return UnsealReport{}, err
		}
		for _, v := range vals {
			if v.kind != sealed {
				continue
			}
			loc := l.prefix + v.id
			plain, err := key.Open(loc, v.env)
			if err != nil {
				unreadable = append(unreadable, loc)
				continue
			}
			todo = append(todo, pending{l: l, id: v.id, plain: plain})
		}
	}
	if len(unreadable) > 0 {
		return UnsealReport{}, fmt.Errorf("%w: %s", ErrUnreadableSecrets, strings.Join(unreadable, ", "))
	}

	for _, p := range todo {
		if err := p.l.restore(ctx, q, p.id, p.plain); err != nil {
			return UnsealReport{}, fmt.Errorf("restoring %s%s: %w", p.l.prefix, p.id, err)
		}
	}
	if err := q.MarkSecretsUnsealed(ctx); err != nil {
		return UnsealReport{}, fmt.Errorf("marking secrets unsealed: %w", err)
	}
	if err := record(ctx, q, "secrets_unsealed", map[string]any{"unsealed": len(todo)}); err != nil {
		return UnsealReport{}, err
	}
	rep := UnsealReport{Unsealed: len(todo)}
	if !confirm {
		return rep, nil
	}
	if err := tx.Commit(); err != nil {
		return UnsealReport{}, fmt.Errorf("committing unseal: %w", err)
	}
	rep.Applied = true
	return rep, nil
}
