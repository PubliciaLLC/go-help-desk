package catalogue_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/catalogue"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/category"
)

// treeFixture is a small catalogue with a retired node at every level:
//
//	live cat   > live type   > live item, retired item
//	           > retired type > live item
//	retired cat> live type   > live item
type treeFixture struct {
	cats  []category.Category
	types map[uuid.UUID][]category.Type
	items map[uuid.UUID][]category.Item
	err   error
	calls []string
}

var (
	liveCat    = uuid.MustParse("00000000-0000-0000-0000-0000000000c1")
	retiredCat = uuid.MustParse("00000000-0000-0000-0000-0000000000c2")
	liveType   = uuid.MustParse("00000000-0000-0000-0000-0000000000a1")
	retiredTy  = uuid.MustParse("00000000-0000-0000-0000-0000000000a2")
	orphanType = uuid.MustParse("00000000-0000-0000-0000-0000000000a3") // under the retired category
	liveItem   = uuid.MustParse("00000000-0000-0000-0000-0000000000b1")
	retiredIt  = uuid.MustParse("00000000-0000-0000-0000-0000000000b2")
	deepItem   = uuid.MustParse("00000000-0000-0000-0000-0000000000b3")
	orphanItem = uuid.MustParse("00000000-0000-0000-0000-0000000000b4")
)

func newTreeFixture() *treeFixture {
	return &treeFixture{
		cats: []category.Category{
			{ID: liveCat, Name: "Live", Active: true},
			{ID: retiredCat, Name: "Retired", Active: false},
		},
		types: map[uuid.UUID][]category.Type{
			liveCat: {
				{ID: liveType, CategoryID: liveCat, Name: "T live", Active: true},
				{ID: retiredTy, CategoryID: liveCat, Name: "T retired", Active: false},
			},
			// Archiving does not cascade: this type is active under a retired category.
			retiredCat: {{ID: orphanType, CategoryID: retiredCat, Name: "T orphan", Active: true}},
		},
		items: map[uuid.UUID][]category.Item{
			liveType: {
				{ID: liveItem, TypeID: liveType, Name: "I live", Active: true},
				{ID: retiredIt, TypeID: liveType, Name: "I retired", Active: false},
			},
			retiredTy:  {{ID: deepItem, TypeID: retiredTy, Name: "I under retired type", Active: true}},
			orphanType: {{ID: orphanItem, TypeID: orphanType, Name: "I orphan", Active: true}},
		},
	}
}

func (f *treeFixture) ListCategories(_ context.Context, activeOnly bool) ([]category.Category, error) {
	f.calls = append(f.calls, "categories")
	var out []category.Category
	for _, c := range f.cats {
		if c.Active || !activeOnly {
			out = append(out, c)
		}
	}
	return out, f.err
}

func (f *treeFixture) ListTypes(_ context.Context, id uuid.UUID, activeOnly bool) ([]category.Type, error) {
	f.calls = append(f.calls, "types")
	var out []category.Type
	for _, ty := range f.types[id] {
		if ty.Active || !activeOnly {
			out = append(out, ty)
		}
	}
	return out, f.err
}

func (f *treeFixture) ListItems(_ context.Context, id uuid.UUID, activeOnly bool) ([]category.Item, error) {
	f.calls = append(f.calls, "items")
	var out []category.Item
	for _, it := range f.items[id] {
		if it.Active || !activeOnly {
			out = append(out, it)
		}
	}
	return out, f.err
}

func (f *treeFixture) GetCategory(_ context.Context, id uuid.UUID) (category.Category, error) {
	for _, c := range f.cats {
		if c.ID == id {
			return c, f.err
		}
	}
	return category.Category{}, category.ErrNotFound
}

func (f *treeFixture) GetType(_ context.Context, id uuid.UUID) (category.Type, error) {
	for _, ts := range f.types {
		for _, ty := range ts {
			if ty.ID == id {
				return ty, f.err
			}
		}
	}
	return category.Type{}, category.ErrNotFound
}

func ids[T any](xs []T, id func(T) uuid.UUID) []uuid.UUID {
	out := []uuid.UUID{}
	for _, x := range xs {
		out = append(out, id(x))
	}
	return out
}

// flatten names every node of a tree as "kind:id", in order.
func flatten(nodes []catalogue.CategoryNode) []uuid.UUID {
	out := []uuid.UUID{}
	for _, c := range nodes {
		out = append(out, c.ID)
		for _, ty := range c.Types {
			out = append(out, ty.ID)
			for _, it := range ty.Items {
				out = append(out, it.ID)
			}
		}
	}
	return out
}

