package database

import (
	"context"
	"database/sql"
	"strings"
	"testing"

	"github.com/golang-migrate/migrate/v4"
	"github.com/golang-migrate/migrate/v4/source/iofs"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// migrateTo brings a scratch database to version v with golang-migrate, the
// way a 1.3.0 beta install sits before 000090.
func migrateTo(t *testing.T, dsn string, v uint) {
	t.Helper()
	src, err := iofs.New(MigrationFiles(), ".")
	require.NoError(t, err)
	m, err := migrate.NewWithSourceInstance("iofs", src, MigrateURL(dsn))
	require.NoError(t, err)
	require.NoError(t, m.Migrate(v))
	_, _ = m.Close()
}

func openScratch(t *testing.T, dsn string) *sql.DB {
	t.Helper()
	db, err := sql.Open("pgx", dsn)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func insertUser(t *testing.T, db *sql.DB, email string, deleted bool) {
	t.Helper()
	_, err := db.Exec(`INSERT INTO users (id, email, display_name, role) VALUES ($1, $2, 'x', 'user')`, uuid.New(), email)
	require.NoError(t, err)
	if deleted {
		_, err = db.Exec(`UPDATE users SET deleted_at = now() WHERE email = $1`, email)
		require.NoError(t, err)
	}
}

func versionOf(t *testing.T, db *sql.DB) (v int, dirty bool) {
	t.Helper()
	require.NoError(t, db.QueryRow(`SELECT version, dirty FROM schema_migrations`).Scan(&v, &dirty))
	return v, dirty
}

// Two live accounts on one address in other capitals stop an upgrade across
// 000090 BEFORE golang-migrate marks anything: the database is left at 89 and
// not dirty, so the operator fixes the data and starts again, with no hand edit
// of schema_migrations.
func TestMigrate_RefusesLiveCaseTwinsBeforeTouchingAnything(t *testing.T) {
	dsn := scratchMigrateDB(t)
	migrateTo(t, dsn, 89)
	db := openScratch(t, dsn)
	insertUser(t, db, "Boss@Example.com", false)
	insertUser(t, db, "boss@example.com", false)
	insertUser(t, db, "Other@Example.com", false)
	insertUser(t, db, "OTHER@example.com", true) // a deleted twin is not counted

	_, err := migrateReport(context.Background(), MigrationFiles(), MigrateURL(dsn))
	require.Error(t, err)
	require.Contains(t, err.Error(), "email-twins")
	require.Contains(t, err.Error(), "Nothing was changed")
	require.Contains(t, err.Error(), "1 email address")

	v, dirty := versionOf(t, db)
	require.Equal(t, 89, v)
	require.False(t, dirty, "the refusal comes before the migrator writes a version")
	var n int
	require.NoError(t, db.QueryRow(`SELECT count(*) FROM users WHERE email IN ('Boss@Example.com', 'boss@example.com', 'Other@Example.com', 'OTHER@example.com')`).Scan(&n))
	require.Equal(t, 4, n, "no row was touched")
}

// Only deleted twins: they do not block, and 000090 retires them.
func TestMigrate_DeletedTwinsDoNotBlock(t *testing.T) {
	dsn := scratchMigrateDB(t)
	migrateTo(t, dsn, 89)
	db := openScratch(t, dsn)
	insertUser(t, db, "Gone@Example.com", true)
	insertUser(t, db, "gone@example.com", true)

	got, err := migrateReport(context.Background(), MigrationFiles(), MigrateURL(dsn))
	require.NoError(t, err)
	require.Equal(t, uint(89), got.From)
	require.GreaterOrEqual(t, got.To, uint(90))
	var n int
	require.NoError(t, db.QueryRow(`SELECT count(*) FROM users WHERE email = 'gone@example.com'`).Scan(&n))
	require.Equal(t, 1, n)
	require.NoError(t, db.QueryRow(`SELECT count(*) FROM users WHERE email LIKE 'deleted-%@invalid'`).Scan(&n))
	require.Equal(t, 1, n)
}

// The twin check runs only while 000090 is pending: a build whose newest
// migration is 89 does not look, and a database already at 90 cannot hold twins.
func TestMigrate_TwinCheckOnlyWhen090IsPending(t *testing.T) {
	dsn := scratchMigrateDB(t)
	migrateTo(t, dsn, 89)
	db := openScratch(t, dsn)
	insertUser(t, db, "Boss@Example.com", false)
	insertUser(t, db, "boss@example.com", false)

	got, err := migrateReport(context.Background(), olderMigrationFiles(t, 89), MigrateURL(dsn))
	require.NoError(t, err, "a build that does not carry 000090 has nothing to refuse")
	require.Equal(t, uint(89), got.To)

	// And the full build with no twins goes through.
	_, err = db.Exec(`DELETE FROM users WHERE email = 'boss@example.com'`)
	require.NoError(t, err)
	got, err = migrateReport(context.Background(), MigrationFiles(), MigrateURL(dsn))
	require.NoError(t, err)
	require.GreaterOrEqual(t, got.To, uint(90))
	var email string
	require.NoError(t, db.QueryRow(`SELECT email FROM users`).Scan(&email))
	require.Equal(t, strings.ToLower(email), email)
}
