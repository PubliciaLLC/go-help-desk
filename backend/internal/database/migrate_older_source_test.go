package database

import (
	"context"
	"database/sql"
	"github.com/publiciallc/go-help-desk/backend/internal/testutil/dbenv"
	"io/fs"
	"net/url"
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

// A binary older than the schema it finds must not start on it. The source here
// is the one before the newest migration: every file but the newest version's.
func TestMigrate_OlderSourceRefusesNewerSchema(t *testing.T) {
	dsn := scratchMigrateDB(t)

	full, err := iofs.New(MigrationFiles(), ".")
	require.NoError(t, err)
	m, err := migrate.NewWithSourceInstance("iofs", full, MigrateURL(dsn))
	require.NoError(t, err)
	require.NoError(t, m.Up())
	_, _ = m.Close()

	newest, err := latestVersion(MigrationFiles())
	require.NoError(t, err)
	older := olderMigrationFiles(t, newest-1)
	known, err := latestVersion(older)
	require.NoError(t, err)
	atNewest, atKnown := strconv.FormatUint(uint64(newest), 10), strconv.FormatUint(uint64(known), 10)

	// The guard that matters is golang-migrate's own: Up on the older source
	// must fail, and must not report ErrNoChange.
	oldSrc, err := iofs.New(older, ".")
	require.NoError(t, err)
	om, err := migrate.NewWithSourceInstance("iofs", oldSrc, MigrateURL(dsn))
	require.NoError(t, err)
	upErr := om.Up()
	_, _ = om.Close()
	require.Error(t, upErr, "golang-migrate refuses a database at a version the source has no file for")
	require.NotErrorIs(t, upErr, migrate.ErrNoChange)
	require.Contains(t, upErr.Error(), atNewest)

	// The build's own check names both versions before it touches anything.
	_, err = migrateReport(context.Background(), older, MigrateURL(dsn))
	require.Error(t, err, "a build that knows %s must refuse a database at %s", atKnown, atNewest)
	require.Contains(t, err.Error(), atNewest)
	require.Contains(t, err.Error(), atKnown)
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
	dsn := dbenv.URL(t)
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
