package group_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/group"
)

// A blank name is ErrValidation on create and update (#418), and update trims.
func TestGroupService_BlankNameIsErrValidation(t *testing.T) {
	svc := group.NewService(newFakeGroupStore())
	ctx := context.Background()

	_, err := svc.Create(ctx, "  ", "")
	require.ErrorIs(t, err, group.ErrValidation)

	g, err := svc.Create(ctx, "Ops", "")
	require.NoError(t, err)

	err = svc.Update(ctx, group.Group{ID: g.ID, Name: " "}, nil)
	require.ErrorIs(t, err, group.ErrValidation)

	require.NoError(t, svc.Update(ctx, group.Group{ID: g.ID, Name: "  Ops2  "}, nil))
	got, err := svc.GetByID(ctx, g.ID)
	require.NoError(t, err)
	require.Equal(t, "Ops2", got.Name)
}

// A NUL in the name or the description is ErrValidation on create and update:
// Postgres cannot store the character (J3).
func TestGroupService_NULInNameOrDescriptionIsErrValidation(t *testing.T) {
	svc := group.NewService(newFakeGroupStore())
	ctx := context.Background()
	g, err := svc.Create(ctx, "Ops", "")
	require.NoError(t, err)

	cases := map[string]func() error{
		"create name":        func() error { _, err := svc.Create(ctx, "a\x00b", ""); return err },
		"create description": func() error { _, err := svc.Create(ctx, "Ops", "a\x00b"); return err },
		"update name":        func() error { return svc.Update(ctx, group.Group{ID: g.ID, Name: "a\x00b"}, nil) },
		"update description": func() error {
			return svc.Update(ctx, group.Group{ID: g.ID, Name: "Ops", Description: "a\x00b"}, nil)
		},
	}
	for name, call := range cases {
		t.Run(name, func(t *testing.T) {
			require.ErrorIs(t, call(), group.ErrValidation)
		})
	}
}
