package main

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"strings"
	"testing"

	"github.com/golang-migrate/migrate/v4"
	"github.com/golang-migrate/migrate/v4/source/iofs"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database"
	"github.com/publiciallc/go-help-desk/backend/internal/testutil/dbenv"
)

// emailTwinsFixture is a database of its own at schema version v, with the
// server's environment pointing at it.
func emailTwinsFixture(t *testing.T, v uint) *sql.DB {
	t.Helper()
	base := dbenv.URL(t)
	name := "ghd_twins_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
	admin, err := sql.Open("pgx", base)
	require.NoError(t, err)
	_, err = admin.Exec("CREATE DATABASE " + name)
	require.NoError(t, err)
	t.Cleanup(func() {
		_, _ = admin.Exec("DROP DATABASE IF EXISTS " + name + " WITH (FORCE)")
		_ = admin.Close()
	})
	u, err := url.Parse(base)
	require.NoError(t, err)
	u.Path = "/" + name
	dsn := u.String()

	src, err := iofs.New(database.MigrationFiles(), ".")
	require.NoError(t, err)
	m, err := migrate.NewWithSourceInstance("iofs", src, database.MigrateURL(dsn))
	require.NoError(t, err)
	require.NoError(t, m.Migrate(v))
	_, _ = m.Close()

	t.Setenv("DATABASE_URL", dsn)
	t.Setenv("BASE_URL", "http://localhost:8080")
	t.Setenv("SESSION_SECRET", "0123456789abcdef0123456789abcdef")
	t.Setenv("JWT_SECRET", "0123456789abcdef0123456789abcdef")
	db, err := sql.Open("pgx", dsn)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func insertTwin(t *testing.T, db *sql.DB, email, role string, saml string, deleted bool, ageDays int) uuid.UUID {
	t.Helper()
	id := uuid.New()
	_, err := db.Exec(`INSERT INTO users (id, email, display_name, role, saml_subject, created_at)
		VALUES ($1, $2, 'x', $3, $4, now() - make_interval(days => $5))`, id, email, role, saml, ageDays)
	require.NoError(t, err)
	if deleted {
		_, err = db.Exec(`UPDATE users SET deleted_at = now() WHERE id = $1`, id)
		require.NoError(t, err)
	}
	return id
}

// The command lists each group of rows that share an address ignoring case, and
// says what migration 000090 will do with every row. It writes nothing, and it
// exits 1 while a live pair would stop the upgrade, so a script can gate on it.
func TestEmailTwinsCommand_ListsGroupsAndWhatTheMigrationWillDo(t *testing.T) {
	db := emailTwinsFixture(t, 89)
	boss1 := insertTwin(t, db, "Boss@Example.com", "admin", "", false, 30)
	boss2 := insertTwin(t, db, "boss@example.com", "user", "", false, 10)
	alice := insertTwin(t, db, "Alice@Example.com", "staff", "", false, 5)
	aliceGone := insertTwin(t, db, "alice@example.com", "user", "name-id-1", true, 50)
	clean := insertTwin(t, db, "clean@example.com", "user", "", false, 1)

	var before string
	require.NoError(t, db.QueryRow(`SELECT string_agg(id::text || email || coalesce(deleted_at::text, ''), ',' ORDER BY id) FROM users`).Scan(&before))

	var out bytes.Buffer
	exit, err := emailTwins(context.Background(), &out)
	require.NoError(t, err)
	require.Equal(t, 1, exit, "a live pair blocks the upgrade")

	text := out.String()
	line := func(id uuid.UUID) string {
		for _, l := range strings.Split(text, "\n") {
			if strings.Contains(l, id.String()) {
				return l
			}
		}
		t.Fatalf("no line for %s in:\n%s", id, text)
		return ""
	}
	require.Contains(t, line(boss1), "BLOCKS UPGRADE")
	require.Contains(t, line(boss1), "Boss@Example.com", "the stored spelling is shown")
	require.Contains(t, line(boss1), "admin")
	require.Contains(t, line(boss2), "BLOCKS UPGRADE")
	require.Contains(t, line(alice), "keep")
	require.Contains(t, line(aliceGone), "retire")
	require.Contains(t, line(aliceGone), "deleted")
	require.Contains(t, line(aliceGone), "SAML-created: yes")
	require.NotContains(t, text, clean.String(), "a row with no twin is not listed")
	require.Contains(t, text, "2 groups")
	require.Contains(t, text, "1 blocks the upgrade")

	var after string
	require.NoError(t, db.QueryRow(`SELECT string_agg(id::text || email || coalesce(deleted_at::text, ''), ',' ORDER BY id) FROM users`).Scan(&after))
	require.Equal(t, before, after, "the command writes nothing")
}

// Only deleted twins: they do not block, and the command says what is retired.
func TestEmailTwinsCommand_DeletedTwinsDoNotBlock(t *testing.T) {
	db := emailTwinsFixture(t, 89)
	keep := insertTwin(t, db, "Dan@Example.com", "user", "", true, 90)
	retire := insertTwin(t, db, "DAN@example.com", "user", "", true, 30)

	var out bytes.Buffer
	exit, err := emailTwins(context.Background(), &out)
	require.NoError(t, err)
	require.Equal(t, 0, exit)
	require.Contains(t, out.String(), keep.String())
	for _, l := range strings.Split(out.String(), "\n") {
		if strings.Contains(l, keep.String()) {
			require.Contains(t, l, "keep")
		}
		if strings.Contains(l, retire.String()) {
			require.Contains(t, l, "retire")
		}
	}
}

func TestEmailTwinsCommand_NoneExitsZero(t *testing.T) {
	for _, v := range []uint{89, 90} {
		t.Run(fmt.Sprintf("schema %d", v), func(t *testing.T) {
			db := emailTwinsFixture(t, v)
			insertTwin(t, db, "one@example.com", "user", "", false, 1)
			insertTwin(t, db, "two@example.com", "user", "", false, 1)

			var out bytes.Buffer
			exit, err := emailTwins(context.Background(), &out)
			require.NoError(t, err)
			require.Equal(t, 0, exit)
			require.Contains(t, out.String(), "no twins")
		})
	}
}

func TestServerArgs_EmailTwinsIsACommand(t *testing.T) {
	require.Empty(t, serverArgsProblem([]string{"email-twins"}))
	require.Contains(t, serverSubcommands, "email-twins")
}
