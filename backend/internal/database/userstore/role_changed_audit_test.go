package userstore_test

import (
	"encoding/json"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// A role change writes one user.role_changed entry in the transaction that
// changes the role: its actor, the account and the role it moves to. The role
// before is not written: it cannot be read exactly without a lock the change
// does not take (a stale value would be worse than none), and the previous
// role is in the account's earlier entries. The copy-row counts the design asked
// for (cc_grants_widened, cc_grants_narrowed) need that role, so they are not
// written either.

type roleEntry struct {
	actor bool
	after map[string]any
}

func (f *keyFixture) roleChanges(owner user.User) []roleEntry {
	f.t.Helper()
	rows, err := f.tx.QueryContext(f.ctx, `SELECT actor_id, after FROM audit_log
		WHERE entity_type = 'user' AND entity_id = $1 AND action = 'user.role_changed' ORDER BY created_at`, owner.ID)
	require.NoError(f.t, err)
	defer rows.Close()
	var out []roleEntry
	for rows.Next() {
		var actor uuid.NullUUID
		var rawAfter []byte
		require.NoError(f.t, rows.Scan(&actor, &rawAfter))
		var e roleEntry
		e.actor = actor.Valid
		require.NoError(f.t, json.Unmarshal(rawAfter, &e.after))
		out = append(out, e)
	}
	require.NoError(f.t, rows.Err())
	return out
}

func TestRoleChange_WritesOneEntryWithTheNewRole(t *testing.T) {
	f := newKeyFixture(t)
	target := f.person(user.RoleStaff)

	applied, _, err := f.store.SetRoleUnlessLastAdmin(f.ctx, target.ID, "user", nil, &f.admin.ID)
	require.NoError(t, err)
	require.True(t, applied)

	entries := f.roleChanges(target)
	require.Len(t, entries, 1)
	assert.True(t, entries[0].actor)
	assert.Equal(t, map[string]any{"role": "user"}, entries[0].after)
}

// The role an account already holds changes nothing, so it writes no entry.
// The administrator's PATCH sends the role it already holds on most edits.
func TestRoleChange_SameRoleWritesNoEntry(t *testing.T) {
	f := newKeyFixture(t)
	target := f.person(user.RoleStaff)

	_, _, err := f.store.SetRoleUnlessLastAdmin(f.ctx, target.ID, "staff", nil, &f.admin.ID)
	require.NoError(t, err)
	assert.Empty(t, f.roleChanges(target))
}
