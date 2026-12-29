package database_test

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database"
	"github.com/publiciallc/go-help-desk/backend/internal/testutil/dbenv"
)

// TestNewLimited_CapsTheConnectionsAndNamesThem: the maintenance pool holds one
// connection, and it is named, so the fence can tell it from a running server.
func TestNewLimited_CapsTheConnectionsAndNamesThem(t *testing.T) {
	ctx := context.Background()
	pool, err := database.NewLimited(ctx, dbenv.URL(t), "go-help-desk-maintenance", 1)
	require.NoError(t, err)
	defer pool.Close()

	require.Equal(t, int32(1), pool.Config().MaxConns)
	var name string
	require.NoError(t, pool.QueryRow(ctx, `SHOW application_name`).Scan(&name))
	require.Equal(t, "go-help-desk-maintenance", name)
}

// An operator's pool_min_conns must not ask a capped pool for more than its cap.
func TestNewLimited_CapOverridesMinimumsInTheURL(t *testing.T) {
	dsn := dbenv.URL(t)
	sep := "?"
	if strings.Contains(dsn, "?") {
		sep = "&"
	}
	pool, err := database.NewLimited(context.Background(), dsn+sep+"pool_min_conns=5&pool_min_idle_conns=5",
		"go-help-desk-maintenance", 1)
	require.NoError(t, err)
	defer pool.Close()

	require.Equal(t, int32(1), pool.Config().MaxConns)
	require.Zero(t, pool.Config().MinConns)
	require.Zero(t, pool.Config().MinIdleConns)
}
