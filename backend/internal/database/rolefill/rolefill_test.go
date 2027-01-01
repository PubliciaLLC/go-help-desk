package rolefill_test

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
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
	"github.com/publiciallc/go-help-desk/backend/internal/database/userstore"
	"github.com/publiciallc/go-help-desk/backend/internal/dbgen"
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

// setRole makes id hold role through the real path an administrator takes, and
// returns once it has applied.
func setRole(t *testing.T, db *sql.DB, id, actor uuid.UUID, role string) {
	t.Helper()
	store := userstore.NewWithDB(dbgen.New(db), db)
	ok, _, err := store.SetRoleUnlessLastAdmin(context.Background(), id, role, nil, nil, &actor)
	require.NoError(t, err)
	require.True(t, ok, "the role change applied")
}

// TestFill_StampsEveryOldRowFromTheSnapshot: after the upgrade nothing is stamped.
// One pass stamps every old row from the snapshot (each person's role when the
// upgrade ran), names included, validates the CHECKs, drops the snapshot, and
// logs counts and table names only.
func TestFill_StampsEveryOldRowFromTheSnapshot(t *testing.T) {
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
	var snapshot sql.NullString
	require.NoError(t, db.QueryRow(`SELECT to_regclass('audit_role_snapshot')::text`).Scan(&snapshot))
	require.False(t, snapshot.Valid, "done: the snapshot is dropped")
	require.NotContains(t, logs.String(), requester.String(), "logs carry counts, never ids")
	require.NotContains(t, logs.String(), staff.String())
}

// TestFill_ResumesAfterAnInterruption: a pass stopped after its first committed
// batch resumes from there, and every row is stamped as before.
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

