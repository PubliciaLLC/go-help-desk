package database_test

import (
	"context"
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
