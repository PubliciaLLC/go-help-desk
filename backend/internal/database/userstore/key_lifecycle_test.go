package userstore_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"sort"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/lib/pq"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/auditstore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/userstore"
	"github.com/publiciallc/go-help-desk/backend/internal/dbgen"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

// C-03 / F5 (1.3.0 hardening): a key outlives nothing its owner lost. A role
// change, a disable and a delete each delete the account's keys in the same
// statement that changes the account, so nothing is left to revive when the
// account comes back, and a refusal (the last administrator) deletes nothing.
//
// Everything here runs the real statements through the real service over a
// rolled-back transaction. Keys are written with SQL of the test's own, not
// authstore.CreateAPIKey, which since the same change refuses the owners these
// tests need to start from (a staff member about to be disabled is fine; a
// requester with a key is the very state being cleaned up).

type keyFixture struct {
	t     *testing.T
	ctx   context.Context
	tx    *sql.Tx
	store *userstore.Store
	svc   *user.Service
	admin user.User // a second administrator, so demoting the first is not the last-admin refusal
}

func newKeyFixture(t *testing.T) *keyFixture {
	t.Helper()
	db, closeDB := testutil.NewDB(t)
	t.Cleanup(closeDB)
	q, tx, rollback := testutil.TxQueriesTx(t, db)
	testutil.UseSecretsKey(t, tx, testAtRestKey())
	t.Cleanup(rollback)
	store := userstore.New(q).WithKey(testAtRestKey())
	f := &keyFixture{
		t: t, ctx: context.Background(), tx: tx, store: store,
		svc: user.NewService(store, auth.KeyCeiling, user.WithAuditStore(auditstore.New(q)), user.WithBcryptCost(4)),
	}
	f.admin = f.person(user.RoleAdmin)
	return f
}

func (f *keyFixture) person(role user.Role) user.User {
	f.t.Helper()
	now := time.Now().UTC()
	u := user.User{
		ID: uuid.New(), Email: "keys-" + uuid.NewString() + "@test.local", DisplayName: "Keys",
		Role: role, CreatedAt: now, UpdatedAt: now,
	}
	require.NoError(f.t, f.store.Create(f.ctx, u))
	return u
}

func (f *keyFixture) key(owner user.User, scopes ...string) uuid.UUID {
	f.t.Helper()
	id := uuid.New()
	_, err := f.tx.ExecContext(f.ctx, `INSERT INTO api_keys (id, name, hashed_token, user_id, scopes, created_at)
		VALUES ($1, 'k', $2, $3, $4, now())`, id, "h-"+id.String(), owner.ID, pq.Array(append([]string{}, scopes...)))
	require.NoError(f.t, err)
	return id
}

// keysOf is the scopes of every key the account holds, each joined with ",",
// sorted.
func (f *keyFixture) keysOf(owner user.User) []string {
	f.t.Helper()
	rows, err := f.tx.QueryContext(f.ctx, `SELECT scopes FROM api_keys WHERE user_id = $1`, owner.ID)
	require.NoError(f.t, err)
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var s []string
		require.NoError(f.t, rows.Scan(pq.Array(&s)))
		sort.Strings(s)
		j := ""
		for i, x := range s {
			if i > 0 {
				j += ","
			}
			j += x
		}
		out = append(out, j)
	}
	require.NoError(f.t, rows.Err())
	sort.Strings(out)
	return out
}

// revocations is the api_keys_revoked entries on the account: keys_revoked and
// key_revocation_reason of each, and who did it.
func (f *keyFixture) revocations(owner user.User) []map[string]any {
	f.t.Helper()
	rows, err := f.tx.QueryContext(f.ctx, `SELECT actor_id, after FROM audit_log
		WHERE entity_type = 'user' AND entity_id = $1 AND action = 'api_keys_revoked' ORDER BY created_at`, owner.ID)
	require.NoError(f.t, err)
	defer rows.Close()
	var out []map[string]any
	for rows.Next() {
		var actor uuid.NullUUID
		var raw []byte
		require.NoError(f.t, rows.Scan(&actor, &raw))
		var after map[string]any
		require.NoError(f.t, json.Unmarshal(raw, &after))
		after["actor"] = actor.Valid
		out = append(out, after)
	}
	require.NoError(f.t, rows.Err())
	return out
}

