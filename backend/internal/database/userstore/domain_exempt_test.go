package userstore_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/userstore"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

func (f *keyFixture) exempt(id uuid.UUID) bool {
	f.t.Helper()
	var b bool
	require.NoError(f.t, f.tx.QueryRowContext(f.ctx, `SELECT domain_exempt FROM users WHERE id = $1`, id).Scan(&b))
	return b
}

// A new administrator, and one promoted later, start without the exemption, and
// the row the store reads carries what the column says.
func TestDomainExempt_NewAndPromotedStartOff(t *testing.T) {
	f := newKeyFixture(t)
	created := f.person(user.RoleAdmin)
	require.False(t, f.exempt(created.ID))

	staff := f.person(user.RoleStaff)
	_, _, err := f.store.SetRoleUnlessLastAdmin(f.ctx, staff.ID, "admin", nil, nil, &f.admin.ID)
	require.NoError(t, err)
	require.False(t, f.exempt(staff.ID), "promotion starts OFF")

	_, err = f.tx.ExecContext(f.ctx, `UPDATE users SET domain_exempt = TRUE WHERE id = $1`, created.ID)
	require.NoError(t, err)
	got, err := f.store.GetByID(f.ctx, created.ID)
	require.NoError(t, err)
	assert.True(t, got.DomainExempt, "convertRow maps the column")
	other, err := f.store.GetByID(f.ctx, staff.ID)
	require.NoError(t, err)
	assert.False(t, other.DomainExempt)
}

// Demotion clears the flag in the role statement (the CHECK would refuse the
// demotion otherwise), and the user.role_changed entry says it did.
func TestSetUserRoleUnlessLastAdmin_DemotionClearsExemption(t *testing.T) {
	f := newKeyFixture(t)
	target := f.person(user.RoleAdmin)
	_, err := f.tx.ExecContext(f.ctx, `UPDATE users SET domain_exempt = TRUE WHERE id = $1`, target.ID)
	require.NoError(t, err)

	applied, _, err := f.store.SetRoleUnlessLastAdmin(f.ctx, target.ID, "staff", nil, nil, &f.admin.ID)
	require.NoError(t, err)
	require.True(t, applied)
	require.False(t, f.exempt(target.ID))

	entries := f.roleChanges(target)
	require.Len(t, entries, 1)
	assert.Equal(t, map[string]any{"role": "admin", "domain_exempt": true}, entries[0].before)
	assert.Equal(t, map[string]any{"role": "staff", "domain_exempt": false,
		"cc_grants_widened": float64(0), "cc_grants_narrowed": float64(0)}, entries[0].after)

	// Re-promotion starts OFF, and an administrator who was not exempt records nothing about it.
	applied, _, err = f.store.SetRoleUnlessLastAdmin(f.ctx, target.ID, "admin", nil, nil, &f.admin.ID)
	require.NoError(t, err)
	require.True(t, applied)
	require.False(t, f.exempt(target.ID))
	_, _, err = f.store.SetRoleUnlessLastAdmin(f.ctx, target.ID, "user", nil, nil, &f.admin.ID)
	require.NoError(t, err)
	entries = f.roleChanges(target)
	require.Len(t, entries, 3)
	assert.NotContains(t, entries[2].before, "domain_exempt")
	assert.NotContains(t, entries[2].after, "domain_exempt")
}

func TestSetDomainExemption_WritesTheFlagAndOneEntry(t *testing.T) {
	f := newKeyFixture(t)
	target := f.person(user.RoleAdmin)

	applied, err := f.store.SetDomainExemption(f.ctx, target.ID, true, &f.admin.ID)
	require.NoError(t, err)
	require.True(t, applied)
	require.True(t, f.exempt(target.ID))

	// The value it already holds: no write, no entry.
	applied, err = f.store.SetDomainExemption(f.ctx, target.ID, true, &f.admin.ID)
	require.NoError(t, err)
	require.False(t, applied)

	applied, err = f.store.SetDomainExemption(f.ctx, target.ID, false, &f.admin.ID)
	require.NoError(t, err)
	require.True(t, applied)
	require.False(t, f.exempt(target.ID))

	rows, err := f.tx.QueryContext(f.ctx, `SELECT before::text, after::text, actor_id FROM audit_log
		WHERE entity_type = 'user' AND entity_id = $1 AND action = 'user.domain_exemption_changed' ORDER BY created_at`, target.ID)
	require.NoError(t, err)
	defer rows.Close()
	var got [][2]string
	for rows.Next() {
		var b, a string
		var actor uuid.UUID
		require.NoError(t, rows.Scan(&b, &a, &actor))
		require.Equal(t, f.admin.ID, actor)
		got = append(got, [2]string{b, a})
	}
	require.NoError(t, rows.Err())
	assert.Equal(t, [][2]string{
		{`{"domain_exempt": false}`, `{"domain_exempt": true}`},
		{`{"domain_exempt": true}`, `{"domain_exempt": false}`},
	}, got)
}

// Only a live administrator takes it: staff, users and deleted rows apply nothing.
func TestSetDomainExemption_OnlyALiveAdministrator(t *testing.T) {
	f := newKeyFixture(t)
	staff := f.person(user.RoleStaff)
	applied, err := f.store.SetDomainExemption(f.ctx, staff.ID, true, &f.admin.ID)
	require.NoError(t, err)
	require.False(t, applied)
	require.False(t, f.exempt(staff.ID))

	gone := f.person(user.RoleAdmin)
	_, err = f.tx.ExecContext(f.ctx, `UPDATE users SET deleted_at = now() WHERE id = $1`, gone.ID)
	require.NoError(t, err)
	applied, err = f.store.SetDomainExemption(f.ctx, gone.ID, true, &f.admin.ID)
	require.NoError(t, err)
	require.False(t, applied)
}

// The flag and its entry are one transaction: an entry the database refuses (an
// actor that is no user) undoes the flag. Needs a database that really commits.
func TestSetDomainExemption_RolledBackWithItsEntry(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	t.Cleanup(closeDB)
	ctx := context.Background()
	store := userstore.NewWithDB(db.Queries, db.SQL)
	now := time.Now().UTC()
	target := user.User{ID: uuid.New(), Email: "rb-" + uuid.NewString() + "@test.local", DisplayName: "RB",
		Role: user.RoleAdmin, CreatedAt: now, UpdatedAt: now}
	require.NoError(t, store.Create(ctx, target))

	ghost := uuid.New()
	_, err := store.SetDomainExemption(ctx, target.ID, true, &ghost)
	require.Error(t, err)
	var b bool
	require.NoError(t, db.SQL.QueryRow(`SELECT domain_exempt FROM users WHERE id = $1`, target.ID).Scan(&b))
	require.False(t, b, "the flag is as it was")
	var n int
	require.NoError(t, db.SQL.QueryRow(`SELECT count(*) FROM audit_log WHERE entity_id = $1`, target.ID).Scan(&n))
	require.Zero(t, n)
}
