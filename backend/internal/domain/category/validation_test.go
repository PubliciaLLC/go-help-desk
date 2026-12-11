package category_test

import (
	"context"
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

	cat, err := svc.CreateCategory(ctx, "C", 1)
	require.NoError(t, err)
	tp, err := svc.CreateType(ctx, cat.ID, "T", 1)
	require.NoError(t, err)
	it, err := svc.CreateItem(ctx, tp.ID, "I", 1)
	require.NoError(t, err)

	for name, call := range map[string]func() error{
		"create category": func() error { _, err := svc.CreateCategory(ctx, " ", 1); return err },
		"create type":     func() error { _, err := svc.CreateType(ctx, cat.ID, " ", 1); return err },
		"create item":     func() error { _, err := svc.CreateItem(ctx, tp.ID, " ", 1); return err },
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
// a blank name is: Postgres cannot store the character (J3).
func TestService_NULInANameIsErrValidation(t *testing.T) {
	ctx := context.Background()
	store := newFakeCategoryStore()
	svc := category.NewService(store)

	cat, err := svc.CreateCategory(ctx, "C", 1)
	require.NoError(t, err)
	tp, err := svc.CreateType(ctx, cat.ID, "T", 1)
	require.NoError(t, err)
	it, err := svc.CreateItem(ctx, tp.ID, "I", 1)
	require.NoError(t, err)

	for name, call := range map[string]func() error{
		"create category": func() error { _, err := svc.CreateCategory(ctx, "a\x00b", 1); return err },
		"create type":     func() error { _, err := svc.CreateType(ctx, cat.ID, "a\x00b", 1); return err },
		"create item":     func() error { _, err := svc.CreateItem(ctx, tp.ID, "a\x00b", 1); return err },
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