func TestSetRole_DemotionRevokesKeysOutsideTheRole(t *testing.T) {
	t.Run("admin to staff: keys within staff's ceiling stay, the rest go", func(t *testing.T) {
		f := newKeyFixture(t)
		target := f.person(user.RoleAdmin)
		bystander := f.person(user.RoleStaff)
		f.key(target, "tickets:read")                  // survives
		f.key(target, "tickets:read", "tickets:write") // survives
		f.key(target, "settings:write")                // administrator-only: goes
		f.key(target, "tickets:read", "users:read")    // one scope outside staff's list takes the key: goes
		f.key(bystander, "tickets:read", "users:read") // somebody else's key is nobody's business here

		actor := f.admin.ID
		require.NoError(t, f.svc.SetRole(f.ctx, target.ID, user.RoleStaff, &actor))

		require.Equal(t, []string{"tickets:read", "tickets:read,tickets:write"}, f.keysOf(target))
		require.Equal(t, []string{"tickets:read,users:read"}, f.keysOf(bystander))
		got, err := f.store.GetByID(f.ctx, target.ID)
		require.NoError(t, err)
		require.Equal(t, user.RoleStaff, got.Role)
		require.Equal(t, []map[string]any{{"keys_revoked": float64(2), "key_revocation_reason": "role_change", "actor": true}}, f.revocations(target))
	})

	t.Run("staff to requester: every key goes", func(t *testing.T) {
		f := newKeyFixture(t)
		target := f.person(user.RoleStaff)
		f.key(target, "tickets:read")
		f.key(target, "tickets:write")
		f.key(target) // a key with no scopes is refused on every route; a requester holds none, so it goes too

		require.NoError(t, f.svc.SetRole(f.ctx, target.ID, user.RoleUser, nil))

		require.Empty(t, f.keysOf(target))
		require.Equal(t, []map[string]any{{"keys_revoked": float64(3), "key_revocation_reason": "role_change", "actor": false}}, f.revocations(target))
	})

	t.Run("staff to administrator: nothing goes, nothing is recorded", func(t *testing.T) {
		f := newKeyFixture(t)
		target := f.person(user.RoleStaff)
		f.key(target, "tickets:read")
		f.key(target, "tickets:read", "tickets:write")

		require.NoError(t, f.svc.SetRole(f.ctx, target.ID, user.RoleAdmin, nil))

		require.Len(t, f.keysOf(target), 2)
		require.Empty(t, f.revocations(target))
	})

	t.Run("the same role again deletes only what the role never allowed", func(t *testing.T) {
		f := newKeyFixture(t)
		target := f.person(user.RoleStaff)
		f.key(target, "tickets:read")
		f.key(target, "users:read") // issued before #290 took it from staff: the next role change takes the key

		require.NoError(t, f.svc.SetRole(f.ctx, target.ID, user.RoleStaff, nil))

		require.Equal(t, []string{"tickets:read"}, f.keysOf(target))
	})
}

// The refusal and the deletion are one statement, so a refusal deletes nothing
// (DisableUserUnlessLastAdmin's comment says why they are one statement).
func TestSetRole_LastAdminRefusalRevokesNothing(t *testing.T) {
	db, closeDB := testutil.NewDB(t)
	t.Cleanup(closeDB)
	q, tx, rollback := testutil.TxQueriesTx(t, db)
	testutil.UseSecretsKey(t, tx, testAtRestKey())
	t.Cleanup(rollback)
	// Every administrator that is not ours is out of the way for this test, or
	// the one made here would not be the last.
	_, err := tx.ExecContext(context.Background(), `UPDATE users SET disabled = TRUE WHERE role = 'admin'`)
	require.NoError(t, err)
	f := &keyFixture{t: t, ctx: context.Background(), tx: tx, store: userstore.New(q).WithKey(testAtRestKey())}
	f.svc = user.NewService(f.store, auth.KeyCeiling)
	sole := f.person(user.RoleAdmin)
	f.key(sole, "settings:write")
	f.key(sole, "tickets:read")

	require.ErrorIs(t, f.svc.SetRole(f.ctx, sole.ID, user.RoleStaff, nil), user.ErrLastAdmin)
	require.ErrorIs(t, f.svc.SetRole(f.ctx, sole.ID, user.RoleUser, nil), user.ErrLastAdmin)
	require.ErrorIs(t, f.svc.Disable(f.ctx, sole.ID, nil), user.ErrLastAdmin)
	require.ErrorIs(t, f.svc.SoftDelete(f.ctx, sole.ID, nil), user.ErrLastAdmin)

	require.Equal(t, []string{"settings:write", "tickets:read"}, f.keysOf(sole), "nothing was deleted")
	require.Empty(t, f.revocations(sole))
}

