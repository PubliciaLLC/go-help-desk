package database

import (
	"errors"

	"github.com/jackc/pgx/v5/pgconn"
)

// IsConstraint reports whether err is Postgres refusing a write with this
// SQLSTATE on the constraint called name. It reads the typed error, never
// err.Error()'s text: the text is localised and can change under a wrapper
// (#195).
func IsConstraint(err error, code, name string) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == code && pgErr.ConstraintName == name
}
