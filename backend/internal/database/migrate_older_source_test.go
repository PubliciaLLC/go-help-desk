package database

import (
	"context"
	"database/sql"
	"io/fs"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/golang-migrate/migrate/v4"
	"github.com/golang-migrate/migrate/v4/source/iofs"
	"github.com/google/uuid"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/stretchr/testify/require"
)

// A binary older than the schema it finds must not start on it. golang-migrate
// alone would accept it: with no file for the database's version it reports
// ErrNoChange, so a 1.2 build could run against a 1.3 schema that holds sealed
// secrets. The source here is the 1.2 one: the files up to version 76.
func TestMigrate_OlderSourceRefusesNewerSchema(t *testing.T) {
	dsn := scratchMigrateDB(t)

	full, err := iofs.New(MigrationFiles(), ".")
	require.NoError(t, err)
	m, err := migrate.NewWithSourceInstance("iofs", full, MigrateURL(dsn))
	require.NoError(t, err)
	require.NoError(t, m.Up())
	_, _ = m.Close()

	older := olderMigrationFiles(t, 76)
	_, err = migrateReport(context.Background(), older, MigrateURL(dsn))
	require.Error(t, err, "a build that knows 76 must refuse a database at 77")
	require.Contains(t, err.Error(), "77")
	require.Contains(t, err.Error(), "76")
}

// The same build still starts on its own schema.
func TestMigrate_OlderSourceAcceptsItsOwnSchema(t *testing.T) {
	dsn := scratchMigrateDB(t)
	got, err := migrateReport(context.Background(), MigrationFiles(), MigrateURL(dsn))
	require.NoError(t, err)
	require.Equal(t, uint(0), got.From)
	_, err = migrateReport(context.Background(), MigrationFiles(), MigrateURL(dsn))
	require.NoError(t, err)
}

// olderMigrationFiles is the embedded set with every file above version max
// left out: the source an older build carries.
func olderMigrationFiles(t *testing.T, max uint) fs.FS {
	t.Helper()
	out := fstest.MapFS{}
	entries, err := fs.ReadDir(MigrationFiles(), ".")
	require.NoError(t, err)
	for _, e := range entries {
		v, err := strconv.ParseUint(strings.SplitN(e.Name(), "_", 2)[0], 10, 32)
		require.NoError(t, err)
		if uint(v) > max {
			continue
		}
		b, err := fs.ReadFile(MigrationFiles(), e.Name())
		require.NoError(t, err)
		out[e.Name()] = &fstest.MapFile{Data: b}
	}
	return out
}

// scratchMigrateDB is an empty database of its own, dropped at cleanup. Skipped
// without TEST_DATABASE_URL, like every database test.
func scratchMigrateDB(t *testing.T) string {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set — skipping integration test")
	}
	name := "ghd_olderbin_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
	admin, err := sql.Open("pgx", dsn)
	require.NoError(t, err)
	_, err = admin.Exec("CREATE DATABASE " + name)
	require.NoError(t, err)
	t.Cleanup(func() {
		_, _ = admin.Exec("DROP DATABASE IF EXISTS " + name + " WITH (FORCE)")
		_ = admin.Close()
	})
	u, err := url.Parse(dsn)
	require.NoError(t, err)
	u.Path = "/" + name
	return u.String()
}
