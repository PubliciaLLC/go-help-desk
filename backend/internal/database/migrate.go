package database

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"strconv"
	"strings"

	"github.com/golang-migrate/migrate/v4"
	migratedb "github.com/golang-migrate/migrate/v4/database"
	_ "github.com/golang-migrate/migrate/v4/database/pgx/v5"
	"github.com/golang-migrate/migrate/v4/source/iofs"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

// MigrateURL converts a standard postgres:// DSN to the pgx5:// scheme
// expected by the golang-migrate pgx/v5 driver, and drops pool_* parameters.
func MigrateURL(dsn string) string {
	for _, scheme := range []string{"postgres://", "postgresql://", "pgx5://"} {
		if rest, ok := strings.CutPrefix(dsn, scheme); ok {
			return "pgx5://" + withoutPoolParams(rest)
		}
	}
	return dsn
}

// withoutPoolParams removes the pgxpool settings: the migrator and the address
// check use a plain connection, which would send them to Postgres and be
// refused. The text is edited, not re-encoded, so the password and the other
// parameters stay byte for byte.
func withoutPoolParams(url string) string {
	base, query, ok := strings.Cut(url, "?")
	if !ok {
		return url
	}
	kept := slices.DeleteFunc(strings.Split(query, "&"), func(p string) bool {
		return strings.HasPrefix(p, "pool_")
	})
	if len(kept) == 0 {
		return base
	}
	return base + "?" + strings.Join(kept, "&")
}

// Migration says what a Migrate call found and where it left the schema.
// From is 0 for a database that had never been migrated.
type Migration struct {
	From, To uint
}

// String is the line the server logs at startup (#525): without it an operator
// could only learn that an upgrade had applied migrations by querying
// schema_migrations.
func (m Migration) String() string {
	if m.From == m.To {
		return fmt.Sprintf("database schema at %d, no migrations needed", m.To)
	}
	return fmt.Sprintf("database migrated from %d to %d", m.From, m.To)
}

// Migrate runs all pending up migrations against the given database URL.
// It uses an advisory lock internally, so it is safe to call concurrently
// from multiple replicas at startup.
func Migrate(ctx context.Context, databaseURL string) error {
	_, err := MigrateReport(ctx, databaseURL)
	return err
}

// MigrateReport is Migrate, and also reports the schema version it started at
// and the one it ended on. Domain-free code does not log; the caller does.
func MigrateReport(ctx context.Context, databaseURL string) (Migration, error) {
	return MigrateNotify(ctx, databaseURL, nil)
}

// MigrateNotify is MigrateReport, and calls starting just before running
// migrations, if there are any, so the caller can say so while there is still
// time not to stop the process. With several replicas, one that waits on the
// lock may announce work another does.
func MigrateNotify(ctx context.Context, databaseURL string, starting func(Migration)) (Migration, error) {
	return migrateNotify(ctx, MigrationFiles(), databaseURL, starting)
}

// migrateReport runs the up migrations found in files, which is the embedded set
// for the server and a shorter one in tests.
func migrateReport(ctx context.Context, files fs.FS, databaseURL string) (Migration, error) {
	return migrateNotify(ctx, files, databaseURL, nil)
}

func migrateNotify(ctx context.Context, files fs.FS, databaseURL string, starting func(Migration)) (Migration, error) {
	src, err := iofs.New(files, ".")
	if err != nil {
		return Migration{}, fmt.Errorf("loading migration source: %w", err)
	}
	drv, err := migratedb.Open(databaseURL)
	if err != nil {
		return Migration{}, fmt.Errorf("creating migrator: failed to open database: %w", err)
	}
	m, err := migrate.NewWithInstance("iofs", src, "pgx5", stoppable{Driver: drv, ctx: ctx})
	if err != nil {
		_ = drv.Close()
		return Migration{}, fmt.Errorf("creating migrator: %w", err)
	}
	defer m.Close()

	from, err := schemaVersion(m)
	if err != nil {
		return Migration{}, err
	}
	// A build older than the schema must not start on it. golang-migrate
	// already refuses one: with no file for the database's version, Up returns
	// an error (it is not ErrNoChange). This check runs first, so the refusal
	// names both versions and touches nothing.
	latest, err := latestVersion(files)
	if err != nil {
		return Migration{}, err
	}
	if from > latest {
		return Migration{}, fmt.Errorf("database is at schema %d, newer than the %d this build knows: refusing to start on a schema from a newer release", from, latest)
	}
	if from < emailLowerCaseVersion && latest >= emailLowerCaseVersion {
		if err := refuseLiveEmailTwins(ctx, databaseURL); err != nil {
			return Migration{}, err
		}
	}
	if starting != nil && from < latest {
		// A dirty database runs nothing. Up refuses it below; this only keeps
		// an upgrade from being announced first.
		if _, dirty, err := m.Version(); err != nil || !dirty {
			starting(Migration{From: from, To: latest})
		}
	}
	upErr := m.Up()
	noChange := errors.Is(upErr, migrate.ErrNoChange)
	if upErr != nil && !noChange {
		var dirty migrate.ErrDirty
		if errors.As(upErr, &dirty) {
			return Migration{}, dirtyError(files, dirty.Version)
		}
		// Only the refusal from stoppable: a file that failed on its own after
		// the signal arrived must keep its own message.
		if ctx.Err() != nil && errors.Is(upErr, ctx.Err()) {
			at, err := schemaVersion(m)
			if err != nil {
				return Migration{}, errors.Join(upErr, err)
			}
			return Migration{}, fmt.Errorf("stopped at schema %d; start the server again to continue: %w", at, ctx.Err())
		}
		// No prefix of its own: the caller says "running migrations:", and
		// golang-migrate's text already names what went wrong.
		return Migration{}, upErr
	}
	to, err := schemaVersion(m)
	if err != nil {
		return Migration{}, err
	}
	if noChange {
		// Nothing was applied by this call. With several replicas starting
		// at once, the one that waited on the lock read its version before
		// another finished the work; it did none of it and must not say so.
		from = to
	}
	return Migration{From: from, To: to}, nil
}

