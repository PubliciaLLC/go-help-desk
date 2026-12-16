package database_test

import (
	"context"
	"testing"

	"github.com/golang-migrate/migrate/v4"
	"github.com/golang-migrate/migrate/v4/source/iofs"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database"
	"github.com/publiciallc/go-help-desk/backend/internal/database/userstore"
	"github.com/publiciallc/go-help-desk/backend/internal/dbgen"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// The Fable N1 reproduction, from legacy data. Before 000090 a legacy
// administrator 'Boss@Example.com' and a federated subject moving to
// 'boss@example.com' were two different addresses to the unique index, so the
// sync wrote a second live row on one address. After the migration the legacy
// row is lower case, the index sees one address, and the sync is ErrEmailTaken.
func TestMigration090_N1FromLegacyData(t *testing.T) {
	ctx := context.Background()
	dsn := scratchDatabase(t)
	src, err := iofs.New(database.MigrationFiles(), ".")
	require.NoError(t, err)
	m, err := migrate.NewWithSourceInstance("iofs", src, database.MigrateURL(dsn))
	require.NoError(t, err)
	require.NoError(t, m.Migrate(89))
	_, _ = m.Close()

	pool, err := database.New(ctx, dsn, "go-help-desk-test")
	require.NoError(t, err)
	defer pool.Close()
	db := stdlib.OpenDBFromPool(pool)
	admin, mover := uuid.New(), uuid.New()
	_, err = db.ExecContext(ctx, `INSERT INTO users (id, email, display_name, role, password_hash) VALUES ($1, 'Boss@Example.com', 'Boss', 'admin', 'x')`, admin)
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, `INSERT INTO users (id, email, display_name, role, oidc_subject) VALUES ($1, 'mover@example.com', 'Mover', 'user', 'sub-1')`, mover)
	require.NoError(t, err)

	_, err = database.MigrateReport(ctx, database.MigrateURL(dsn))
	require.NoError(t, err)

	store := userstore.New(dbgen.New(db))
	require.ErrorIs(t, store.SyncFederated(ctx, mover, "boss@example.com", "Mover"), user.ErrEmailTaken)

	var n int
	require.NoError(t, db.QueryRowContext(ctx, `SELECT count(*) FROM users WHERE lower(email) = 'boss@example.com' AND deleted_at IS NULL`).Scan(&n))
	require.Equal(t, 1, n, "exactly one live row holds the address")
	var email string
	require.NoError(t, db.QueryRowContext(ctx, `SELECT email FROM users WHERE id = $1`, admin).Scan(&email))
	require.Equal(t, "boss@example.com", email)
}
