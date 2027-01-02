package database_test

import (
	"context"
	"database/sql"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

const (
	migration098Up   = "migrations/000098_audit_actor_role.up.sql"
	migration098Down = "migrations/000098_audit_actor_role.down.sql"
)

// Migration 000098 adds the role stamp to audit_log and ticket_status_history,
// and does no more than that: it touches no existing row, so it is instant at
// any size. Nothing is backfilled; the reading rule is tested on real databases
// in migration_000098_read_test.go. Run here verbatim against TEMP stand-ins, in
// a transaction that is rolled back.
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

func exec098(t *testing.T, tx *sql.Tx, stmt string, args ...any) {
	t.Helper()
	_, err := tx.ExecContext(context.Background(), stmt, args...)
	require.NoError(t, err, stmt)
}

// shape098 counts what up adds: stamp columns, triggers on the two tables, and
// the CHECKs.
func shape098(t *testing.T, tx *sql.Tx) (columns, triggers, constraints int) {
	t.Helper()
	ctx := context.Background()
	require.NoError(t, tx.QueryRowContext(ctx, `SELECT count(*) FROM information_schema.columns
		WHERE table_schema = (SELECT nspname FROM pg_namespace WHERE oid = pg_my_temp_schema())
		AND ((table_name = 'audit_log' AND column_name IN ('actor_role', 'named_roles', 'role_stamped'))
		  OR (table_name = 'ticket_status_history' AND column_name IN ('changed_by_role', 'role_stamped')))`).Scan(&columns))
	require.NoError(t, tx.QueryRowContext(ctx, `SELECT count(*) FROM pg_trigger
		WHERE tgrelid IN ('pg_temp.audit_log'::regclass, 'pg_temp.ticket_status_history'::regclass)
		AND NOT tgisinternal`).Scan(&triggers))
	require.NoError(t, tx.QueryRowContext(ctx, `SELECT count(*) FROM pg_constraint
		WHERE conrelid IN ('pg_temp.audit_log'::regclass, 'pg_temp.ticket_status_history'::regclass)
		AND (conname LIKE '%actor_role%' OR conname LIKE '%changed_by_role%')`).Scan(&constraints))
	return columns, triggers, constraints
}

// TestMigration098_AddsOnlyAndStampsNothing: up adds the columns, triggers and
// NOT VALID CHECKs, leaves every existing row unstamped and marked as written
// before the stamp, and stamps every row written after it. Up again changes
// nothing; down removes the shape.
func TestMigration098_AddsOnlyAndStampsNothing(t *testing.T) {
	tx, done := stand098(t)
	defer done()
	ctx := context.Background()

	user, staff := uuid.New(), uuid.New()
	exec098(t, tx, `INSERT INTO users (id, role) VALUES ($1, 'user'), ($2, 'staff')`, user, staff)
	old := uuid.New()
	exec098(t, tx, `INSERT INTO audit_log (id, actor_id, entity_type, entity_id, action) VALUES ($1, $2, 'ticket', $3, 'x')`,
		old, user, uuid.New())

	c, tr, cons := shape098(t, tx)
	require.Zero(t, c+tr+cons, "before up there is no stamp shape")

	execMigrationFile(t, ctx, tx, migration098Up, nil)
	c, tr, cons = shape098(t, tx)
	require.Equal(t, 5, c, "up adds the five stamp columns")
	require.Equal(t, 2, tr, "and the two insert triggers; a role change has none")
	require.Equal(t, 4, cons, "and the four CHECKs")
	var snap sql.NullString
	require.NoError(t, tx.QueryRowContext(ctx, `SELECT to_regclass('audit_role_snapshot')::text`).Scan(&snap))
	require.True(t, snap.Valid, "the snapshot of account roles exists")

	// The row written before up is untouched: no stamp, and marked as written
	// before the stamp, which is what lets the CHECKs leave it legal.
	var role sql.NullString
	var filled bool
	require.NoError(t, tx.QueryRowContext(ctx, `SELECT actor_role, role_stamped FROM audit_log WHERE id = $1`, old).Scan(&role, &filled))
	require.False(t, role.Valid, "an existing row is not stamped by the migration")
	require.False(t, filled, "and is marked as written before the stamp")

	// A row written after up is stamped at once, and marked filled.
	fresh := uuid.New()
	exec098(t, tx, `INSERT INTO audit_log (id, actor_id, entity_type, entity_id, action) VALUES ($1, $2, 'ticket', $3, 'x')`,
		fresh, staff, uuid.New())
	require.NoError(t, tx.QueryRowContext(ctx, `SELECT actor_role, role_stamped FROM audit_log WHERE id = $1`, fresh).Scan(&role, &filled))
	require.Equal(t, "staff", role.String)
	require.True(t, filled)

	// Up again: the objects exist, nothing is changed.
	execMigrationFile(t, ctx, tx, migration098Up, nil)
	c2, tr2, cons2 := shape098(t, tx)
	require.Equal(t, []int{5, 2, 4}, []int{c2, tr2, cons2}, "up again keeps the same shape")

	execMigrationFile(t, ctx, tx, migration098Down, nil)
	c, tr, cons = shape098(t, tx)
	require.Zero(t, c+tr+cons, "down removes the columns, triggers and CHECKs")

	execMigrationFile(t, ctx, tx, migration098Up, nil)
	c, tr, cons = shape098(t, tx)
	require.Equal(t, []int{5, 2, 4}, []int{c, tr, cons}, "down then up rebuilds the shape")
}

// TestMigration098_PresenceCheckCatchesAMissingStamp: a writer that inserts an
// entry with an actor and forgets the stamp, with the trigger disabled, is refused,
// on both tables. The CHECKs are NOT VALID, which still applies to every new row.
func TestMigration098_PresenceCheckCatchesAMissingStamp(t *testing.T) {
	tx, done := stand098(t)
	defer done()
	ctx := context.Background()
	staff := uuid.New()
	exec098(t, tx, `INSERT INTO users (id, role) VALUES ($1, 'staff')`, staff)
	execMigrationFile(t, ctx, tx, migration098Up, nil)

	exec098(t, tx, `ALTER TABLE ticket_status_history DISABLE TRIGGER ticket_status_history_stamp_role_trg`)
	exec098(t, tx, `SAVEPOINT hist`)
	_, err := tx.ExecContext(ctx, `INSERT INTO ticket_status_history (id, changed_by_user_id) VALUES ($1, $2)`, uuid.New(), staff)
	require.Error(t, err, "a status row with an actor and no stamp is refused")
	require.Contains(t, err.Error(), "ticket_status_history_changed_by_role_present")
	exec098(t, tx, `ROLLBACK TO SAVEPOINT hist`)
	exec098(t, tx, `ALTER TABLE ticket_status_history ENABLE TRIGGER ticket_status_history_stamp_role_trg`)

	exec098(t, tx, `ALTER TABLE audit_log DISABLE TRIGGER audit_log_stamp_roles_trg`)
	exec098(t, tx, `SAVEPOINT forgot`)
	_, err = tx.ExecContext(ctx, `INSERT INTO audit_log (id, actor_id, entity_type, entity_id, action)
		VALUES ($1, $2, 'ticket', $3, 'x')`, uuid.New(), staff, uuid.New())
	require.Error(t, err, "an actor with no stamp is refused")
	require.Contains(t, err.Error(), "audit_log_actor_role_present")
	exec098(t, tx, `ROLLBACK TO SAVEPOINT forgot`)

	_, err = tx.ExecContext(ctx, `INSERT INTO audit_log (id, entity_type, entity_id, action)
		VALUES ($1, 'ticket', $2, 'x')`, uuid.New(), uuid.New())
	require.NoError(t, err, "no actor needs no stamp")
}

// TestMigration098_LocksBothTablesFirstInTheApplicationsOrder: the first statement
// of up takes ACCESS EXCLUSIVE on ticket_status_history and then audit_log, in the
// order the ticket code writes them, and both locks are held by the migration's
// transaction once it has run.
func TestMigration098_LocksBothTablesFirstInTheApplicationsOrder(t *testing.T) {
	sqlBytes, err := os.ReadFile(migration098Up)
	require.NoError(t, err)
	text := string(sqlBytes)
	lock := strings.Index(text, "LOCK TABLE ticket_status_history, audit_log IN ACCESS EXCLUSIVE MODE;")
	require.GreaterOrEqual(t, lock, 0, "the lock statement, in this order")
	require.Less(t, lock, strings.Index(text, "ALTER TABLE"), "before any change")

	tx, done := stand098(t)
	defer done()
	ctx := context.Background()
	execMigrationFile(t, ctx, tx, migration098Up, nil)
	var held int
	require.NoError(t, tx.QueryRowContext(ctx, `SELECT count(*) FROM pg_locks
		WHERE pid = pg_backend_pid() AND locktype = 'relation' AND mode = 'AccessExclusiveLock'
		AND relation IN ('pg_temp.audit_log'::regclass, 'pg_temp.ticket_status_history'::regclass)`).Scan(&held))
	require.Equal(t, 2, held, "both tables are locked by the migration's transaction")
}
