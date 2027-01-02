package groupstore_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/groupstore"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/group"
	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

// GroupNames names every id given in one statement, archived groups included;
// an id with no row is left out, not an error (#598).
func TestGroupStore_GroupNames(t *testing.T) {
	db, closeDB := testutil.NewDB(t)
	defer closeDB()
	q, _, rollback := testutil.TxQueriesTx(t, db)
	defer rollback()
	ctx := context.Background()
	groups := groupstore.New(q)

	live := group.Group{ID: uuid.New(), Name: "Live " + uuid.NewString()}
	old := group.Group{ID: uuid.New(), Name: "Old " + uuid.NewString()}
	require.NoError(t, groups.Create(ctx, live))
	require.NoError(t, groups.Create(ctx, old))
	old.Active = false
	require.NoError(t, groups.Update(ctx, old, nil))

	got, err := groups.GroupNames(ctx, []uuid.UUID{live.ID, old.ID, uuid.New()})
	require.NoError(t, err)
	require.Equal(t, map[uuid.UUID]string{live.ID: live.Name, old.ID: old.Name}, got)

	got, err = groups.GroupNames(ctx, nil)
	require.NoError(t, err)
	require.Empty(t, got)
}