// stoppable refuses to begin another migration once ctx is done. SetVersion(v,
// true) is the last call before a file runs, so stopping there leaves nothing
// marked dirty. Migrate.GracefulStop is not used: the library reads and writes
// its stop flag from two goroutines without a lock.
type stoppable struct {
	migratedb.Driver
	ctx context.Context
}

func (s stoppable) SetVersion(version int, dirty bool) error {
	if dirty && s.ctx.Err() != nil {
		return s.ctx.Err()
	}
	return s.Driver.SetVersion(version, dirty)
}

// dirtyError replaces golang-migrate's "Fix and force version", which names a
// tool this server does not ship.
func dirtyError(files fs.FS, version int) error {
	name := fmt.Sprintf("%06d", version)
	if found, err := fs.Glob(files, name+"_*.up.sql"); err == nil && len(found) == 1 {
		name = strings.TrimSuffix(found[0], ".up.sql")
	}
	return fmt.Errorf("database is dirty at schema %d: migration %s was interrupted or failed. See \"If an upgrade was interrupted\" in the 1.3.0 upgrade notes before changing schema_migrations", version, name)
}

// emailLowerCaseVersion is the migration that makes addresses lower case and
// unique ignoring case (000090).
const emailLowerCaseVersion = 90

// liveEmailTwinGroups counts the addresses held by more than one live account
// (disabled counts as live) in different capitals. It reads only users.email
// and users.deleted_at, which exist at every schema version. Migration 000090
// asks the same question in SQL; this runs first so that a refusal leaves the
// schema at its old version and not dirty.
const liveEmailTwinGroups = `SELECT count(*) FROM (
	SELECT 1 FROM users WHERE deleted_at IS NULL
	GROUP BY lower(email) HAVING count(*) > 1) g`

// refuseLiveEmailTwins stops an upgrade across 000090 when two live accounts
// hold one address in other capitals, before golang-migrate marks anything:
// the SQL refusal inside the migration would leave the database dirty, and the
// operator would have to edit schema_migrations by hand for a problem that is
// theirs to fix in minutes. Nothing is changed.
func refuseLiveEmailTwins(ctx context.Context, databaseURL string) error {
	dsn := strings.Replace(databaseURL, "pgx5://", "postgres://", 1)
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		return fmt.Errorf("checking addresses before migration %d: %w", emailLowerCaseVersion, err)
	}
	defer conn.Close(ctx)
	var n int
	if err := conn.QueryRow(ctx, liveEmailTwinGroups).Scan(&n); err != nil {
		// A database with no users table is empty: nothing can be twinned.
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "42P01" {
			return nil
		}
		return fmt.Errorf("checking addresses before migration %d: %w", emailLowerCaseVersion, err)
	}
	if n > 0 {
		return fmt.Errorf("migration 000090: %d email address(es) are held by more than one live account, differing only in capitals. Run \"server email-twins\" to list them, and see \"Email addresses ignore case\" in the 1.3.0 upgrade notes. Nothing was changed.", n)
	}
	return nil
}

// schemaVersion is the version the database is at, 0 when it has none yet.
func schemaVersion(m *migrate.Migrate) (uint, error) {
	v, _, err := m.Version()
	if errors.Is(err, migrate.ErrNilVersion) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("reading schema version: %w", err)
	}
	return v, nil
}

// latestVersion is the highest up migration in files.
func latestVersion(files fs.FS) (uint, error) {
	names, err := fs.Glob(files, "*.up.sql")
	if err != nil {
		return 0, fmt.Errorf("listing migrations: %w", err)
	}
	var latest uint
	for _, n := range names {
		v, err := strconv.ParseUint(strings.SplitN(n, "_", 2)[0], 10, 32)
		if err != nil {
			return 0, fmt.Errorf("migration %s: %w", n, err)
		}
		if uint(v) > latest {
			latest = uint(v)
		}
	}
	return latest, nil
}

// MigrationFiles returns the embedded migration files, rooted at the
// migrations directory. testutil reads it to check that a shared test
// database was migrated by these files and not by another branch's.
func MigrationFiles() fs.FS {
	sub, err := fs.Sub(migrationsFS, "migrations")
	if err != nil {
		panic(err) // the directory is embedded; this cannot fail
	}
	return sub
}

// ReplySearchSchemaSQL is the SQL of migrations 000062 and 000104 (reply
// search: the columns and their triggers), read from the embedded migration
// files. The pre-build command applies it to a database still at 1.2 without
// recording the migrations; every statement in it is idempotent, so the
// migrations run over it harmlessly when 1.3.0 starts.
func ReplySearchSchemaSQL() (string, error) {
	var ddl string
	for _, name := range []string{"000062_reply_search", "000104_reply_search_document"} {
		b, err := migrationsFS.ReadFile("migrations/" + name + ".up.sql")
		if err != nil {
			return "", fmt.Errorf("reading the reply search migration: %w", err)
		}
		ddl += string(b) + "\n"
	}
	return ddl, nil
}
