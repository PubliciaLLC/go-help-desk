package database_test

import (
	"context"
	"github.com/publiciallc/go-help-desk/backend/internal/testutil/dbenv"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database"
)

// New names the connection, so a command can see which other processes share
// the database (application_name in pg_stat_activity).
func TestNew_SetsApplicationName(t *testing.T) {
	dsn := dbenv.URL(t)
	ctx := context.Background()
	pool, err := database.New(ctx, dsn, "go-help-desk-appname-test")
	require.NoError(t, err)
	defer pool.Close()

	var name string
	require.NoError(t, pool.QueryRow(ctx, `SELECT current_setting('application_name')`).Scan(&name))
	require.Equal(t, "go-help-desk-appname-test", name)
}
