package userstore_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/userstore"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

// The admin list's disabled filter (#877). SearchAdmin answers the list and its
// total, so both are asserted for each value of the filter, and the deleted
// account is asserted never to appear in either.

type disabledFixture struct {
	store *userstore.Store
	ids   map[string]uuid.UUID
}

// newDisabledFixture seeds, all under the token zq877 except gil:
//
//	ann   staff, enabled
//	bea   staff, disabled
//	cy    user,  enabled
//	zoe   staff, enabled, then soft-deleted
//	ed    admin, disabled
//	svc   staff, enabled, a service account
//	gil   staff, disabled, no token (outside the q filter)
//
// A key used as a search text must not be spelled in hex letters only: every
// address holds a random UUID, which would match it now and then.
func newDisabledFixture(t *testing.T) disabledFixture {
	t.Helper()
	db, closeDB := testutil.NewDB(t)
	t.Cleanup(closeDB)
	q, tx, rollback := testutil.TxQueriesTx(t, db)
	testutil.UseSecretsKey(t, tx, testAtRestKey())
	t.Cleanup(rollback)
	store := userstore.New(q).WithKey(testAtRestKey())
	ctx := context.Background()
	now := time.Now().UTC()

	f := disabledFixture{store: store, ids: map[string]uuid.UUID{}}
	add := func(key, name string, role user.Role, disabled, deleted, svc bool) {
		t.Helper()
		u := user.User{
			ID: uuid.New(), Email: key + "-" + uuid.NewString() + "@test.local",
			DisplayName: name, Role: role, CreatedAt: now, UpdatedAt: now,
		}
		require.NoError(t, store.Create(ctx, u))
		if svc {
			_, err := tx.ExecContext(ctx, `UPDATE users SET service_account = TRUE WHERE id = $1`, u.ID)
			require.NoError(t, err)
		}
		if disabled {
			testutil.DisableUser(t, tx, u.ID)
		}
		if deleted {
			testutil.SoftDeleteUser(t, tx, u.ID)
		}
		f.ids[key] = u.ID
	}
	add("ann", "Ann zq877", user.RoleStaff, false, false, false)
	add("bea", "Bea zq877", user.RoleStaff, true, false, false)
	add("cy", "Cy zq877", user.RoleUser, false, false, false)
	add("zoe", "Zoe zq877", user.RoleStaff, false, true, false)
	add("ed", "Ed zq877", user.RoleAdmin, true, false, false)
	add("svc", "Svc zq877", user.RoleStaff, false, false, true)
	add("gil", "Gil other", user.RoleStaff, true, false, false)
	return f
}

func boolp(b bool) *bool { return &b }

func idSetOf(users []user.User) map[uuid.UUID]bool {
	out := map[uuid.UUID]bool{}
	for _, u := range users {
		out[u.ID] = true
	}
	return out
}

func TestSearchAdmin_DisabledFilter(t *testing.T) {
	cases := []struct {
		name     string
		role     string
		q        string
		svc      *bool
		disabled *bool
		want     []string
	}{
		{name: "absent is everyone, deleted left out", q: "zq877", want: []string{"ann", "bea", "cy", "ed", "svc"}},
		{name: "false is only enabled accounts", q: "zq877", disabled: boolp(false), want: []string{"ann", "cy", "svc"}},
		{name: "true is only disabled accounts", q: "zq877", disabled: boolp(true), want: []string{"bea", "ed"}},
		{name: "true with no query lists every disabled account", disabled: boolp(true), want: []string{"bea", "ed", "gil"}},
		{name: "false with no query leaves out every disabled account", disabled: boolp(false), want: []string{"ann", "cy", "svc"}},
		{name: "true combined with role", role: "staff", q: "zq877", disabled: boolp(true), want: []string{"bea"}},
		{name: "false combined with role", role: "admin", q: "zq877", disabled: boolp(false), want: nil},
		{name: "true combined with service account", q: "zq877", svc: boolp(true), disabled: boolp(true), want: nil},
		{name: "false combined with service account", q: "zq877", svc: boolp(true), disabled: boolp(false), want: []string{"svc"}},
		{name: "true excludes service accounts when they are people only", q: "zq877", svc: boolp(false), disabled: boolp(true), want: []string{"bea", "ed"}},
		{name: "a deleted account is never listed", q: "zoe", want: nil},
		{name: "a deleted account is never listed as disabled", q: "zoe", disabled: boolp(true), want: nil},
		{name: "a deleted account is never listed as enabled", q: "zoe", disabled: boolp(false), want: nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newDisabledFixture(t)
			ctx := context.Background()
			users, total, err := f.store.SearchAdmin(ctx, tc.role, tc.q, tc.svc, tc.disabled, 1000, 0)
			require.NoError(t, err)

			want := map[uuid.UUID]bool{}
			for _, k := range tc.want {
				want[f.ids[k]] = true
			}
			require.Equal(t, want, idSetOf(users))
			require.Equal(t, int64(len(tc.want)), total, "the total counts the filter")
		})
	}
}

// The total counts the filter, not the page: a page of one still says how many
// disabled accounts match, and the pages cover the set exactly once.
func TestSearchAdmin_DisabledTotalCountsAcrossPages(t *testing.T) {
	f := newDisabledFixture(t)
	ctx := context.Background()
	seen := map[uuid.UUID]bool{}
	for offset := 0; offset < 2; offset++ {
		users, total, err := f.store.SearchAdmin(ctx, "", "zq877", nil, boolp(true), 1, offset)
		require.NoError(t, err)
		require.Equal(t, int64(2), total)
		require.Len(t, users, 1)
		require.False(t, seen[users[0].ID], "a page must not repeat an account")
		seen[users[0].ID] = true
	}
	require.Equal(t, map[uuid.UUID]bool{f.ids["bea"]: true, f.ids["ed"]: true}, seen)
}
