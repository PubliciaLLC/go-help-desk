package database_test

import (
	"errors"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/publiciallc/go-help-desk/backend/internal/database"
)

func TestIsConstraint(t *testing.T) {
	dup := &pgconn.PgError{Code: "23505", ConstraintName: "groups_name_key"}
	cases := []struct {
		name string
		err  error
		want bool
	}{
		{"exact", dup, true},
		{"wrapped", fmt.Errorf("creating group: %w", dup), true},
		{"other code", &pgconn.PgError{Code: "23503", ConstraintName: "groups_name_key"}, false},
		{"other constraint", &pgconn.PgError{Code: "23505", ConstraintName: "statuses_name_key"}, false},
		{"not a Postgres error", errors.New(`23505 "groups_name_key"`), false},
		{"nil", nil, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := database.IsConstraint(tc.err, "23505", "groups_name_key"); got != tc.want {
				t.Errorf("IsConstraint(%v) = %v, want %v", tc.err, got, tc.want)
			}
		})
	}
}