// TestFill_FailedBatchIsRetried: a batch that fails is rolled back whole, and
// Run tries again after Retry until the fill is done.
func TestFill_FailedBatchIsRetried(t *testing.T) {
	db, dsn := fresh(t)
	user := person(t, db, "user")
	var ids []uuid.UUID
	for i := 0; i < 5; i++ {
		ids = append(ids, entry(t, db, &user, ""))
	}
	upgrade(t, dsn)

	f := filler(db, 2)
	failures := 0
	f.BeforeBatch = func(string) error {
		if failures < 2 {
			failures++
			return errors.New("injected batch failure")
		}
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	f.Run(ctx)

	require.Equal(t, 2, failures, "the failing batches were hit")
	require.NoError(t, ctx.Err(), "and Run finished on its own, not by the deadline")
	for _, id := range ids {
		got, ok := roleOf(t, db, id)
		require.True(t, ok, "every row is stamped after the retries")
		require.Equal(t, "user", got)
	}
}

// TestRun_StopsOnShutdown: a running fill returns as soon as its context ends,
// even while it waits between batches.
func TestRun_StopsOnShutdown(t *testing.T) {
	db, dsn := fresh(t)
	user := person(t, db, "user")
	for i := 0; i < 3; i++ {
		entry(t, db, &user, "")
	}
	upgrade(t, dsn)

	ctx, cancel := context.WithCancel(context.Background())
	f := filler(db, 1)
	f.Pause = time.Hour
	f.OnBatch = func(string, int64) { cancel() }
	done := make(chan struct{})
	go func() {
		f.Run(ctx)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("Run did not return after shutdown")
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

// TestFill_TwoRunnersAtOnce: two runners call Run at once over one database. One
// holds the advisory lock for a pass; the other sees the lock, waits Retry, and
// by then the fill is done, so it returns. Each row is stamped, and the result is
// the same as for one runner.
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
			filler(db, 3).Run(context.Background())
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

// TestRoleChange_PromotionBeforeTheFill: a requester made staff through the real
// role change, before the fill reaches their entries, keeps every old entry as a
// requester's: the actor's, the name in someone else's entry, and the status row.
func TestRoleChange_PromotionBeforeTheFill(t *testing.T) {
	db, dsn := fresh(t)
	admin := person(t, db, "admin")
	requester := person(t, db, "user")
	other := person(t, db, "staff")
	own := entry(t, db, &requester, "")
	named := entry(t, db, &other, `{"reporter_user_id": "`+requester.String()+`"}`)
	status := statusRow(t, db, requester)
	upgrade(t, dsn)

	setRole(t, db, requester, admin, "staff")

	res, err := filler(db, 10).Pass(context.Background())
	require.NoError(t, err)
	require.True(t, res.Done)
	got, _ := roleOf(t, db, own)
	require.Equal(t, "user", got, "the entry written as a requester is still a requester's")
	require.JSONEq(t, `{"`+requester.String()+`": "user"}`, namedOf(t, db, named),
		"and the name in it is stamped with the role the upgrade found")
	require.Equal(t, "user", statusRoleOf(t, db, status))
}

// TestRoleChange_DemotionDuringFill: a staff member made a requester while the
// fill runs keeps the names on the entries written as staff.
func TestRoleChange_DemotionDuringFill(t *testing.T) {
	db, dsn := fresh(t)
	admin := person(t, db, "admin")
	staff := person(t, db, "staff")
	own := entry(t, db, &staff, "")
	status := statusRow(t, db, staff)
	upgrade(t, dsn)

	setRole(t, db, staff, admin, "user")

	_, err := filler(db, 10).Pass(context.Background())
	require.NoError(t, err)
	got, _ := roleOf(t, db, own)
	require.Equal(t, "staff", got)
	require.Equal(t, "staff", statusRoleOf(t, db, status))
}

// TestRoleChange_ConcurrentWithTheFill: a requester becomes staff, and a staff
// member becomes a requester, through the real role change, while the fill is
// filling the old rows in small batches. Every old row keeps the role its person
// held when the upgrade ran.
func TestRoleChange_ConcurrentWithTheFill(t *testing.T) {
	db, dsn := fresh(t)
	admin := person(t, db, "admin")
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
	<-started

	var open int
	require.NoError(t, db.QueryRow(`SELECT count(*) FROM audit_log WHERE actor_id = $1 AND NOT roles_filled`, requester).Scan(&open))
	require.Positive(t, open, "the role changes land while the fill still has rows to do")

	setRole(t, db, requester, admin, "staff")
	setRole(t, db, staff, admin, "user")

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

// TestRoleChange_CompletesWhileAnotherTransactionHoldsTheRows: another
// transaction holds row locks on a person's unfilled entries and status rows. A
// role change of that person completes while they are held, because it touches
// no audit row.
func TestRoleChange_CompletesWhileAnotherTransactionHoldsTheRows(t *testing.T) {
	db, dsn := fresh(t)
	admin := person(t, db, "admin")
	requester := person(t, db, "user")
	entry(t, db, &requester, "")
	statusRow(t, db, requester)
	upgrade(t, dsn)

	ctx := context.Background()
	holder, err := db.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = holder.Rollback() }()
	_, err = holder.ExecContext(ctx, `SELECT 1 FROM audit_log WHERE actor_id = $1 FOR UPDATE`, requester)
	require.NoError(t, err)
	_, err = holder.ExecContext(ctx, `SELECT 1 FROM ticket_status_history WHERE changed_by_user_id = $1 FOR UPDATE`, requester)
	require.NoError(t, err)

	done := make(chan error, 1)
	go func() {
		store := userstore.NewWithDB(dbgen.New(db), db)
		tctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		_, _, err := store.SetRoleUnlessLastAdmin(tctx, requester, "staff", nil, nil, &admin)
		done <- err
	}()
	select {
	case err := <-done:
		require.NoError(t, err, "the role change completes while the rows are held")
	case <-time.After(15 * time.Second):
		t.Fatal("the role change waited on the rows another transaction holds")
	}
}

// TestRoleChange_NamedInAnotherActorsUnfilledEntry: the person an unfilled entry
// names is changed through the real path, and the entry's actor is someone else.
// The change goes through, and the entry keeps the role the upgrade found.
func TestRoleChange_NamedInAnotherActorsUnfilledEntry(t *testing.T) {
	db, dsn := fresh(t)
	admin := person(t, db, "admin")
	named := person(t, db, "staff")
	actor := person(t, db, "staff")
	e := entry(t, db, &actor, `{"assignee_user_id": "`+named.String()+`"}`)
	upgrade(t, dsn)

	setRole(t, db, named, admin, "user")
	setRole(t, db, named, admin, "admin")

	res, err := filler(db, 10).Pass(context.Background())
	require.NoError(t, err)
	require.True(t, res.Done)
	require.JSONEq(t, `{"`+named.String()+`": "staff"}`, namedOf(t, db, e))
	got, _ := roleOf(t, db, e)
	require.Equal(t, "staff", got)
}

// TestRoleChange_AfterTheFillIsUntouched: once the fill is done, a role change
// leaves the stamps alone, and the entries written after it carry the new role.
func TestRoleChange_AfterTheFillIsUntouched(t *testing.T) {
	db, dsn := fresh(t)
	admin := person(t, db, "admin")
	user := person(t, db, "user")
	old := entry(t, db, &user, "")
	upgrade(t, dsn)
	_, err := filler(db, 10).Pass(context.Background())
	require.NoError(t, err)

	setRole(t, db, user, admin, "staff")
	got, _ := roleOf(t, db, old)
	require.Equal(t, "user", got)
	fresh := entry(t, db, &user, "")
	got, _ = roleOf(t, db, fresh)
	require.Equal(t, "staff", got)
}

// TestFill_EntriesOfADeletedAccountFill: the snapshot holds every account, deleted
// ones included, so an older entry by a deleted account (or a status row it made)
// is stamped with the role the account held when the upgrade ran.
func TestFill_EntriesOfADeletedAccountFill(t *testing.T) {
	db, dsn := fresh(t)
	gone := person(t, db, "staff")
	e := entry(t, db, &gone, "")
	h := statusRow(t, db, gone)
	_, err := db.Exec(`UPDATE users SET deleted_at = now() WHERE id = $1`, gone)
	require.NoError(t, err)
	upgrade(t, dsn)

	res, err := filler(db, 10).Pass(context.Background())
	require.NoError(t, err)
	require.True(t, res.Done)
	got, ok := roleOf(t, db, e)
	require.True(t, ok)
	require.Equal(t, "staff", got, "a deleted account keeps its role on its entries")
	require.Equal(t, "staff", statusRoleOf(t, db, h))
}
