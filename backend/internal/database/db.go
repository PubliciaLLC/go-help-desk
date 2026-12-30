package database

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
)

// New opens a pgxpool connection to the given database URL, pings it, and
// returns the pool. appName is sent as application_name, so the connection shows
// in pg_stat_activity under the process that holds it. The caller is responsible
// for calling pool.Close().
func New(ctx context.Context, databaseURL, appName string) (*pgxpool.Pool, error) {
	return NewLimited(ctx, databaseURL, appName, 0)
}

// NewLimited is New with at most maxConns connections; zero keeps the pgx
// default.
func NewLimited(ctx context.Context, databaseURL, appName string, maxConns int32) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		return nil, fmt.Errorf("parsing database url: %w", err)
	}
	cfg.ConnConfig.RuntimeParams["application_name"] = appName
	if maxConns > 0 {
		cfg.MaxConns = maxConns
		// A pool_min_conns in the URL is meant for the main pool and must not
		// ask a capped one for more than its cap.
		cfg.MinConns, cfg.MinIdleConns = 0, 0
	}
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("opening database pool: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("pinging database: %w", err)
	}
	return pool, nil
}
