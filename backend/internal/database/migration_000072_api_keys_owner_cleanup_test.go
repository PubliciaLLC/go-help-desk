package database_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"sort"
	"testing"
	"time"

	"github.com/golang-migrate/migrate/v4"
	"github.com/golang-migrate/migrate/v4/source/iofs"
	"github.com/google/uuid"
	"github.com/lib/pq"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database"
	"github.com/publiciallc/go-help-desk/backend/internal/database/userstore"
	"github.com/publiciallc/go-help-desk/backend/internal/dbgen"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

const (
	migrationKeysUp   = "migrations/000072_api_keys_owner_cleanup.up.sql"
	migrationKeysDown = "migrations/000072_api_keys_owner_cleanup.down.sql"

	// The query the upgrade notes tell an operator to run first (contract
	// C-03, WP-Z): who is about to lose keys, and how many.
	preUpgradeKeysQuery = `SELECT u.email, count(*) FROM api_keys k JOIN users u ON u.id = k.user_id WHERE u.deleted_at IS NOT NULL OR u.disabled OR u.role = 'user' GROUP BY 1`
)

// Migration 000072 (1.3.0 hardening, C-03) deletes the keys whose owner is
// deleted, disabled or a requester, and writes one api_keys_revoked entry per
// affected account, in the same statement. It runs here, verbatim, in a
// transaction that is rolled back; the migration also ran on this database when
// the schema was built, which the last assertion confirms.
//
// What it must not touch: an active staff key, an active administrator's key,
// and a staff key holding users:read (a scope staff stopped being offered in
// #290, which works today within the role check, and which a release is not the
// moment to delete).
func TestMigration072_KeyCleanup(t *testing.T) {
	db, closeDB := testutil.NewDB(t)
	defer closeDB()
	ctx := context.Background()
	tx, err := db.SQL.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()
	us := userstore.New(dbgen.New(tx))

	mk := func(role user.Role) user.User {
		now := time.Now().UTC()
		u := user.User{
			ID: uuid.New(), Email: "m72-" + uuid.NewString() + "@test.local", DisplayName: "M72",
			Role: role, CreatedAt: now, UpdatedAt: now,
		}
		require.NoError(t, us.Create(ctx, u))
		return u
	}
	key := func(owner user.User, scopes ...string) {
		_, err := tx.ExecContext(ctx, `INSERT INTO api_keys (id, name, hashed_token, user_id, scopes, created_at)
			VALUES ($1, 'k', $2, $3, $4, now())`, uuid.New(), "h-"+uuid.NewString(), owner.ID, pq.Array(scopes))
		require.NoError(t, err)
	}

	activeStaff, activeAdmin := mk(user.RoleStaff), mk(user.RoleAdmin)
	disabledStaff, deletedStaff := mk(user.RoleStaff), mk(user.RoleStaff)
	requester, legacyUsersRead := mk(user.RoleUser), mk(user.RoleStaff)
	disabledAndDeleted := mk(user.RoleStaff)
	_, err = tx.ExecContext(ctx, `UPDATE users SET disabled = TRUE WHERE id = ANY($1)`, pq.Array([]uuid.UUID{disabledStaff.ID, disabledAndDeleted.ID}))
	require.NoError(t, err)
	_, err = tx.ExecContext(ctx, `UPDATE users SET deleted_at = now() WHERE id = ANY($1)`, pq.Array([]uuid.UUID{deletedStaff.ID, disabledAndDeleted.ID}))
	require.NoError(t, err)

	key(activeStaff, "tickets:read")
	key(activeAdmin, "settings:write")
	key(disabledStaff, "tickets:read")
	key(disabledStaff, "tickets:write")
	key(deletedStaff, "tickets:read")
	key(requester, "tickets:read")
	key(requester, "tickets:write")
	key(requester, "groups:read")
	key(legacyUsersRead, "users:read")
	key(disabledAndDeleted, "tickets:read") // counted once, as one account

	mine := []uuid.UUID{activeStaff.ID, activeAdmin.ID, disabledStaff.ID, deletedStaff.ID, requester.ID, legacyUsersRead.ID, disabledAndDeleted.ID}
	keysOf := func() map[uuid.UUID]int {
		rows, err := tx.QueryContext(ctx, `SELECT user_id, count(*) FROM api_keys WHERE user_id = ANY($1) GROUP BY 1`, pq.Array(mine))
		require.NoError(t, err)
		defer rows.Close()
		out := map[uuid.UUID]int{}
		for rows.Next() {
			var id uuid.UUID
			var n int
			require.NoError(t, rows.Scan(&id, &n))
			out[id] = n
		}
		require.NoError(t, rows.Err())
		return out
	}
	revocations := func() map[uuid.UUID]map[string]any {
		rows, err := tx.QueryContext(ctx, `SELECT entity_id, actor_id IS NULL, after FROM audit_log
			WHERE entity_type = 'user' AND action = 'api_keys_revoked' AND entity_id = ANY($1)`, pq.Array(mine))
		require.NoError(t, err)
		defer rows.Close()
		out := map[uuid.UUID]map[string]any{}
		for rows.Next() {
			var id uuid.UUID
			var noActor bool
			var raw []byte
			require.NoError(t, rows.Scan(&id, &noActor, &raw))
			require.NotContains(t, out, id, "one entry per affected account")
			require.True(t, noActor, "no person is behind a migration")
			var after map[string]any
			require.NoError(t, json.Unmarshal(raw, &after))
			out[id] = after
		}
		require.NoError(t, rows.Err())
		return out
	}

	// The pre-upgrade query names exactly the accounts that are about to lose
	// keys, with their counts. (Other rows in a shared test database may
	// appear too; only this test's accounts are asserted.)
	before := map[string]int{}
	rows, err := tx.QueryContext(ctx, preUpgradeKeysQuery)
	require.NoError(t, err)
	for rows.Next() {
		var email string
		var n int
		require.NoError(t, rows.Scan(&email, &n))
		before[email] = n
	}
	require.NoError(t, rows.Err())
	require.NoError(t, rows.Close())
	require.Equal(t, 2, before[disabledStaff.Email])
	require.Equal(t, 1, before[deletedStaff.Email])
	require.Equal(t, 3, before[requester.Email])
	require.Equal(t, 1, before[disabledAndDeleted.Email])
	require.NotContains(t, before, activeStaff.Email)
	require.NotContains(t, before, activeAdmin.Email)
	require.NotContains(t, before, legacyUsersRead.Email)

	execMigrationFile(t, ctx, tx, migrationKeysUp, nil)

	require.Equal(t, map[uuid.UUID]int{activeStaff.ID: 1, activeAdmin.ID: 1, legacyUsersRead.ID: 1}, keysOf(),
		"exactly the active staff, the active administrator and the users:read key remain")
	got := revocations()
	require.Len(t, got, 4, "one entry per affected account")
	want := map[uuid.UUID]float64{disabledStaff.ID: 2, deletedStaff.ID: 1, requester.ID: 3, disabledAndDeleted.ID: 1}
	for id, n := range want {
		require.Equal(t, map[string]any{"keys_revoked": n, "key_revocation_reason": "upgrade"}, got[id])
		// What the audit view will show of it.
		_, shown := audit.Redact(nil, got[id])
		require.Equal(t, got[id], shown, "the audit view shows both keys of the entry")
	}

	// The notes' query now returns none of this test's accounts.
	rows, err = tx.QueryContext(ctx, preUpgradeKeysQuery)
	require.NoError(t, err)
	var after []string
	for rows.Next() {
		var email string
		var n int
		require.NoError(t, rows.Scan(&email, &n))
		after = append(after, email)
	}
	require.NoError(t, rows.Close())
	sort.Strings(after)
	for _, a := range after {
		require.NotContains(t, []string{disabledStaff.Email, deletedStaff.Email, requester.Email, disabledAndDeleted.Email}, a)
	}

	// up, down, up: the down migration changes nothing and says so, and a second
	// up finds nothing to delete and adds no entry.
	execMigrationFile(t, ctx, tx, migrationKeysDown, nil)
	require.Len(t, revocations(), 4, "the audit entries stay: they record what happened")
	require.Len(t, keysOf(), 3, "deleted keys are not restored")
	execMigrationFile(t, ctx, tx, migrationKeysUp, nil)
	require.Len(t, revocations(), 4, "a second run writes nothing more")
	require.Len(t, keysOf(), 3)
}

