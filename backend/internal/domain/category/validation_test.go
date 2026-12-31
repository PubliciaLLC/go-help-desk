package category_test

import (
	"context"
	"math"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/category"
)

// A blank name is a validation error on every create and update (#418), so
// the HTTP layer can answer 400 instead of 500.
func TestService_BlankNameIsErrValidation(t *testing.T) {
	ctx := context.Background()
	store := newFakeCategoryStore()
	svc := category.NewService(store)

	cat, err := svc.CreateCategoryWithDescription(ctx, "C", "", 1)
	require.NoError(t, err)
	tp, err := svc.CreateTypeWithDescription(ctx, cat.ID, "T", "", 1)
	require.NoError(t, err)
	it, err := svc.CreateItemWithDescription(ctx, tp.ID, "I", "", 1)
	require.NoError(t, err)

	for name, call := range map[string]func() error{
		"create category": func() error { _, err := svc.CreateCategoryWithDescription(ctx, " ", "", 1); return err },
		"create type":     func() error { _, err := svc.CreateTypeWithDescription(ctx, cat.ID, " ", "", 1); return err },
		"create item":     func() error { _, err := svc.CreateItemWithDescription(ctx, tp.ID, " ", "", 1); return err },
		"update category": func() error { c := cat; c.Name = " "; return svc.UpdateCategory(ctx, c, nil) },
		"update type":     func() error { x := tp; x.Name = " "; return svc.UpdateType(ctx, x, nil) },
		"update item":     func() error { x := it; x.Name = " "; return svc.UpdateItem(ctx, x, nil) },
	} {
		t.Run(name, func(t *testing.T) {
			require.ErrorIs(t, call(), category.ErrValidation)
		})
	}
}

// A NUL in a name is refused with ErrValidation on every create and update, as
// a blank name is: Postgres cannot store the character.
func TestService_NULInANameIsErrValidation(t *testing.T) {
	ctx := context.Background()
	store := newFakeCategoryStore()
	svc := category.NewService(store)

	cat, err := svc.CreateCategoryWithDescription(ctx, "C", "", 1)
	require.NoError(t, err)
	tp, err := svc.CreateTypeWithDescription(ctx, cat.ID, "T", "", 1)
	require.NoError(t, err)
	it, err := svc.CreateItemWithDescription(ctx, tp.ID, "I", "", 1)
	require.NoError(t, err)

	for name, call := range map[string]func() error{
		"create category": func() error { _, err := svc.CreateCategoryWithDescription(ctx, "a\x00b", "", 1); return err },
		"create type":     func() error { _, err := svc.CreateTypeWithDescription(ctx, cat.ID, "a\x00b", "", 1); return err },
		"create item":     func() error { _, err := svc.CreateItemWithDescription(ctx, tp.ID, "a\x00b", "", 1); return err },
		"update category": func() error { c := cat; c.Name = "a\x00b"; return svc.UpdateCategory(ctx, c, nil) },
		"update type":     func() error { x := tp; x.Name = "a\x00b"; return svc.UpdateType(ctx, x, nil) },
		"update item":     func() error { x := it; x.Name = "a\x00b"; return svc.UpdateItem(ctx, x, nil) },
	} {
		t.Run(name, func(t *testing.T) {
			err := call()
			require.ErrorIs(t, err, category.ErrValidation)
			require.Contains(t, err.Error(), "must not contain a NUL character")
		})
	}
}

// sortOrderCalls is the six calls that take a sort order, each given n.
func sortOrderCalls(ctx context.Context, t *testing.T, svc *category.Service, n int) map[string]func() error {
	t.Helper()
	cat, err := svc.CreateCategoryWithDescription(ctx, "C", "", 1)
	require.NoError(t, err)
	tp, err := svc.CreateTypeWithDescription(ctx, cat.ID, "T", "", 1)
	require.NoError(t, err)
	it, err := svc.CreateItemWithDescription(ctx, tp.ID, "I", "", 1)
	require.NoError(t, err)
	return map[string]func() error{
		"create category": func() error { _, err := svc.CreateCategoryWithDescription(ctx, "N", "", n); return err },
		"create type":     func() error { _, err := svc.CreateTypeWithDescription(ctx, cat.ID, "N", "", n); return err },
		"create item":     func() error { _, err := svc.CreateItemWithDescription(ctx, tp.ID, "N", "", n); return err },
		"update category": func() error { c := cat; c.SortOrder = n; return svc.UpdateCategory(ctx, c, nil) },
		"update type":     func() error { x := tp; x.SortOrder = n; return svc.UpdateType(ctx, x, nil) },
		"update item":     func() error { x := it; x.SortOrder = n; return svc.UpdateItem(ctx, x, nil) },
	}
}

// A sort order the int32 column cannot hold is ErrValidation on every create
// and update, so it is a 400 and not a silent wraparound (#581).
func TestService_SortOrderOutOfRangeIsErrValidation(t *testing.T) {
	ctx := context.Background()
	for _, bad := range []int{math.MaxInt32 + 1, math.MinInt32 - 1} {
		svc := category.NewService(newFakeCategoryStore())
		for name, call := range sortOrderCalls(ctx, t, svc, bad) {
			t.Run(name, func(t *testing.T) {
				require.ErrorIs(t, call(), category.ErrValidation)
			})
		}
	}
}

// The bounds themselves are accepted: the check is inclusive.
func TestService_SortOrderAtTheInt32BoundsIsAccepted(t *testing.T) {
	ctx := context.Background()
	for _, ok := range []int{math.MaxInt32, math.MinInt32} {
		svc := category.NewService(newFakeCategoryStore())
		for name, call := range sortOrderCalls(ctx, t, svc, ok) {
			t.Run(name, func(t *testing.T) {
				require.NoError(t, call())
			})
		}
	}
}