func TestDisable_RevokesKeys_EnableRestoresNone(t *testing.T) {
	f := newKeyFixture(t)
	target := f.person(user.RoleStaff)
	f.key(target, "tickets:read")
	f.key(target, "tickets:read", "tickets:write")
	other := f.person(user.RoleStaff)
	f.key(other, "tickets:read")

	require.NoError(t, f.svc.Disable(f.ctx, target.ID, &f.admin.ID))
	require.Empty(t, f.keysOf(target))
	require.Equal(t, []string{"tickets:read"}, f.keysOf(other))
	require.Equal(t, []map[string]any{{"keys_revoked": float64(2), "key_revocation_reason": "disabled", "actor": true}}, f.revocations(target))

	require.NoError(t, f.svc.Enable(f.ctx, target.ID))
	require.Empty(t, f.keysOf(target), "re-enabling an account revives no credential")
}

func TestSoftDelete_RevokesKeys(t *testing.T) {
	f := newKeyFixture(t)
	target := f.person(user.RoleStaff)
	f.key(target, "tickets:read")
	f.key(target, "tickets:write")

	require.NoError(t, f.svc.SoftDelete(f.ctx, target.ID, &f.admin.ID))

	require.Empty(t, f.keysOf(target), "the key rows are gone, not merely refused")
	require.Equal(t, []map[string]any{{"keys_revoked": float64(2), "key_revocation_reason": "deleted", "actor": true}}, f.revocations(target))
}

// A statement that does not apply deletes nothing: a deleted account's keys are
// already gone, and a service user (which SoftDelete refuses) keeps its own.
func TestKeyRevocation_OnlyWhenTheStatementApplied(t *testing.T) {
	f := newKeyFixture(t)
	gone := f.person(user.RoleStaff)
	require.NoError(t, f.svc.SoftDelete(f.ctx, gone.ID, nil))
	f.key(gone, "tickets:read") // a key written after the delete (the owner-lock in CreateAPIKey stops this; here it is forced)
	require.ErrorIs(t, f.svc.SetRole(f.ctx, gone.ID, user.RoleUser, nil), user.ErrNotFound)
	require.ErrorIs(t, f.svc.Disable(f.ctx, gone.ID, nil), user.ErrNotFound)
	require.Equal(t, []string{"tickets:read"}, f.keysOf(gone), "a refused statement touched no key")

	svcUser := f.person(user.RoleStaff)
	_, err := f.tx.ExecContext(f.ctx, `UPDATE users SET service_account = TRUE WHERE id = $1`, svcUser.ID)
	require.NoError(t, err)
	f.key(svcUser, "tickets:read")
	require.ErrorIs(t, f.svc.SoftDelete(f.ctx, svcUser.ID, nil), user.ErrServiceAccount)
	require.Equal(t, []string{"tickets:read"}, f.keysOf(svcUser))
	require.Empty(t, f.revocations(svcUser))
}

// The three statements pass a requester's empty ceiling to Postgres as an
// array, never as NULL: cardinality(NULL) is NULL, and a NULL test deletes
// nothing, which is the silent failure the empty list exists to prevent.
func TestSetRoleUnlessLastAdmin_NilCeilingMeansNoKeySurvives(t *testing.T) {
	f := newKeyFixture(t)
	target := f.person(user.RoleStaff)
	f.key(target, "tickets:read")

	applied, n, err := f.store.SetRoleUnlessLastAdmin(f.ctx, target.ID, "user", nil, nil, nil)
	require.NoError(t, err)
	require.True(t, applied)
	require.EqualValues(t, 1, n)
	require.Empty(t, f.keysOf(target))
}

