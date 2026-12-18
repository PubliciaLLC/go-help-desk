package database_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/categorystore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/groupstore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/ticketstore"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/category"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/group"
	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

// An archived group (S-4) is never routed to and never newly picked: the scope
// query leaves it out, and so does the assignability check.
func TestListGroupsInScope_LeavesOutArchivedGroups(t *testing.T) {
	db, closeDB := testutil.NewDB(t)
	defer closeDB()
	q, _, rollback := testutil.TxQueriesTx(t, db)
	defer rollback()
	ctx := context.Background()
	gs, cs := groupstore.New(q), categorystore.New(q)

	cat := category.Category{ID: uuid.New(), Name: "Archived scope " + uuid.NewString()[:8], SortOrder: 1, Active: true}
	require.NoError(t, cs.CreateCategory(ctx, cat))
	// "Alpha" sorts first by name, so it would win the scope rule if it were active.
	alpha := group.Group{ID: uuid.New(), Name: "Alpha " + uuid.NewString()[:8], Active: true}
	beta := group.Group{ID: uuid.New(), Name: "Beta " + uuid.NewString()[:8], Active: true}
	require.NoError(t, gs.Create(ctx, alpha))
	require.NoError(t, gs.Create(ctx, beta))
	require.NoError(t, gs.AddScope(ctx, group.GroupScope{GroupID: alpha.ID, CategoryID: cat.ID}))
	require.NoError(t, gs.AddScope(ctx, group.GroupScope{GroupID: beta.ID, CategoryID: cat.ID}))

	alpha.Active = false
	require.NoError(t, gs.Update(ctx, alpha, nil))

	inScope, err := gs.ListGroupsInScope(ctx, cat.ID, nil)
	require.NoError(t, err)
	require.Len(t, inScope, 1)
	require.Equal(t, beta.ID, inScope[0].ID, "the archived group is left out; the next active one remains")
}

func TestIsAssignableGroup_FalseForArchived(t *testing.T) {
	db, closeDB := testutil.NewDB(t)
	defer closeDB()
	q, _, rollback := testutil.TxQueriesTx(t, db)
	defer rollback()
	ctx := context.Background()
	gs := groupstore.New(q)
	ts := ticketstore.New(q)

	g := group.Group{ID: uuid.New(), Name: "Assignable " + uuid.NewString()[:8], Active: true}
	require.NoError(t, gs.Create(ctx, g))

	ok, err := ts.IsAssignableGroup(ctx, g.ID)
	require.NoError(t, err)
	require.True(t, ok, "an active group can be given a ticket")

	g.Active = false
	require.NoError(t, gs.Update(ctx, g, nil))
	ok, err = ts.IsAssignableGroup(ctx, g.ID)
	require.NoError(t, err)
	require.False(t, ok, "an archived group cannot be newly given a ticket")

	ok, err = ts.IsAssignableGroup(ctx, uuid.New())
	require.NoError(t, err)
	require.False(t, ok, "an unknown group cannot either")
}
