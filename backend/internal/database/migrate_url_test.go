package database_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database"
)

// pool_* parameters belong to pgxpool; the migrator's plain connection would
// send them to Postgres, which refuses them.
func TestMigrateURL(t *testing.T) {
	tests := []struct{ name, in, want string }{
		{"no query", "postgres://u:p@h:5432/db", "pgx5://u:p@h:5432/db"},
		{"only pool parameters", "postgres://u:p@h/db?pool_max_conns=20&pool_min_conns=2", "pgx5://u:p@h/db"},
		{"mixed", "postgres://u:p@h/db?pool_max_conns=20&sslmode=disable&pool_min_conns=2", "pgx5://u:p@h/db?sslmode=disable"},
		{"postgresql scheme", "postgresql://u:p@h/db?sslmode=disable&pool_max_conns=3", "pgx5://u:p@h/db?sslmode=disable"},
		{"already pgx5", "pgx5://u:p@h/db?pool_max_conns=3", "pgx5://u:p@h/db"},
		{"encoded password untouched", "postgres://u:a%26b@h/db?password=c%26pool_d&pool_max_conns=3", "pgx5://u:a%26b@h/db?password=c%26pool_d"},
		{"not a URL", "host=h dbname=db", "host=h dbname=db"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.Equal(t, tt.want, database.MigrateURL(tt.in))
		})
	}
}
