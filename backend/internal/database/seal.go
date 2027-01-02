package database

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/publiciallc/go-help-desk/backend/internal/atrest"
	"github.com/publiciallc/go-help-desk/backend/internal/dbgen"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
)

// SealSecret seals plain under k for the transaction q runs in. Empty stays
// empty (unset). It share-locks the check row until that transaction ends, so
// the key cannot change between the check and the commit. Call it before the
// transaction locks a secret's own row. A missing check row refuses: a server
// always has one, because the start writes it before any store is built.
func SealSecret(ctx context.Context, q *dbgen.Queries, k *atrest.Key, location, plain string) (string, error) {
	if plain == "" {
		return "", nil
	}
	if k == nil {
		return "", fmt.Errorf("sealing %s: %w", location, admin.ErrSecretKeyMissing)
	}
	id, err := q.LockSecretKeyCheck(ctx)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("reading secret key check: %w", err)
	}
	if id != k.ID() {
		return "", fmt.Errorf("sealing %s: %w", location, admin.ErrSecretKeyChanged)
	}
	return k.Seal(location, plain)
}
