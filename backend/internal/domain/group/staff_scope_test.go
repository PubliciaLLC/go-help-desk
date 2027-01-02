package group_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/group"
)

// A store that cannot answer in one statement is read group by group, and the
// answer is the same one: the groups a user belongs to and the Category/Type
// pairs those groups cover.
func TestService_StaffScope_FallsBackToPerGroupReads(t *testing.T) {
	ctx := context.Background()
	store := newFakeGroupStore()
	svc := group.NewService(store)
	me, other := uuid.New(), uuid.New()
	cat, typ := uuid.New(), uuid.New()

	g1 := group.Group{ID: uuid.New(), Name: "Desk"}
	g2 := group.Group{ID: uuid.New(), Name: "Empty"}
	g3 := group.Group{ID: uuid.New(), Name: "Not mine"}
	for _, g := range []group.Group{g1, g2, g3} {
		require.NoError(t, store.Create(ctx, g))
	}
	require.NoError(t, store.AddMember(ctx, g1.ID, me))
	require.NoError(t, store.AddMember(ctx, g2.ID, me))
	require.NoError(t, store.AddMember(ctx, g3.ID, other))
	require.NoError(t, store.AddScope(ctx, group.GroupScope{GroupID: g1.ID, CategoryID: cat}))
	require.NoError(t, store.AddScope(ctx, group.GroupScope{GroupID: g1.ID, CategoryID: cat, TypeID: &typ}))
	require.NoError(t, store.AddScope(ctx, group.GroupScope{GroupID: g3.ID, CategoryID: uuid.New()}))

	ids, rules, err := svc.StaffScope(ctx, me)
	require.NoError(t, err)
	require.ElementsMatch(t, []uuid.UUID{g1.ID, g2.ID}, ids, "a group with no scope is still a group they belong to")
	require.Len(t, rules, 2)
	for _, r := range rules {
		require.Equal(t, g1.ID, r.GroupID)
		require.Equal(t, cat, r.CategoryID)
	}

	ids, rules, err = svc.StaffScope(ctx, uuid.New())
	require.NoError(t, err)
	require.Empty(t, ids)
	require.Empty(t, rules)
}

// scopeLoaderStore is a store that answers the whole question itself.
type scopeLoaderStore struct {
	group.Store // nil: any other call panics, which is the assertion
	ids         []uuid.UUID
	rules       []group.GroupScope
	err         error
	asked       []uuid.UUID
}

func (s *scopeLoaderStore) StaffScopeForUser(_ context.Context, id uuid.UUID) ([]uuid.UUID, []group.GroupScope, error) {
	s.asked = append(s.asked, id)
	return s.ids, s.rules, s.err
}

// A store that can answer in one statement is asked once, and nothing else is read.
func TestService_StaffScope_UsesTheStoreWhenItCanAnswerInOneStatement(t *testing.T) {
	uid := uuid.New()
	st := &scopeLoaderStore{ids: []uuid.UUID{uuid.New()}, rules: []group.GroupScope{{CategoryID: uuid.New()}}}
	ids, rules, err := group.NewService(st).StaffScope(context.Background(), uid)
	require.NoError(t, err)
	require.Equal(t, st.ids, ids)
	require.Equal(t, st.rules, rules)
	require.Equal(t, []uuid.UUID{uid}, st.asked)
}

func TestService_StaffScope_AFaultIsAnError(t *testing.T) {
	st := &scopeLoaderStore{err: context.DeadlineExceeded}
	_, _, err := group.NewService(st).StaffScope(context.Background(), uuid.New())
	require.ErrorIs(t, err, context.DeadlineExceeded)
}