// Kinds x levels x archived: who gets which nodes of the tree. Staff get every
// node the levels allow, whatever is retired; everyone else gets active nodes
// only, and nothing under a retired parent.
func TestTreeFor(t *testing.T) {
	cases := []struct {
		name  string
		lv    catalogue.Levels
		staff bool
		opts  catalogue.TreeOpts
		want  []uuid.UUID
	}{
		{"staff, all levels: everything, retired too", catalogue.Levels{Types: true, Items: true}, true,
			catalogue.TreeOpts{IncludeInactive: true},
			[]uuid.UUID{liveCat, liveType, liveItem, retiredIt, retiredTy, deepItem, retiredCat, orphanType, orphanItem}},
		{"staff without asking for retired: active nodes only", catalogue.Levels{Types: true, Items: true}, true,
			catalogue.TreeOpts{},
			[]uuid.UUID{liveCat, liveType, liveItem}},
		{"requester with items", catalogue.Levels{Types: true, Items: true}, false,
			catalogue.TreeOpts{},
			[]uuid.UUID{liveCat, liveType, liveItem}},
		{"requester without items", catalogue.Levels{Types: true}, false,
			catalogue.TreeOpts{},
			[]uuid.UUID{liveCat, liveType}},
		{"a caller who may not ask for retired nodes is not given them", catalogue.Levels{Types: true, Items: true}, false,
			catalogue.TreeOpts{IncludeInactive: true},
			[]uuid.UUID{liveCat, liveType, liveItem}},
		{"guest with no levels sees the categories", catalogue.Levels{}, false,
			catalogue.TreeOpts{},
			[]uuid.UUID{liveCat}},
		{"items without types is nothing below the category", catalogue.Levels{Items: true}, false,
			catalogue.TreeOpts{},
			[]uuid.UUID{liveCat}},
		{"staff are cut by the levels they are given", catalogue.Levels{Types: true}, true,
			catalogue.TreeOpts{IncludeInactive: true},
			[]uuid.UUID{liveCat, liveType, retiredTy, retiredCat, orphanType}},
		{"depth: categories only", catalogue.Levels{Types: true, Items: true}, true,
			catalogue.TreeOpts{IncludeInactive: true, Depth: catalogue.DepthCategories},
			[]uuid.UUID{liveCat, retiredCat}},
		{"depth: down to types", catalogue.Levels{Types: true, Items: true}, false,
			catalogue.TreeOpts{Depth: catalogue.DepthTypes},
			[]uuid.UUID{liveCat, liveType}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := catalogue.TreeFor(context.Background(), newTreeFixture(), tc.lv, tc.staff, tc.opts)
			require.NoError(t, err)
			require.Equal(t, tc.want, flatten(got))
		})
	}
}

// A level the caller may not see is not asked of the store, so the answer
// cannot leak through a side channel and the request does not pay for it.
func TestTreeFor_DoesNotReadWhatItWillNotShow(t *testing.T) {
	f := newTreeFixture()
	_, err := catalogue.TreeFor(context.Background(), f, catalogue.Levels{}, false, catalogue.TreeOpts{})
	require.NoError(t, err)
	require.Equal(t, []string{"categories"}, f.calls)

	f = newTreeFixture()
	_, err = catalogue.TreeFor(context.Background(), f, catalogue.Levels{Types: true}, false, catalogue.TreeOpts{})
	require.NoError(t, err)
	require.NotContains(t, f.calls, "items")
}

// The tree is what MCP's list_categories has always returned: nested, with an
// empty list (never null) at every level that has nothing under it.
func TestTreeFor_JSONShape(t *testing.T) {
	got, err := catalogue.TreeFor(context.Background(), newTreeFixture(), catalogue.Levels{}, false, catalogue.TreeOpts{})
	require.NoError(t, err)
	raw, err := json.Marshal(got)
	require.NoError(t, err)
	var shape []map[string]any
	require.NoError(t, json.Unmarshal(raw, &shape))
	require.Len(t, shape, 1)
	require.Equal(t, []any{}, shape[0]["types"], "a category the caller sees no types under still says so")
	require.Equal(t, "Live", shape[0]["name"], "the node is the category, flattened")

	got, err = catalogue.TreeFor(context.Background(), newTreeFixture(), catalogue.Levels{Types: true}, false, catalogue.TreeOpts{})
	require.NoError(t, err)
	raw, err = json.Marshal(got)
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(raw, &shape))
	types := shape[0]["types"].([]any)
	require.Equal(t, []any{}, types[0].(map[string]any)["items"])

	empty, err := catalogue.TreeFor(context.Background(), &treeFixture{}, catalogue.Levels{}, false, catalogue.TreeOpts{})
	require.NoError(t, err)
	raw, err = json.Marshal(empty)
	require.NoError(t, err)
	require.JSONEq(t, `[]`, string(raw), "no categories is an empty list, not null")
}

