package database_test

import (
	"context"
	"database/sql"
	"fmt"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

const (
	migration098Up   = "migrations/000098_audit_actor_role.up.sql"
	migration098Down = "migrations/000098_audit_actor_role.down.sql"
)

// Migration 000098 stamps every audit row with the role its actor and named
// people held when the migration ran. Run here, verbatim, against TEMP
// stand-ins of users, audit_log and ticket_status_history: the migration's
// ALTER TABLE and UPDATE take locks on the shared tables that every other
// package's writes would queue behind. Populated before up, so the backfill is
// what is tested. Everything runs in one transaction that is rolled back.
func stand098(t *testing.T) (*sql.Tx, func()) {
	t.Helper()
	db, closeDB := testutil.NewDB(t)
	t.Cleanup(closeDB)
	ctx := context.Background()
	tx, err := db.SQL.BeginTx(ctx, nil)
	require.NoError(t, err)
	for _, stmt := range []string{
		`SET LOCAL lock_timeout = '20s'`,
		`CREATE TEMP TABLE users (
			id UUID PRIMARY KEY,
			role TEXT NOT NULL CHECK (role IN ('admin', 'staff', 'user')),
			deleted_at TIMESTAMPTZ NULL) ON COMMIT DROP`,
		`CREATE TEMP TABLE audit_log (
			id UUID PRIMARY KEY,
			actor_id UUID REFERENCES users (id) ON DELETE SET NULL,
			entity_type TEXT NOT NULL, entity_id UUID NOT NULL, action TEXT NOT NULL,
			before JSONB, after JSONB,
			created_at TIMESTAMPTZ NOT NULL DEFAULT now()) ON COMMIT DROP`,
		`CREATE TEMP TABLE ticket_status_history (
			id UUID PRIMARY KEY,
			changed_by_user_id UUID REFERENCES users (id)) ON COMMIT DROP`,
	} {
		_, err := tx.ExecContext(ctx, stmt)
		require.NoError(t, err, stmt)
	}
	return tx, func() { _ = tx.Rollback() }
}

// exec1 runs one statement on the stand-in and fails the test on error.
func exec1(t *testing.T, tx *sql.Tx, stmt string, args ...any) {
	t.Helper()
	_, err := tx.ExecContext(context.Background(), stmt, args...)
	require.NoError(t, err, stmt)
}

// fixture98 is the populated stand-in: a requester, a staff member, an
// administrator, a deleted staff member, and the rows that exercise each rule.
type fixture98 struct {
	user, staff, admin, gone, unknown uuid.UUID
	rows                              map[string]uuid.UUID
}

func seed98(t *testing.T, tx *sql.Tx) fixture98 {
	t.Helper()
	f := fixture98{
		user: uuid.New(), staff: uuid.New(), admin: uuid.New(), gone: uuid.New(), unknown: uuid.New(),
		rows: map[string]uuid.UUID{},
	}
	exec1(t, tx, `INSERT INTO users (id, role) VALUES ($1, 'user'), ($2, 'staff'), ($3, 'admin')`, f.user, f.staff, f.admin)
	exec1(t, tx, `INSERT INTO users (id, role, deleted_at) VALUES ($1, 'staff', now())`, f.gone)

	add := func(name string, actor *uuid.UUID, before, after string) {
		id := uuid.New()
		f.rows[name] = id
		var b, a any
		if before != "" {
			b = before
		}
		if after != "" {
			a = after
		}
		exec1(t, tx, `INSERT INTO audit_log (id, actor_id, entity_type, entity_id, action, before, after)
			VALUES ($1, $2, 'ticket', $3, 'x', $4::jsonb, $5::jsonb)`, id, actor, uuid.New(), b, a)
	}
	add("requester_actor", &f.user, "", "")
	add("staff_actor", &f.staff, "", "")
	add("admin_actor", &f.admin, "", "")
	add("deleted_actor", &f.gone, "", "")
	add("system", nil, "", "")
	add("system_names_requester_and_staff", nil, "", fmt.Sprintf(`{"reporter_user_id": "%s", "assignee_user_id": "%s"}`, f.user, f.staff))
	add("names_not_a_uuid", nil, "", `{"reporter_user_id": "not-a-uuid", "assignee_user_id": ["`+f.staff.String()+`"]}`)
	add("array_diff_names_deleted", nil, `["x"]`, fmt.Sprintf(`{"follower_user_id": "%s"}`, f.gone))
	add("staff_actor_names_unknown", &f.staff, "", fmt.Sprintf(`{"reporter_user_id": "%s"}`, f.unknown))
	add("names_are_not_user_keys", nil, "", fmt.Sprintf(`{"replaced_by_user_id": "%s"}`, f.user))

	for _, changedBy := range []*uuid.UUID{&f.user, nil, &f.admin} {
		exec1(t, tx, `INSERT INTO ticket_status_history (id, changed_by_user_id) VALUES ($1, $2)`, uuid.New(), changedBy)
	}
	return f
}

// stampSnapshot098 reads the stamps of every audit row and every status row, as text,
// ordered so two reads compare equal exactly when every stamp is equal.
func stampSnapshot098(t *testing.T, tx *sql.Tx) string {
	t.Helper()
	var out string
	require.NoError(t, tx.QueryRowContext(context.Background(), `SELECT coalesce(string_agg(x, E'\n' ORDER BY x), '') FROM (
		SELECT id::text || ' ' || coalesce(actor_role, '-') || ' ' || coalesce(named_roles::text, '-') AS x FROM audit_log
		UNION ALL
		SELECT 'h ' || id::text || ' ' || coalesce(changed_by_role, '-') FROM ticket_status_history) s`).Scan(&out))
	return out
}

func stampOf(t *testing.T, tx *sql.Tx, id uuid.UUID) (actorRole sql.NullString, named sql.NullString) {
	t.Helper()
	require.NoError(t, tx.QueryRowContext(context.Background(), `SELECT actor_role, named_roles::text FROM audit_log WHERE id = $1`, id).Scan(&actorRole, &named))
	return actorRole, named
}

func columnsAndTriggers(t *testing.T, tx *sql.Tx) (columns, triggers, constraints int) {
	t.Helper()
	ctx := context.Background()
	require.NoError(t, tx.QueryRowContext(ctx, `SELECT count(*) FROM information_schema.columns
		WHERE table_schema = (SELECT nspname FROM pg_namespace WHERE oid = pg_my_temp_schema())
		AND ((table_name = 'audit_log' AND column_name IN ('actor_role', 'named_roles'))
		  OR (table_name = 'ticket_status_history' AND column_name = 'changed_by_role'))`).Scan(&columns))
	require.NoError(t, tx.QueryRowContext(ctx, `SELECT count(*) FROM pg_trigger
		WHERE tgrelid IN ('pg_temp.audit_log'::regclass, 'pg_temp.ticket_status_history'::regclass) AND NOT tgisinternal`).Scan(&triggers))
	require.NoError(t, tx.QueryRowContext(ctx, `SELECT count(*) FROM pg_constraint
		WHERE conrelid IN ('pg_temp.audit_log'::regclass, 'pg_temp.ticket_status_history'::regclass)
		AND (conname LIKE '%actor_role%' OR conname LIKE '%changed_by_role%')`).Scan(&constraints))
	return columns, triggers, constraints
}

// TestMigration098_AuditActorRole: up stamps every existing row from the role
// each person held when it ran, up again changes nothing, and down then up
// rebuilds the stamps from the roles of that time.
func TestMigration098_AuditActorRole(t *testing.T) {
	tx, done := stand098(t)
	defer done()
	ctx := context.Background()
	f := seed98(t, tx)

	c, tr, _ := columnsAndTriggers(t, tx)
	require.Zero(t, c+tr, "before up there are no stamp columns or triggers")

	execMigrationFile(t, ctx, tx, migration098Up, nil)
	c, tr, cons := columnsAndTriggers(t, tx)
	require.Equal(t, 3, c, "up adds the three columns")
	require.Equal(t, 2, tr, "and the two stamping triggers")
	require.Equal(t, 4, cons, "and the four CHECKs (value set and presence, for each table)")

	role := func(name string) (string, bool) {
		r, _ := stampOf(t, tx, f.rows[name])
		return r.String, r.Valid
	}
	named := func(name string) string {
		_, n := stampOf(t, tx, f.rows[name])
		return n.String
	}
	for name, want := range map[string]string{
		"requester_actor": "user", "staff_actor": "staff", "admin_actor": "admin",
		"deleted_actor": "staff", "staff_actor_names_unknown": "staff",
	} {
		got, ok := role(name)
		require.True(t, ok, name)
		require.Equal(t, want, got, "the actor's role at migration: %s", name)
	}
	for _, name := range []string{"system", "system_names_requester_and_staff", "names_not_a_uuid", "names_are_not_user_keys"} {
		_, ok := role(name)
		require.False(t, ok, "no actor, no actor role: %s", name)
	}
	require.JSONEq(t,
		fmt.Sprintf(`{%q: "user", %q: "staff"}`, f.user.String(), f.staff.String()),
		named("system_names_requester_and_staff"),
		"each id a diff names is stamped with that person's role")
	require.Empty(t, named("names_not_a_uuid"), "a non-UUID id, or an array, names nobody")
	require.Empty(t, named("names_are_not_user_keys"), "replaced_by_user_id is not a named key")
	require.JSONEq(t, fmt.Sprintf(`{%q: "staff"}`, f.gone.String()), named("array_diff_names_deleted"),
		"a deleted account keeps its role")
	require.Empty(t, named("staff_actor_names_unknown"), "an id that is no account has no stamp")

	var statusRoles []sql.NullString
	rows, err := tx.QueryContext(ctx, `SELECT changed_by_role FROM ticket_status_history ORDER BY changed_by_role NULLS LAST`)
	require.NoError(t, err)
	for rows.Next() {
		var r sql.NullString
		require.NoError(t, rows.Scan(&r))
		statusRoles = append(statusRoles, r)
	}
	require.NoError(t, rows.Close())
	require.Equal(t, []sql.NullString{{String: "admin", Valid: true}, {String: "user", Valid: true}, {}}, statusRoles,
		"a status row is stamped with its changer's role, and a row with none stays NULL")

	first := stampSnapshot098(t, tx)
	execMigrationFile(t, ctx, tx, migration098Up, nil)
	require.Equal(t, first, stampSnapshot098(t, tx), "up again changes no stamp")

	// Down removes everything the up added, and the stamps with it.
	execMigrationFile(t, ctx, tx, migration098Down, nil)
	c, tr, cons = columnsAndTriggers(t, tx)
	require.Zero(t, c+tr+cons, "down removes the columns, triggers and CHECKs")

	// A later up stamps again from the roles of that time. Nobody changed here,
	// so the stamps are the same.
	execMigrationFile(t, ctx, tx, migration098Up, nil)
	require.Equal(t, first, stampSnapshot098(t, tx), "down then up stamps from the roles at that time")
}

// TestMigration098_PresenceCheckCatchesAMissingStamp: a writer that inserts an
// entry with an actor and forgets the stamp, with the trigger disabled, is
// refused. That is the CHECK the trigger's absence would otherwise hide.
func TestMigration098_PresenceCheckCatchesAMissingStamp(t *testing.T) {
	tx, done := stand098(t)
	defer done()
	ctx := context.Background()
	f := seed98(t, tx)
	execMigrationFile(t, ctx, tx, migration098Up, nil)

	exec1(t, tx, `ALTER TABLE audit_log DISABLE TRIGGER audit_log_stamp_roles_trg`)
	_, err := tx.ExecContext(ctx, `SAVEPOINT forgot`)
	require.NoError(t, err)
	_, err = tx.ExecContext(ctx, `INSERT INTO audit_log (id, actor_id, entity_type, entity_id, action)
		VALUES ($1, $2, 'ticket', $3, 'x')`, uuid.New(), f.staff, uuid.New())
	require.Error(t, err, "an actor with no stamp is refused")
	require.Contains(t, err.Error(), "audit_log_actor_role_present")
	exec1(t, tx, `ROLLBACK TO SAVEPOINT forgot`)

	_, err = tx.ExecContext(ctx, `INSERT INTO audit_log (id, entity_type, entity_id, action)
		VALUES ($1, 'ticket', $2, 'x')`, uuid.New(), uuid.New())
	require.NoError(t, err, "no actor needs no stamp")
}
