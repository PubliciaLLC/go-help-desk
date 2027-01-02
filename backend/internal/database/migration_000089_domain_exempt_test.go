package database_test

import (
	"context"
	"database/sql"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

const migrationDomainExemptUp = "migrations/000089_admin_domain_exemption.up.sql"

// preDomainExempt puts users into the shape it had before 000089, as a TEMP
// table that shadows the real one for this transaction (an ALTER TABLE on the
// real one holds an exclusive lock other packages would deadlock on).
func preDomainExempt(t *testing.T, ctx context.Context, tx *sql.Tx) {
	t.Helper()
	for _, stmt := range []string{
		`CREATE TEMP TABLE users (LIKE public.users INCLUDING DEFAULTS) ON COMMIT DROP`,
		`ALTER TABLE pg_temp.users DROP COLUMN domain_exempt`,
	} {
		_, err := tx.ExecContext(ctx, stmt)
		require.NoError(t, err)
	}
}

func seedRole089(t *testing.T, ctx context.Context, tx *sql.Tx, role string, deleted bool) uuid.UUID {
	t.Helper()
	id := uuid.New()
	_, err := tx.ExecContext(ctx, `INSERT INTO users (id, email, display_name, role, password_hash)
		VALUES ($1, $2, 'u', $3, 'hash')`, id, id.String()+"@test.local", role)
	require.NoError(t, err)
	if deleted {
		_, err = tx.ExecContext(ctx, `UPDATE users SET deleted_at = now() WHERE id = $1`, id)
		require.NoError(t, err)
	}
	return id
}

func exempt089(t *testing.T, ctx context.Context, tx *sql.Tx, id uuid.UUID) bool {
	t.Helper()
	var b bool
	require.NoError(t, tx.QueryRowContext(ctx, `SELECT domain_exempt FROM users WHERE id = $1`, id).Scan(&b))
	return b
}

// Administrators that exist when 000089 runs are exempt from the allowed-domain
// list (owner ruling: the list now applies to every SSO sign-in); nobody else is.
// A fresh install migrates with an empty users table, so the /setup
// administrator, created later, takes the column default and is not.
func TestMigration000089_ExemptsExistingAdministrators(t *testing.T) {
	t.Run("upgrade", func(t *testing.T) {
		db, closeDB := testutil.NewDB(t)
		defer closeDB()
		ctx := context.Background()
		tx, err := db.SQL.BeginTx(ctx, nil)
		require.NoError(t, err)
		defer func() { _ = tx.Rollback() }()
		preDomainExempt(t, ctx, tx)
		admin := seedRole089(t, ctx, tx, "admin", false)
		goneAdmin := seedRole089(t, ctx, tx, "admin", true)
		staff := seedRole089(t, ctx, tx, "staff", false)
		person := seedRole089(t, ctx, tx, "user", false)

		execMigrationFile(t, ctx, tx, migrationDomainExemptUp, nil)

		require.True(t, exempt089(t, ctx, tx, admin), "an administrator that existed at upgrade")
		require.True(t, exempt089(t, ctx, tx, goneAdmin), "a deleted one comes back as it was")
		require.False(t, exempt089(t, ctx, tx, staff))
		require.False(t, exempt089(t, ctx, tx, person))
	})

	t.Run("fresh install", func(t *testing.T) {
		db, closeDB := testutil.NewDB(t)
		defer closeDB()
		ctx := context.Background()
		tx, err := db.SQL.BeginTx(ctx, nil)
		require.NoError(t, err)
		defer func() { _ = tx.Rollback() }()
		preDomainExempt(t, ctx, tx)

		execMigrationFile(t, ctx, tx, migrationDomainExemptUp, nil)

		// The first administrator, made at /setup after the migration, and an
		// administrator made by an insert that does not name the column.
		first := seedRole089(t, ctx, tx, "admin", false)
		require.False(t, exempt089(t, ctx, tx, first))
	})
}

// Only an administrator can hold the flag, and the database says so.
func TestDomainExemptCheck(t *testing.T) {
	db, closeDB := testutil.NewDB(t)
	defer closeDB()
	ctx := context.Background()
	tx, err := db.SQL.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()

	admin := seedRole089(t, ctx, tx, "admin", false)
	staff := seedRole089(t, ctx, tx, "staff", false)

	_, err = tx.ExecContext(ctx, `UPDATE users SET domain_exempt = TRUE WHERE id = $1`, admin)
	require.NoError(t, err, "an administrator may hold it")

	_, err = tx.ExecContext(ctx, `SAVEPOINT s`)
	require.NoError(t, err)
	_, err = tx.ExecContext(ctx, `UPDATE users SET domain_exempt = TRUE WHERE id = $1`, staff)
	var pgErr *pgconn.PgError
	require.ErrorAs(t, err, &pgErr)
	require.Equal(t, "23514", pgErr.Code)
	require.Equal(t, "users_domain_exempt_admin_only", pgErr.ConstraintName)
	_, err = tx.ExecContext(ctx, `ROLLBACK TO SAVEPOINT s`)
	require.NoError(t, err)

	// Demoting without clearing is refused too: nothing can leave a staff row exempt.
	_, err = tx.ExecContext(ctx, `UPDATE users SET role = 'staff' WHERE id = $1`, admin)
	require.ErrorAs(t, err, &pgErr)
	require.Equal(t, "users_domain_exempt_admin_only", pgErr.ConstraintName)
}
