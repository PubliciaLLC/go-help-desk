package rolefill_test

import (
	"bytes"
	"context"
	"database/sql"
	"log/slog"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/golang-migrate/migrate/v4"
	"github.com/golang-migrate/migrate/v4/source/iofs"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database"
	"github.com/publiciallc/go-help-desk/backend/internal/database/rolefill"
	"github.com/publiciallc/go-help-desk/backend/internal/testutil/dbenv"
)

// fresh makes a database of its own, migrated to 97: the schema an install has
// just before the upgrade, with the audit rows of 1.3.0 in it and no stamps. The
// test then runs migration 98 (up) the way an upgrade does.
func fresh(t *testing.T) (*sql.DB, string) {
	t.Helper()
	base := dbenv.URL(t)
	name := "ghd_rolefill_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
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
	require.NoError(t, m.Migrate(97))
	_, _ = m.Close()

	db, err := sql.Open("pgx", dsn)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	return db, dsn
}

// upgrade runs migration 98 the way the server does at start.
func upgrade(t *testing.T, dsn string) {
	t.Helper()
	src, err := iofs.New(database.MigrationFiles(), ".")
	require.NoError(t, err)
	m, err := migrate.NewWithSourceInstance("iofs", src, database.MigrateURL(dsn))
	require.NoError(t, err)
	require.NoError(t, m.Up())
	_, _ = m.Close()
}

func person(t *testing.T, db *sql.DB, role string) uuid.UUID {
	t.Helper()
	id := uuid.New()
	_, err := db.Exec(`INSERT INTO users (id, email, display_name, role) VALUES ($1, $2, 'P', $3)`,
		id, "p-"+id.String()+"@test.local", role)
	require.NoError(t, err)
	return id
}

// entry writes an audit row at schema 97 (no stamp columns yet).
func entry(t *testing.T, db *sql.DB, actor *uuid.UUID, after string) uuid.UUID {
	t.Helper()
	id := uuid.New()
	var a any
	if after != "" {
		a = after
	}
	_, err := db.Exec(`INSERT INTO audit_log (id, actor_id, entity_type, entity_id, action, after)
		VALUES ($1, $2, 'ticket', $3, 'x', $4::jsonb)`, id, actor, uuid.New(), a)
	require.NoError(t, err)
	return id
}

// statusRow writes a status row at schema 97 changed by actor.
func statusRow(t *testing.T, db *sql.DB, actor uuid.UUID) uuid.UUID {
	t.Helper()
	cat, ticket, id := uuid.New(), uuid.New(), uuid.New()
	_, err := db.Exec(`INSERT INTO categories (id, name) VALUES ($1, $2)`, cat, "C-"+cat.String())
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO tickets (id, tracking_number, subject, category_id, status_id, guest_email, description_format, source_channel)
		VALUES ($1, $2, 'x', $3, (SELECT id FROM statuses LIMIT 1), 'g@example.test', 'plain', 'web')`, ticket, "T-"+ticket.String(), cat)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO ticket_status_history (id, ticket_id, to_status_id, changed_by_user_id)
		VALUES ($1, $2, (SELECT id FROM statuses LIMIT 1), $3)`, id, ticket, actor)
	require.NoError(t, err)
	return id
}

func roleOf(t *testing.T, db *sql.DB, id uuid.UUID) (string, bool) {
	t.Helper()
	var r sql.NullString
	require.NoError(t, db.QueryRow(`SELECT actor_role FROM audit_log WHERE id = $1`, id).Scan(&r))
	return r.String, r.Valid
}

func namedOf(t *testing.T, db *sql.DB, id uuid.UUID) string {
	t.Helper()
	var n sql.NullString
	require.NoError(t, db.QueryRow(`SELECT named_roles::text FROM audit_log WHERE id = $1`, id).Scan(&n))
	return n.String
}

func statusRoleOf(t *testing.T, db *sql.DB, id uuid.UUID) string {
	t.Helper()
	var r sql.NullString
	require.NoError(t, db.QueryRow(`SELECT changed_by_role FROM ticket_status_history WHERE id = $1`, id).Scan(&r))
	return r.String
}

func filler(db *sql.DB, batch int) *rolefill.Filler {
	f := rolefill.New(db, slog.New(slog.DiscardHandler))
	f.BatchSize = batch
	f.Pause = 0
	f.Retry = time.Millisecond
	return f
}

