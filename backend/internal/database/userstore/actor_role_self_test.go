package userstore_test

import (
	"database/sql"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// An administrator who changes their own role acted as an administrator when
// they did it. The role change is written after the UPDATE, in the same
// transaction, so the trigger would stamp the role they now hold. userstore
// stamps the role before the change for that one case (owner decision Q3).

// stampOfEntries is the actor_role of every audit row for the entity and action,
// in the order written.
func stampOfEntries(t *testing.T, f *keyFixture, entity uuid.UUID, action string) []sql.NullString {
	t.Helper()
	rows, err := f.tx.QueryContext(f.ctx, `SELECT actor_role FROM audit_log
		WHERE entity_id = $1 AND action = $2 ORDER BY created_at, id`, entity, action)
	require.NoError(t, err)
	defer rows.Close()
	var out []sql.NullString
	for rows.Next() {
		var r sql.NullString
		require.NoError(t, rows.Scan(&r))
		out = append(out, r)
	}
	require.NoError(t, rows.Err())
	return out
}

func TestSetRole_SelfDemotionStampsTheRoleBefore(t *testing.T) {
	f := newKeyFixture(t)
	// A second administrator, so the last-administrator guard lets f.admin go.
	other := f.person(user.RoleAdmin)
	f.key(f.admin, "groups:read")
	app, clientID := seedApp(t, f.ctx, f.tx)
	seedConnection(t, f.ctx, f.tx, f.admin.ID, app, clientID)

	applied, _, err := f.store.SetRoleUnlessLastAdmin(f.ctx, f.admin.ID, "user", nil, []uuid.UUID{other.ID}, &f.admin.ID)
	require.NoError(t, err)
	require.True(t, applied)

	roles := stampOfEntries(t, f, f.admin.ID, "user.role_changed")
	require.Equal(t, []sql.NullString{{String: "admin", Valid: true}}, roles,
		"the role change is stamped with the administrator's role before it")
	keys := stampOfEntries(t, f, f.admin.ID, "api_keys_revoked")
	require.NotEmpty(t, keys, "the key revocation of the same change is written")
	for _, r := range keys {
		require.Equal(t, "admin", r.String, "and stamped the same way")
	}
	conns := stampOfEntries(t, f, f.admin.ID, "connections_revoked")
	require.NotEmpty(t, conns, "the connection revocation of the same change is written")
	for _, r := range conns {
		require.Equal(t, "admin", r.String, "and stamped the same way")
	}

	// The same administrator, a moment later, acts as a requester: that entry is
	// stamped with the role they hold now. The explicit value is for the change
	// alone.
	later := uuid.New()
	_, err = f.tx.ExecContext(f.ctx, `INSERT INTO audit_log (id, actor_id, entity_type, entity_id, action)
		VALUES ($1, $2, 'ticket', $3, 'later')`, later, f.admin.ID, uuid.New())
	require.NoError(t, err)
	var now sql.NullString
	require.NoError(t, f.tx.QueryRowContext(f.ctx, `SELECT actor_role FROM audit_log WHERE id = $1`, later).Scan(&now))
	require.Equal(t, "user", now.String)

	// Control: another administrator changing a person's role is stamped with
	// the changer's role by the trigger, as every other entry is.
	target := f.person(user.RoleStaff)
	applied, _, err = f.store.SetRoleUnlessLastAdmin(f.ctx, target.ID, "user", nil, []uuid.UUID{f.admin.ID, other.ID}, &other.ID)
	require.NoError(t, err)
	require.True(t, applied)
	require.Equal(t, []sql.NullString{{String: "admin", Valid: true}}, stampOfEntries(t, f, target.ID, "user.role_changed"))
}