// The migration runner applied 000072 when this database was built.
func TestMigration072_IsApplied(t *testing.T) {
	db, closeDB := testutil.NewDB(t)
	defer closeDB()
	var v int
	require.NoError(t, db.SQL.QueryRow(`SELECT version FROM schema_migrations`).Scan(&v))
	require.GreaterOrEqual(t, v, 72)
}

// The same migration through the real runner, on a database that is at 000071
// and holds what a 1.2 install holds: up (the keys go, one entry per account),
// down (a no-op that says so), up again (nothing more goes, nothing more is
// written).
func TestMigration072_RunnerUpDownUp(t *testing.T) {
	url := scratchDatabase(t)
	src, err := iofs.New(database.MigrationFiles(), ".")
	require.NoError(t, err)
	m, err := migrate.NewWithSourceInstance("iofs", src, database.MigrateURL(url))
	require.NoError(t, err)
	defer func() { _, _ = m.Close() }()
	require.NoError(t, m.Migrate(71))

	db, err := sql.Open("pgx", url)
	require.NoError(t, err)
	defer db.Close()
	exec := func(q string, args ...any) {
		t.Helper()
		_, err := db.Exec(q, args...)
		require.NoError(t, err, q)
	}
	account := func(role string, disabled, deleted bool) uuid.UUID {
		id := uuid.New()
		exec(`INSERT INTO users (id, email, display_name, role, disabled, deleted_at)
			VALUES ($1, $2, 'U', $3, $4, CASE WHEN $5 THEN now() END)`, id, id.String()+"@test.local", role, disabled, deleted)
		return id
	}
	key := func(owner uuid.UUID, scopes ...string) {
		exec(`INSERT INTO api_keys (id, name, hashed_token, user_id, scopes) VALUES ($1, 'k', $2, $3, $4)`,
			uuid.New(), uuid.NewString(), owner, pq.Array(scopes))
	}
	staff, admin := account("staff", false, false), account("admin", false, false)
	off, gone, requester := account("staff", true, false), account("staff", false, true), account("user", false, false)
	key(staff, "tickets:read")
	key(admin, "settings:write")
	key(off, "tickets:read")
	key(off, "tickets:write")
	key(gone, "tickets:read")
	key(requester, "tickets:read")

	counts := func() (keys map[uuid.UUID]int, entries map[uuid.UUID]float64) {
		keys, entries = map[uuid.UUID]int{}, map[uuid.UUID]float64{}
		rows, err := db.Query(`SELECT user_id, count(*) FROM api_keys GROUP BY 1`)
		require.NoError(t, err)
		for rows.Next() {
			var id uuid.UUID
			var n int
			require.NoError(t, rows.Scan(&id, &n))
			keys[id] = n
		}
		require.NoError(t, rows.Close())
		rows, err = db.Query(`SELECT entity_id, after FROM audit_log WHERE action = 'api_keys_revoked'`)
		require.NoError(t, err)
		for rows.Next() {
			var id uuid.UUID
			var raw []byte
			require.NoError(t, rows.Scan(&id, &raw))
			var after map[string]any
			require.NoError(t, json.Unmarshal(raw, &after))
			require.Equal(t, "upgrade", after["key_revocation_reason"])
			entries[id] = after["keys_revoked"].(float64)
		}
		require.NoError(t, rows.Close())
		return keys, entries
	}

	require.NoError(t, m.Migrate(72))
	keys, entries := counts()
	require.Equal(t, map[uuid.UUID]int{staff: 1, admin: 1}, keys)
	require.Equal(t, map[uuid.UUID]float64{off: 2, gone: 1, requester: 1}, entries)

	require.NoError(t, m.Migrate(71), "the down migration runs")
	keys, entries = counts()
	require.Equal(t, map[uuid.UUID]int{staff: 1, admin: 1}, keys, "deleted keys stay deleted")
	require.Len(t, entries, 3, "the entries stay")

	require.NoError(t, m.Migrate(72))
	keys, entries = counts()
	require.Equal(t, map[uuid.UUID]int{staff: 1, admin: 1}, keys)
	require.Len(t, entries, 3, "nothing is written twice")
}