// TestFill_StampsEveryOldRowFromTheRoleNow: after the upgrade, nothing is
// stamped. One pass stamps every old row from the role each person holds, names
// included, validates the CHECKs, and logs counts and table names only.
func TestFill_StampsEveryOldRowFromTheRoleNow(t *testing.T) {
	db, dsn := fresh(t)
	requester := person(t, db, "user")
	staff := person(t, db, "staff")
	admin := person(t, db, "admin")
	a := entry(t, db, &requester, "")
	b := entry(t, db, &staff, "")
	c := entry(t, db, &admin, "")
	system := entry(t, db, nil, `{"reporter_user_id": "`+requester.String()+`", "assignee_user_id": "`+staff.String()+`"}`)
	h1 := statusRow(t, db, requester)
	h2 := statusRow(t, db, admin)

	upgrade(t, dsn)

	_, stamped := roleOf(t, db, a)
	require.False(t, stamped, "the upgrade stamps nothing")
	var validated bool
	require.NoError(t, db.QueryRow(`SELECT convalidated FROM pg_constraint WHERE conname = 'audit_log_actor_role_present'`).Scan(&validated))
	require.False(t, validated, "the CHECKs are NOT VALID until the fill is done")

	var logs bytes.Buffer
	f := filler(db, 2)
	f.Log = slog.New(slog.NewTextHandler(&logs, nil))
	res, err := f.Pass(context.Background())
	require.NoError(t, err)
	require.True(t, res.Done)
	require.Equal(t, int64(6), res.Filled, "four audit rows and two status rows, each filled once")

	for id, want := range map[uuid.UUID]string{a: "user", b: "staff", c: "admin"} {
		got, ok := roleOf(t, db, id)
		require.True(t, ok, id.String())
		require.Equal(t, want, got)
	}
	_, ok := roleOf(t, db, system)
	require.False(t, ok, "no actor, no actor role")
	require.JSONEq(t, `{"`+requester.String()+`": "user", "`+staff.String()+`": "staff"}`, namedOf(t, db, system))
	require.Equal(t, "user", statusRoleOf(t, db, h1))
	require.Equal(t, "admin", statusRoleOf(t, db, h2))

	require.NoError(t, db.QueryRow(`SELECT convalidated FROM pg_constraint WHERE conname = 'audit_log_actor_role_present'`).Scan(&validated))
	require.True(t, validated, "done: the CHECKs are validated")
	require.NotContains(t, logs.String(), requester.String(), "logs carry counts, never ids")
	require.NotContains(t, logs.String(), staff.String())
}

// TestFill_ResumesAfterAnInterruption: a pass stopped after its first committed
// batch resumes from there, and every row is stamped exactly as before.
func TestFill_ResumesAfterAnInterruption(t *testing.T) {
	db, dsn := fresh(t)
	user := person(t, db, "user")
	var ids []uuid.UUID
	for i := 0; i < 7; i++ {
		ids = append(ids, entry(t, db, &user, ""))
	}
	upgrade(t, dsn)

	ctx, cancel := context.WithCancel(context.Background())
	f := filler(db, 2)
	f.OnBatch = func(string, int64) { cancel() }
	_, err := f.Pass(ctx)
	require.Error(t, err, "the pass stops")

	var cursor uuid.UUID
	require.NoError(t, db.QueryRow(`SELECT cursor_id FROM audit_role_fill WHERE name = 'audit_log'`).Scan(&cursor))
	require.NotEqual(t, uuid.Nil, cursor, "the committed batch moved the cursor")

	res, err := filler(db, 2).Pass(context.Background())
	require.NoError(t, err)
	require.True(t, res.Done)
	for _, id := range ids {
		got, ok := roleOf(t, db, id)
		require.True(t, ok)
		require.Equal(t, "user", got)
	}
}

// TestFill_IsIdempotent: a second pass over a finished fill does nothing.
func TestFill_IsIdempotent(t *testing.T) {
	db, dsn := fresh(t)
	user := person(t, db, "user")
	entry(t, db, &user, "")
	upgrade(t, dsn)

	_, err := filler(db, 10).Pass(context.Background())
	require.NoError(t, err)
	res, err := filler(db, 10).Pass(context.Background())
	require.NoError(t, err)
	require.True(t, res.Done)
	require.Zero(t, res.Filled)
	require.Zero(t, res.Batches)
}

// TestFill_TwoRunnersAtOnce: two runners over one database fill every row once.
// The advisory lock lets one run; the other reports the lock and waits.
func TestFill_TwoRunnersAtOnce(t *testing.T) {
	db, dsn := fresh(t)
	user := person(t, db, "user")
	var ids []uuid.UUID
	for i := 0; i < 40; i++ {
		ids = append(ids, entry(t, db, &user, ""))
	}
	upgrade(t, dsn)

	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			f := filler(db, 3)
			f.Run(context.Background())
		}()
	}
	wg.Wait()
	for _, id := range ids {
		got, ok := roleOf(t, db, id)
		require.True(t, ok)
		require.Equal(t, "user", got)
	}
	var done bool
	require.NoError(t, db.QueryRow(`SELECT bool_and(done) FROM audit_role_fill`).Scan(&done))
	require.True(t, done)
}