// The revocation entry is written in the transaction that changes the account
// and deletes the keys, by the store, not afterwards by the service on a
// context of its own: an audit entry committed apart from the change it
// describes is not an audit trail. So when the entry cannot be written the
// whole change is undone, the account as it was and every key still there,
// and the administrator is told it failed rather than left with N dead
// integrations and no record of why.
func TestKeyRevocation_AuditIsInTheSameTransaction(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	testutil.UseSecretsKey(t, db.SQL, testAtRestKey())
	t.Cleanup(closeDB)
	ctx := context.Background()
	store := userstore.NewWithDB(dbgen.New(db.SQL), db.SQL).WithKey(testAtRestKey())
	// Deliberately no audit store on the service: whatever lands in audit_log
	// was written by the store.
	svc := user.NewService(store, auth.KeyCeiling, user.WithBcryptCost(4))

	person := func(role user.Role) user.User {
		now := time.Now().UTC()
		u := user.User{ID: uuid.New(), Email: "atomic-" + uuid.NewString() + "@test.local", DisplayName: "A", Role: role, CreatedAt: now, UpdatedAt: now}
		require.NoError(t, store.Create(ctx, u))
		return u
	}
	key := func(owner user.User, scope string) {
		id := uuid.New()
		_, err := db.SQL.ExecContext(ctx, `INSERT INTO api_keys (id, name, hashed_token, user_id, scopes, created_at)
			VALUES ($1, 'k', $2, $3, $4, now())`, id, "h-"+id.String(), owner.ID, pq.Array([]string{scope}))
		require.NoError(t, err)
	}
	count := func(q string, args ...any) int {
		var n int
		require.NoError(t, db.SQL.QueryRowContext(ctx, q, args...).Scan(&n))
		return n
	}
	actor := person(user.RoleAdmin)
	person(user.RoleAdmin) // never the last administrator

	_, err := db.SQL.ExecContext(ctx, `
		CREATE FUNCTION refuse_revocation_audit() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN RAISE EXCEPTION 'audit_log refused'; END $$;
		CREATE TRIGGER refuse_revocation_audit BEFORE INSERT ON audit_log
			FOR EACH ROW WHEN (NEW.action = 'api_keys_revoked') EXECUTE FUNCTION refuse_revocation_audit()`)
	require.NoError(t, err)

	ops := []struct {
		name  string
		act   func(id uuid.UUID) error
		state string // true while the account is as it was
		after string
	}{
		{"disable", func(id uuid.UUID) error { return svc.Disable(ctx, id, &actor.ID) },
			`SELECT count(*) FROM users WHERE id = $1 AND NOT disabled`, "disabled"},
		{"delete", func(id uuid.UUID) error { return svc.SoftDelete(ctx, id, &actor.ID) },
			`SELECT count(*) FROM users WHERE id = $1 AND deleted_at IS NULL`, "deleted"},
		{"role change", func(id uuid.UUID) error { return svc.SetRole(ctx, id, user.RoleUser, &actor.ID) },
			`SELECT count(*) FROM users WHERE id = $1 AND role = 'staff'`, "role_change"},
	}
	for _, op := range ops {
		t.Run(op.name, func(t *testing.T) {
			target := person(user.RoleStaff)
			key(target, "tickets:read")
			key(target, "tickets:write")

			err := op.act(target.ID)
			require.Error(t, err, "an entry that cannot be written fails the change")
			require.Equal(t, 1, count(op.state, target.ID), "the account is as it was")
			require.Equal(t, 2, count(`SELECT count(*) FROM api_keys WHERE user_id = $1`, target.ID), "every key is still there")
			require.Zero(t, count(`SELECT count(*) FROM audit_log WHERE entity_id = $1 AND action = 'api_keys_revoked'`, target.ID))

			_, err = db.SQL.ExecContext(ctx, `ALTER TABLE audit_log DISABLE TRIGGER refuse_revocation_audit`)
			require.NoError(t, err)
			t.Cleanup(func() {
				_, _ = db.SQL.ExecContext(ctx, `ALTER TABLE audit_log ENABLE TRIGGER refuse_revocation_audit`)
			})
			require.NoError(t, op.act(target.ID))
			require.Zero(t, count(`SELECT count(*) FROM api_keys WHERE user_id = $1`, target.ID))
			var after []byte
			var actorID uuid.UUID
			require.NoError(t, db.SQL.QueryRowContext(ctx, `SELECT actor_id, after FROM audit_log
				WHERE entity_id = $1 AND action = 'api_keys_revoked'`, target.ID).Scan(&actorID, &after))
			require.Equal(t, actor.ID, actorID, "the store wrote it, and with the actor")
			require.JSONEq(t, `{"keys_revoked": 2, "key_revocation_reason": "`+op.after+`"}`, string(after))
			_, err = db.SQL.ExecContext(ctx, `ALTER TABLE audit_log ENABLE TRIGGER refuse_revocation_audit`)
			require.NoError(t, err)
		})
	}

	t.Run("a refusal never reaches the audit insert", func(t *testing.T) {
		// The last administrator: the statement applies nothing, so nothing is
		// recorded and the answer is the refusal, not the trigger's error.
		_, err := db.SQL.ExecContext(ctx, `UPDATE users SET disabled = TRUE WHERE role = 'admin' AND id <> $1`, actor.ID)
		require.NoError(t, err)
		key(actor, "settings:write")
		require.ErrorIs(t, svc.SetRole(ctx, actor.ID, user.RoleStaff, nil), user.ErrLastAdmin)
		require.ErrorIs(t, svc.Disable(ctx, actor.ID, nil), user.ErrLastAdmin)
		require.Equal(t, 1, count(`SELECT count(*) FROM api_keys WHERE user_id = $1`, actor.ID))
	})
}
