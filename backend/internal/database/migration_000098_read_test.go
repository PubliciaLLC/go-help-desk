package database_test

import (
	"context"
	"database/sql"
	"net/url"
	"strings"
	"testing"

	"github.com/golang-migrate/migrate/v4"
	"github.com/golang-migrate/migrate/v4/source/iofs"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database"
	"github.com/publiciallc/go-help-desk/backend/internal/database/userstore"
	"github.com/publiciallc/go-help-desk/backend/internal/dbgen"
	"github.com/publiciallc/go-help-desk/backend/internal/testutil/dbenv"
)

// The reading rule of migration 000098 (audit_role_read) on real databases: a
// database migrated to 97 holds the rows of 1.3.0 with no stamp; migration 98 is
// then run the way an upgrade runs it; and the role each row shows is read from
// the stamp when it has one, else from the snapshot the upgrade took.

// r98Fresh makes a database of its own migrated to 97, and returns it with its DSN.
func r98Fresh(t *testing.T) (*sql.DB, string) {
	t.Helper()
	base := dbenv.URL(t)
	name := "ghd_m98_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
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

// r98Upgrade runs migration 98 up, as the server does at start.
func r98Upgrade(t *testing.T, dsn string) {
	t.Helper()
	src, err := iofs.New(database.MigrationFiles(), ".")
	require.NoError(t, err)
	m, err := migrate.NewWithSourceInstance("iofs", src, database.MigrateURL(dsn))
	require.NoError(t, err)
	require.NoError(t, m.Up())
	_, _ = m.Close()
}

func r98Person(t *testing.T, db *sql.DB, role string) uuid.UUID {
	t.Helper()
	id := uuid.New()
	_, err := db.Exec(`INSERT INTO users (id, email, display_name, role) VALUES ($1, $2, 'P', $3)`,
		id, "p-"+id.String()+"@test.local", role)
	require.NoError(t, err)
	return id
}

// r98Entry writes an audit row at schema 97, with an optional actor and after-state.
func r98Entry(t *testing.T, db *sql.DB, actor *uuid.UUID, after string) uuid.UUID {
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

// r98Status writes a status row at schema 97 changed by actor.
func r98Status(t *testing.T, db *sql.DB, actor uuid.UUID) uuid.UUID {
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

// r98Read is the reading rule as the views will call it, for an audit row's actor.
func r98Read(t *testing.T, db *sql.DB, id uuid.UUID) sql.NullString {
	t.Helper()
	var r sql.NullString
	require.NoError(t, db.QueryRow(`SELECT audit_role_read(a.actor_role, a.actor_id) FROM audit_log a WHERE a.id = $1`, id).Scan(&r))
	return r
}

// r98ReadNamed is the reading rule for one person named by an audit row.
func r98ReadNamed(t *testing.T, db *sql.DB, id, person uuid.UUID) sql.NullString {
	t.Helper()
	var r sql.NullString
	require.NoError(t, db.QueryRow(`SELECT audit_role_read(a.named_roles ->> $2::text, $2::uuid) FROM audit_log a WHERE a.id = $1`,
		id, person).Scan(&r))
	return r
}

// r98SetRole changes a role through the path an administrator takes.
func r98SetRole(t *testing.T, db *sql.DB, id, actor uuid.UUID, role string) {
	t.Helper()
	store := userstore.NewWithDB(dbgen.New(db), db)
	ok, _, err := store.SetRoleUnlessLastAdmin(context.Background(), id, role, nil, nil, &actor)
	require.NoError(t, err)
	require.True(t, ok)
}

// TestReadRule_OldRowsReadTheSnapshot: a row written before the upgrade has no
// stamp, and its actor reads the role that actor held at the upgrade, for audit
// rows and status rows alike. A row with no actor reads nothing. An old row can
// still be updated.
func TestReadRule_OldRowsReadTheSnapshot(t *testing.T) {
	db, dsn := r98Fresh(t)
	staff := r98Person(t, db, "staff")
	oldAudit := r98Entry(t, db, &staff, "")
	noActor := r98Entry(t, db, nil, "")
	oldStatus := r98Status(t, db, staff)

	r98Upgrade(t, dsn)

	require.Equal(t, "staff", r98Read(t, db, oldAudit).String)
	require.False(t, r98Read(t, db, noActor).Valid, "no actor, no role")
	var got sql.NullString
	require.NoError(t, db.QueryRow(`SELECT audit_role_read(h.changed_by_role, h.changed_by_user_id) FROM ticket_status_history h WHERE h.id = $1`,
		oldStatus).Scan(&got))
	require.Equal(t, "staff", got.String)

	// An old row is still legal to change: the presence CHECKs pass it, since it is
	// marked as written before the stamp.
	_, err := db.Exec(`UPDATE audit_log SET action = action WHERE id = $1`, oldAudit)
	require.NoError(t, err)
	_, err = db.Exec(`UPDATE ticket_status_history SET changed_by_user_id = changed_by_user_id WHERE id = $1`, oldStatus)
	require.NoError(t, err)
}

// TestReadRule_PromotedRequesterStaysUser: a requester made staff after the upgrade
// still reads as user on what they did as a requester, and a new row reads staff.
func TestReadRule_PromotedRequesterStaysUser(t *testing.T) {
	db, dsn := r98Fresh(t)
	admin := r98Person(t, db, "admin")
	requester := r98Person(t, db, "user")
	old := r98Entry(t, db, &requester, "")

	r98Upgrade(t, dsn)
	r98SetRole(t, db, requester, admin, "staff")
	fresh := r98Entry(t, db, &requester, "")

	require.Equal(t, "user", r98Read(t, db, old).String, "old entry keeps the role at the upgrade")
	require.Equal(t, "staff", r98Read(t, db, fresh).String, "a new entry carries the stamp")
}

// TestReadRule_SoftDeletedAccountKeepsItsRole: an account soft-deleted after the
// upgrade still reads the role it held at the upgrade on its old entries.
func TestReadRule_SoftDeletedAccountKeepsItsRole(t *testing.T) {
	db, dsn := r98Fresh(t)
	staff := r98Person(t, db, "staff")
	old := r98Entry(t, db, &staff, "")

	r98Upgrade(t, dsn)
	_, err := db.Exec(`UPDATE users SET deleted_at = now() WHERE id = $1`, staff)
	require.NoError(t, err)

	require.Equal(t, "staff", r98Read(t, db, old).String)
}

// TestReadRule_NamedPeople: a person an old entry names reads the role held at the
// upgrade; a person the entry names who had no account reads nothing; and a
// stamped entry reads the stamp it carries, not the snapshot.
func TestReadRule_NamedPeople(t *testing.T) {
	db, dsn := r98Fresh(t)
	admin := r98Person(t, db, "admin")
	assignee := r98Person(t, db, "staff")
	ghost := uuid.New() // names a person with no account
	after := `{"assignee_user_id": "` + assignee.String() + `", "reporter_user_id": "` + ghost.String() + `"}`
	old := r98Entry(t, db, &admin, after)

	r98Upgrade(t, dsn)
	require.Equal(t, "staff", r98ReadNamed(t, db, old, assignee).String, "named, unstamped: the snapshot")
	require.False(t, r98ReadNamed(t, db, old, ghost).Valid, "named with no account: nothing")

	// The snapshot is not what a stamped row reads: the stamp wins even when the
	// snapshot disagrees.
	r98SetRole(t, db, assignee, admin, "admin")
	fresh := r98Entry(t, db, &admin, after)
	require.Equal(t, "admin", r98ReadNamed(t, db, fresh, assignee).String, "stamped: the role at the write")
	_, err := db.Exec(`UPDATE audit_role_snapshot SET role = 'user' WHERE id = $1`, assignee)
	require.NoError(t, err)
	require.Equal(t, "admin", r98ReadNamed(t, db, fresh, assignee).String, "the stamp wins over the snapshot")
	require.Equal(t, "user", r98ReadNamed(t, db, old, assignee).String, "the unstamped row reads the snapshot")
}

// TestReadRule_AccountSoftDeletedBeforeTheUpgradeIsInTheSnapshot: an account that
// was already soft-deleted when the upgrade ran is still in the snapshot, with the
// role it held, so its older entries read that role.
func TestReadRule_AccountSoftDeletedBeforeTheUpgradeIsInTheSnapshot(t *testing.T) {
	db, dsn := r98Fresh(t)
	staff := r98Person(t, db, "staff")
	old := r98Entry(t, db, &staff, "")
	_, err := db.Exec(`UPDATE users SET deleted_at = now() WHERE id = $1`, staff)
	require.NoError(t, err)

	r98Upgrade(t, dsn)

	var role string
	require.NoError(t, db.QueryRow(`SELECT role FROM audit_role_snapshot WHERE id = $1`, staff).Scan(&role))
	require.Equal(t, "staff", role, "the snapshot takes deleted accounts too")
	require.Equal(t, "staff", r98Read(t, db, old).String)
}

// The reading functions run inside the page queries, which are planned for a
// parallel scan. A function in the output list that is not marked PARALLEL SAFE
// turns the whole query serial: the text search ran 2.7 times slower on a
// million rows (#888, measured). Both must stay parallel safe.
func TestReadRule_FunctionsAreParallelSafe(t *testing.T) {
	db, dsn := r98Fresh(t)
	r98Upgrade(t, dsn)
	for _, fn := range []string{"audit_role_read", "audit_named_user_ids"} {
		var safety string
		require.NoError(t, db.QueryRow(`SELECT proparallel::text FROM pg_proc WHERE proname = $1`, fn).Scan(&safety))
		require.Equal(t, "s", safety, "%s must be PARALLEL SAFE", fn)
	}
}
