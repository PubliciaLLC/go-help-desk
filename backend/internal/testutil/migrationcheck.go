package testutil

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"sort"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/publiciallc/go-help-desk/backend/internal/database"
)

// migrateAndVerify checks that every version the database has recorded was
// applied from the same file this tree carries, and only then migrates.
// Under its lock it compares the recorded checksums first and stops on a
// mismatch before migrating anything (by then it has created only its own
// checksum table), then runs the migrations, then records the versions it
// has not seen.
//
// golang-migrate records only a version number. Two branches that each add a
// migration 29 both see "version 29, nothing to do" on a database the other
// one migrated, and the second one's tests then fail on a missing table with
// nothing pointing at the cause (#307). A checksum per version, kept in the
// test database, turns that into an error that names it.
//
// A version this tree has that the table has never seen, while a higher
// version is recorded and the database is already at or past it, was skipped
// by golang-migrate, which applies only versions above the one a database is
// at (#545). It is refused, not recorded.
//
// The advisory lock serialises whole migrate-and-record sequences across the
// packages `go test ./...` runs in parallel, so a process never verifies
// against a database another one is half-way through recording.
func migrateAndVerify(ctx context.Context, pool *pgxpool.Pool, dsn string, files fs.FS) error {
	conn, err := pool.Acquire(ctx)
	if err != nil {
		return fmt.Errorf("acquiring connection: %w", err)
	}
	defer conn.Release()
	if _, err := conn.Exec(ctx, `SELECT pg_advisory_lock(hashtext('ghd testutil migrations'))`); err != nil {
		return fmt.Errorf("taking migration lock: %w", err)
	}
	defer conn.Exec(context.WithoutCancel(ctx), `SELECT pg_advisory_unlock(hashtext('ghd testutil migrations'))`) //nolint:errcheck

	if _, err := conn.Exec(ctx, `CREATE TABLE IF NOT EXISTS testutil_migration_checksums (
		version BIGINT PRIMARY KEY, file TEXT NOT NULL, sha256 TEXT NOT NULL)`); err != nil {
		return fmt.Errorf("creating checksum table: %w", err)
	}

	// One read and at most one write: NewDB runs once per test, ~110 times in
	// internal/server alone, and every call holds the lock.
	recorded := map[int64][2]string{} // version -> file, sha256
	var top int64                     // highest recorded version
	var topFile string
	rows, err := conn.Query(ctx, `SELECT version, file, sha256 FROM testutil_migration_checksums`)
	if err != nil {
		return fmt.Errorf("reading checksums: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var v int64
		var f, h string
		if err := rows.Scan(&v, &f, &h); err != nil {
			return fmt.Errorf("reading checksums: %w", err)
		}
		recorded[v] = [2]string{f, h}
		if v > top {
			top, topFile = v, f
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("reading checksums: %w", err)
	}

	names, err := fs.Glob(files, "*.up.sql")
	if err != nil {
		return err
	}
	sort.Strings(names)
	var mismatches []string
	var newV []int64
	var newF, newH []string
	var passedV []int64 // new, but below the highest recorded version
	var passedF []string
	for _, name := range names {
		v, err := strconv.ParseInt(strings.SplitN(name, "_", 2)[0], 10, 64)
		if err != nil {
			return fmt.Errorf("migration %s: %w", name, err)
		}
		body, err := fs.ReadFile(files, name)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(body)
		mine := hex.EncodeToString(sum[:])
		theirs, ok := recorded[v]
		switch {
		case !ok: // first tree to see this version records it
			newV, newF, newH = append(newV, v), append(newF, name), append(newH, mine)
			if v < top {
				passedV, passedF = append(passedV, v), append(passedF, name)
			}
		case theirs[1] != mine:
			mismatches = append(mismatches, fmt.Sprintf("  version %d: the database has %s (sha256 %.12s), this tree has %s (sha256 %.12s)",
				v, theirs[0], theirs[1], name, mine))
		}
	}

	// Return mismatch error before running migrations.
	if len(mismatches) > 0 {
		return fmt.Errorf("the test database was migrated by different migration files than this tree's:\n%s\n"+
			"golang-migrate records only the version number, so it treats the database as up to date "+
			"and the schema these tests expect is not there.%s", strings.Join(mismatches, "\n"), hint)
	}

	if len(passedV) > 0 {
		at, err := schemaAt(ctx, conn)
		if err != nil {
			return err
		}
		var lines []string
		for i, v := range passedV {
			if v <= at { // golang-migrate applies anything above at
				lines = append(lines, fmt.Sprintf("  version %d: %s", v, passedF[i]))
			}
		}
		if len(lines) > 0 {
			return fmt.Errorf("the test database is at schema %d, past migrations this tree has that it never recorded:\n%s\n"+
				"they are below version %d, recorded from %s by a tree that did not have them. "+
				"golang-migrate never applies a version below the one a database is at, so they would be "+
				"skipped for good and the schema these tests expect is not there.%s",
				at, strings.Join(lines, "\n"), top, topFile, hint)
		}
	}

	if err := database.Migrate(ctx, database.MigrateURL(dsn)); err != nil {
		return fmt.Errorf("migrate: %w%s", err, hint)
	}

	if len(newV) > 0 {
		if _, err := conn.Exec(ctx, `INSERT INTO testutil_migration_checksums (version, file, sha256)
			SELECT * FROM unnest($1::bigint[], $2::text[], $3::text[])`, newV, newF, newH); err != nil {
			return fmt.Errorf("recording checksums: %w", err)
		}
	}
	return nil
}

// schemaAt is the version golang-migrate has the database at, 0 before it has
// ever migrated it.
func schemaAt(ctx context.Context, conn *pgxpool.Conn) (int64, error) {
	var exists bool
	if err := conn.QueryRow(ctx, `SELECT to_regclass('schema_migrations') IS NOT NULL`).Scan(&exists); err != nil {
		return 0, fmt.Errorf("reading schema version: %w", err)
	}
	if !exists {
		return 0, nil
	}
	var at int64
	if err := conn.QueryRow(ctx, `SELECT COALESCE(max(version), 0) FROM schema_migrations`).Scan(&at); err != nil {
		return 0, fmt.Errorf("reading schema version: %w", err)
	}
	return at, nil
}

const hint = "\nUsual cause: another branch or worktree ran the suite against the same database, " +
	"or a migration was edited after it was applied. Recreate the test database: " +
	"./scripts/test-db.sh down (with the same GHD_TEST_INSTANCE, if you set one). " +
	"If TEST_DATABASE_URL points at a database of your own, recreate it or point at a throwaway one: " +
	"test-db.sh down does not touch it."