// TestRoleChange_BeforeTheFillKeepsTheRoleHeld: a requester who is made staff
// before the fill reaches their old entries keeps them as requester entries, and
// so does a name in someone else's entry. The owner rule.
func TestRoleChange_BeforeTheFillKeepsTheRoleHeld(t *testing.T) {
	db, dsn := fresh(t)
	requester := person(t, db, "user")
	other := person(t, db, "staff")
	own := entry(t, db, &requester, "")
	named := entry(t, db, &other, `{"reporter_user_id": "`+requester.String()+`"}`)
	upgrade(t, dsn)

	_, err := db.Exec(`UPDATE users SET role = 'staff' WHERE id = $1`, requester)
	require.NoError(t, err)

	res, err := filler(db, 10).Pass(context.Background())
	require.NoError(t, err)
	require.True(t, res.Done)
	got, _ := roleOf(t, db, own)
	require.Equal(t, "user", got, "the entry written as a requester is still a requester's")
	require.JSONEq(t, `{"`+requester.String()+`": "user"}`, namedOf(t, db, named),
		"and the name in it is stamped with the role held then")
}

// TestRoleChange_ConcurrentWithTheFill: a requester becomes staff, and a staff
// member becomes a requester, while the fill is filling the old rows in small
// batches. Every old row keeps the role its person held when it was written.
func TestRoleChange_ConcurrentWithTheFill(t *testing.T) {
	db, dsn := fresh(t)
	requester := person(t, db, "user")
	staff := person(t, db, "staff")
	var requesterRows, staffRows []uuid.UUID
	for i := 0; i < 600; i++ {
		requesterRows = append(requesterRows, entry(t, db, &requester, ""))
		staffRows = append(staffRows, entry(t, db, &staff, ""))
	}
	upgrade(t, dsn)

	started := make(chan struct{}, 1)
	f := filler(db, 20)
	f.Pause = 5 * time.Millisecond
	f.OnBatch = func(string, int64) {
		select {
		case started <- struct{}{}:
		default:
		}
	}
	errc := make(chan error, 1)
	go func() {
		_, err := f.Pass(context.Background())
		errc <- err
	}()
	<-started // the fill has committed a batch; the rest is still to come

	var open int
	require.NoError(t, db.QueryRow(`SELECT count(*) FROM audit_log WHERE actor_id = $1 AND NOT roles_filled`, requester).Scan(&open))
	require.Positive(t, open, "the role changes land while the fill still has rows to do")

	_, err := db.Exec(`UPDATE users SET role = 'staff' WHERE id = $1`, requester)
	require.NoError(t, err)
	_, err = db.Exec(`UPDATE users SET role = 'user' WHERE id = $1`, staff)
	require.NoError(t, err)

	require.NoError(t, <-errc)
	for _, id := range requesterRows {
		got, ok := roleOf(t, db, id)
		require.True(t, ok)
		require.Equal(t, "user", got, "a requester made staff never unhides an old entry")
	}
	for _, id := range staffRows {
		got, ok := roleOf(t, db, id)
		require.True(t, ok)
		require.Equal(t, "staff", got, "a staff member made requester keeps the names on an old entry")
	}
}

// TestRoleChange_AfterTheFillIsUntouched: once the fill is done, a role change
// leaves every stamp it wrote alone, and the entries written after it carry the
// new role.
func TestRoleChange_AfterTheFillIsUntouched(t *testing.T) {
	db, dsn := fresh(t)
	user := person(t, db, "user")
	old := entry(t, db, &user, "")
	upgrade(t, dsn)
	_, err := filler(db, 10).Pass(context.Background())
	require.NoError(t, err)

	_, err = db.Exec(`UPDATE users SET role = 'staff' WHERE id = $1`, user)
	require.NoError(t, err)
	got, _ := roleOf(t, db, old)
	require.Equal(t, "user", got)
	fresh := entry(t, db, &user, "")
	got, _ = roleOf(t, db, fresh)
	require.Equal(t, "staff", got)
}

// TestRoleChange_NamedInAnotherActorsUnfilledEntry: the person an unfilled entry
// names is changed, and the entry's own actor is someone else whose role is not
// stamped yet. The change must go through (a refused change could leave a revoked
// privilege in force), and the named person's stamp is the role they held first.
func TestRoleChange_NamedInAnotherActorsUnfilledEntry(t *testing.T) {
	db, dsn := fresh(t)
	named := person(t, db, "staff")
	actor := person(t, db, "staff")
	e := entry(t, db, &actor, `{"assignee_user_id": "`+named.String()+`"}`)
	upgrade(t, dsn)

	_, err := db.Exec(`UPDATE users SET role = 'user' WHERE id = $1`, named)
	require.NoError(t, err, "a name in an unfilled entry does not block the change")
	require.JSONEq(t, `{"`+named.String()+`": "staff"}`, namedOf(t, db, e))

	_, err = db.Exec(`UPDATE users SET role = 'admin' WHERE id = $1`, named)
	require.NoError(t, err)
	res, err := filler(db, 10).Pass(context.Background())
	require.NoError(t, err)
	require.True(t, res.Done)
	require.JSONEq(t, `{"`+named.String()+`": "staff"}`, namedOf(t, db, e), "the fill keeps the stamp the change wrote")
	got, _ := roleOf(t, db, e)
	require.Equal(t, "staff", got, "and stamps the actor from the role they hold")
}
