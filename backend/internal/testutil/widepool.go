package testutil

import (
	"context"
	"database/sql"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
)

// WidePool is a second pool on db's database, with room for a test that holds
// one transaction open while another connection runs a query and a third polls
// pg_locks. The default pool is sized to the CPU count, which is too small for
// that when a test runs on a two-CPU machine.
func WidePool(t testing.TB, db *DB) *sql.DB {
	t.Helper()
	cfg := db.Pool.Config().Copy()
	cfg.MaxConns = 8
	cfg.MinConns = 0
	pool, err := pgxpool.NewWithConfig(context.Background(), cfg)
	if err != nil {
		t.Fatalf("opening wide pool: %v", err)
	}
	t.Cleanup(pool.Close)
	return stdlib.OpenDBFromPool(pool)
}
