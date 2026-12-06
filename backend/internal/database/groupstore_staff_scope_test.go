package database_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/categorystore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/groupstore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/userstore"
	"github.com/publiciallc/go-help-desk/backend/internal/dbgen"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/category"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/group"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

// A staff member's scope is one statement, however many groups they are in and
// however many pairs those cover, and a group that covers nothing is still a
// group they belong to (ticket.CanView reads GroupIDs for tickets assigned to it).
func TestGroupStore_StaffScopeForUser_OneStatement(t *testing.T) {
	db, closeDB := testutil.NewDB(t)
	t.Cleanup(closeDB)
	_, tx, rollback := testutil.TxQueriesTx(t, db)
	t.Cleanup(rollback)
	ctx := context.Background()

	counter := &countingTx{tx: tx}
	q := dbgen.New(counter)
	gs := groupstore.New(q)

	me := user.User{ID: uuid.New(), Email: "scope-" + uuid.NewString() + "@test.local", DisplayName: "Me", Role: user.RoleStaff}
	require.NoError(t, userstore.New(q).Create(ctx, me))
	cs := categorystore.New(q)
	cat := category.Category{ID: uuid.New(), Name: "Scope " + uuid.NewString()[:8], SortOrder: 1, Active: true}
	require.NoError(t, cs.CreateCategory(ctx, cat))
	typ := category.Type{ID: uuid.New(), CategoryID: cat.ID, Name: "T", SortOrder: 1, Active: true}
	require.NoError(t, cs.CreateType(ctx, typ))

	desk := group.Group{ID: uuid.New(), Name: "desk-" + uuid.NewString()[:8]}
	empty := group.Group{ID: uuid.New(), Name: "empty-" + uuid.NewString()[:8]}
	notMine := group.Group{ID: uuid.New(), Name: "other-" + uuid.NewString()[:8]}
	for _, g := range []group.Group{desk, empty, notMine} {
		require.NoError(t, gs.Create(ctx, g))
	}
	require.NoError(t, gs.AddMember(ctx, desk.ID, me.ID))
	require.NoError(t, gs.AddMember(ctx, empty.ID, me.ID))
	require.NoError(t, gs.AddScope(ctx, group.GroupScope{GroupID: desk.ID, CategoryID: cat.ID}))
	require.NoError(t, gs.AddScope(ctx, group.GroupScope{GroupID: desk.ID, CategoryID: cat.ID, TypeID: &typ.ID}))
	require.NoError(t, gs.AddScope(ctx, group.GroupScope{GroupID: notMine.ID, CategoryID: cat.ID}))

	counter.n.Store(0)
	ids, rules, err := gs.StaffScopeForUser(ctx, me.ID)
	require.NoError(t, err)
	require.Equal(t, int64(1), counter.n.Load(), "one statement for the whole scope")

	require.ElementsMatch(t, []uuid.UUID{desk.ID, empty.ID}, ids, "each group once, the empty one included")
	require.Len(t, rules, 2)
	var withType, categoryLevel int
	for _, r := range rules {
		require.Equal(t, desk.ID, r.GroupID)
		require.Equal(t, cat.ID, r.CategoryID)
		if r.TypeID != nil {
			require.Equal(t, typ.ID, *r.TypeID)
			withType++
		} else {
			categoryLevel++
		}
	}
	require.Equal(t, 1, withType)
	require.Equal(t, 1, categoryLevel)

	var _ group.ScopeLoader = gs

	ids, rules, err = gs.StaffScopeForUser(ctx, uuid.New())
	require.NoError(t, err)
	require.Empty(t, ids)
	require.Empty(t, rules)
}