func TestTreeFor_ReturnsAStoreFault(t *testing.T) {
	boom := errors.New("boom")
	f := newTreeFixture()
	f.err = boom
	_, err := catalogue.TreeFor(context.Background(), f, catalogue.Levels{Types: true, Items: true}, true, catalogue.TreeOpts{})
	require.ErrorIs(t, err, boom)
}

// The types of one category. Nothing under a retired parent for anyone but
// staff, an unknown parent reads as an empty one, a level the caller may not see
// is the empty answer.
func TestTypesOf(t *testing.T) {
	both := catalogue.Levels{Types: true, Items: true}
	cases := []struct {
		name  string
		lv    catalogue.Levels
		staff bool
		cat   uuid.UUID
		want  []uuid.UUID
	}{
		{"staff see retired types", both, true, liveCat, []uuid.UUID{liveType, retiredTy}},
		{"staff see the types of a retired category", both, true, retiredCat, []uuid.UUID{orphanType}},
		{"a requester sees active types", both, false, liveCat, []uuid.UUID{liveType}},
		{"nothing under a retired category", both, false, retiredCat, []uuid.UUID{}},
		{"an unknown category is an empty one", both, false, uuid.New(), []uuid.UUID{}},
		{"no types level is the empty answer", catalogue.Levels{}, false, liveCat, []uuid.UUID{}},
		{"no types level, staff or not, is the empty answer", catalogue.Levels{}, true, liveCat, []uuid.UUID{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := catalogue.TypesOf(context.Background(), newTreeFixture(), tc.lv, tc.staff, tc.cat)
			require.NoError(t, err)
			require.Equal(t, tc.want, ids(got, func(x category.Type) uuid.UUID { return x.ID }))
		})
	}
}

func TestItemsOf(t *testing.T) {
	both := catalogue.Levels{Types: true, Items: true}
	cases := []struct {
		name  string
		lv    catalogue.Levels
		staff bool
		typ   uuid.UUID
		want  []uuid.UUID
	}{
		{"staff see retired items", both, true, liveType, []uuid.UUID{liveItem, retiredIt}},
		{"staff see items under a retired type", both, true, retiredTy, []uuid.UUID{deepItem}},
		{"a requester sees active items", both, false, liveType, []uuid.UUID{liveItem}},
		{"nothing under a retired type", both, false, retiredTy, []uuid.UUID{}},
		{"nothing under a type whose category is retired", both, false, orphanType, []uuid.UUID{}},
		{"an unknown type is an empty one", both, false, uuid.New(), []uuid.UUID{}},
		{"no items level is the empty answer", catalogue.Levels{Types: true}, false, liveType, []uuid.UUID{}},
		{"items without types is the empty answer", catalogue.Levels{Items: true}, false, liveType, []uuid.UUID{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := catalogue.ItemsOf(context.Background(), newTreeFixture(), tc.lv, tc.staff, tc.typ)
			require.NoError(t, err)
			require.Equal(t, tc.want, ids(got, func(x category.Item) uuid.UUID { return x.ID }))
		})
	}
}

// A fault on the parent lookup is a fault, not "nothing there": the handler
// answers 500 rather than serving the children of a parent it could not check.
func TestTypesOf_ParentLookupFaultIsReturned(t *testing.T) {
	boom := errors.New("boom")
	f := newTreeFixture()
	f.err = boom
	_, err := catalogue.TypesOf(context.Background(), f, catalogue.Levels{Types: true}, false, liveCat)
	require.ErrorIs(t, err, boom)
	_, err = catalogue.ItemsOf(context.Background(), f, catalogue.Levels{Types: true, Items: true}, false, liveType)
	require.ErrorIs(t, err, boom)
}
