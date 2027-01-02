package groupstore_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/categorystore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/groupstore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/userstore"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/category"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/group"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

// Every read of a group carries Active (000081): an archived group reads false
// on each path, so the list and the picker can tell it apart from an active one.
func TestGroupStore_EveryReadCarriesActive(t *testing.T) {
	db, closeDB := testutil.NewDB(t)
	defer closeDB()
	q, _, rollback := testutil.TxQueriesTx(t, db)
	defer rollback()
	ctx := context.Background()
	users, groups := userstore.New(q), groupstore.New(q)

	u := user.User{ID: uuid.New(), Email: "active-" + uuid.NewString() + "@test.local", DisplayName: "m",
		Role: user.RoleStaff}
	require.NoError(t, users.Create(ctx, u))
	cat := category.Category{ID: uuid.New(), Name: "Active " + uuid.NewString()[:8], SortOrder: 1, Active: true}
	require.NoError(t, categorystore.New(q).CreateCategory(ctx, cat))

	g := group.Group{ID: uuid.New(), Name: "Active " + uuid.NewString()}
	require.NoError(t, groups.Create(ctx, g))
	require.NoError(t, groups.AddMember(ctx, g.ID, u.ID))
	require.NoError(t, groups.AddScope(ctx, group.GroupScope{GroupID: g.ID, CategoryID: cat.ID}))

	got, err := groups.GetByID(ctx, g.ID)
	require.NoError(t, err)
	require.True(t, got.Active, "a freshly created group is active")

	g.Active = false
	require.NoError(t, groups.Update(ctx, g, nil))

	byID, err := groups.GetByID(ctx, g.ID)
	require.NoError(t, err)
	require.False(t, byID.Active, "GetByID")

	all, err := groups.List(ctx)
	require.NoError(t, err)
	require.False(t, findGroup(t, all, g.ID).Active, "List")

	forUser, err := groups.ListGroupsForUser(ctx, u.ID)
	require.NoError(t, err)
	require.False(t, findGroup(t, forUser, g.ID).Active, "ListGroupsForUser")

	exact, err := groups.ListGroupsForExactScope(ctx, cat.ID, nil)
	require.NoError(t, err)
	require.False(t, findGroup(t, exact, g.ID).Active, "ListGroupsForExactScope")
}

func findGroup(t *testing.T, gs []group.Group, id uuid.UUID) group.Group {
	t.Helper()
	for _, g := range gs {
		if g.ID == id {
			return g
		}
	}
	require.Failf(t, "group not in the list", "%s", id)
	return group.Group{}
}
