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
// changes the role: its actor, the account, the role before and after, and how
// many copy rows (ticket_ccs) changed their tier with it (T4, owner decision).
// The counts are counts only; no address is written.

type roleEntry struct {
	actor  bool
	before map[string]any
	after  map[string]any
}

func (f *keyFixture) roleChanges(owner user.User) []roleEntry {
	f.t.Helper()
	rows, err := f.tx.QueryContext(f.ctx, `SELECT actor_id, before, after FROM audit_log
		WHERE entity_type = 'user' AND entity_id = $1 AND action = 'user.role_changed' ORDER BY created_at`, owner.ID)
	require.NoError(f.t, err)
	defer rows.Close()
	var out []roleEntry
	for rows.Next() {
		var actor uuid.NullUUID
		var rawBefore, rawAfter []byte
		require.NoError(f.t, rows.Scan(&actor, &rawBefore, &rawAfter))
		var e roleEntry
		e.actor = actor.Valid
		require.NoError(f.t, json.Unmarshal(rawBefore, &e.before))
		require.NoError(f.t, json.Unmarshal(rawAfter, &e.after))
		out = append(out, e)
	}
	require.NoError(f.t, rows.Err())
	return out
}

// ticketID inserts a ticket for copy rows to hang from.
func (f *keyFixture) ticketID() uuid.UUID {
	f.t.Helper()
	cat, id := uuid.New(), uuid.New()
	_, err := f.tx.ExecContext(f.ctx, `INSERT INTO categories (id, name) VALUES ($1, $2)`, cat, "CC-"+cat.String())
	require.NoError(f.t, err)
	_, err = f.tx.ExecContext(f.ctx, `INSERT INTO tickets (id, tracking_number, subject, category_id, status_id, guest_email, description_format, source_channel)
		VALUES ($1, $2, 'x', $3, (SELECT id FROM statuses LIMIT 1), 'g@example.test', 'plain', 'web')`, id, "RC-"+id.String(), cat)
	require.NoError(f.t, err)
	return id
}

// copyRow inserts a copy row on a ticket. owner is nil for an email-only row.
func (f *keyFixture) copyRow(ticket uuid.UUID, owner *user.User, addedBy string, canReply, staffGrant bool) {
	f.t.Helper()
	var uid uuid.NullUUID
	email := "copy-" + uuid.NewString() + "@test.local"
	if owner != nil {
		uid = uuid.NullUUID{UUID: owner.ID, Valid: true}
		email = owner.Email
	}
	_, err := f.tx.ExecContext(f.ctx, `INSERT INTO ticket_ccs (id, ticket_id, email, user_id, added_by, can_reply, staff_grant)
		VALUES ($1, $2, $3, $4, $5, $6, $7)`, uuid.New(), ticket, email, uid, addedBy, canReply, staffGrant)
	require.NoError(f.t, err)
}

func TestRoleChange_WritesOneEntryWithBeforeAndAfter(t *testing.T) {
	f := newKeyFixture(t)
	target := f.person(user.RoleStaff)

	applied, _, err := f.store.SetRoleUnlessLastAdmin(f.ctx, target.ID, "user", nil, nil, &f.admin.ID)
	require.NoError(t, err)
	require.True(t, applied)

	entries := f.roleChanges(target)
	require.Len(t, entries, 1)
	assert.True(t, entries[0].actor)
	assert.Equal(t, map[string]any{"role": "staff"}, entries[0].before)
	assert.Equal(t, map[string]any{"role": "user", "cc_grants_widened": float64(0), "cc_grants_narrowed": float64(0)}, entries[0].after)
}

// The role an account already holds changes nothing, so it writes no entry.
// The administrator's PATCH sends the role it already holds on most edits.
func TestRoleChange_SameRoleWritesNoEntry(t *testing.T) {
	f := newKeyFixture(t)
	target := f.person(user.RoleStaff)

	_, _, err := f.store.SetRoleUnlessLastAdmin(f.ctx, target.ID, "staff", nil, nil, &f.admin.ID)
	require.NoError(t, err)
	assert.Empty(t, f.roleChanges(target))
}

// Only the copy rows whose tier the role moves are counted: a linked row with
// a staff grant, when the role crosses the staff line. A requester's row, an
// email-only row and a row on another account are not.
func TestRoleChange_CountsWidenedAndNarrowed(t *testing.T) {
	cases := []struct {
		name         string
		from, to     user.Role
		rows         func(f *keyFixture, owner user.User)
		wantWidened  float64
		wantNarrowed float64
	}{
		{
			name: "promotion to staff widens each granted linked row",
			from: user.RoleUser, to: user.RoleStaff,
			rows: func(f *keyFixture, owner user.User) {
				f.copyRow(f.ticketID(), &owner, "staff", true, true)
				f.copyRow(f.ticketID(), &owner, "requester", true, true)
				f.copyRow(f.ticketID(), &owner, "requester", true, false)
				f.copyRow(f.ticketID(), nil, "staff", false, true)
			},
			wantWidened: 2,
		},
		{
			name: "demotion from staff narrows each granted linked row",
			from: user.RoleStaff, to: user.RoleUser,
			rows: func(f *keyFixture, owner user.User) {
				f.copyRow(f.ticketID(), &owner, "staff", true, true)
			},
			wantNarrowed: 1,
		},
		{
			name: "staff to admin moves no tier",
			from: user.RoleStaff, to: user.RoleAdmin,
			rows: func(f *keyFixture, owner user.User) {
				f.copyRow(f.ticketID(), &owner, "staff", true, true)
			},
		},
		{
			name: "promotion with no granted rows counts nothing",
			from: user.RoleUser, to: user.RoleStaff,
			rows: func(f *keyFixture, owner user.User) {
				f.copyRow(f.ticketID(), &owner, "requester", true, false)
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newKeyFixture(t)
			target := f.person(tc.from)
			tc.rows(f, target)

			applied, _, err := f.store.SetRoleUnlessLastAdmin(f.ctx, target.ID, string(tc.to), nil, nil, &f.admin.ID)
			require.NoError(t, err)
			require.True(t, applied)

			entries := f.roleChanges(target)
			require.Len(t, entries, 1)
			assert.Equal(t, tc.wantWidened, entries[0].after["cc_grants_widened"])
			assert.Equal(t, tc.wantNarrowed, entries[0].after["cc_grants_narrowed"])
		})
	}
}
