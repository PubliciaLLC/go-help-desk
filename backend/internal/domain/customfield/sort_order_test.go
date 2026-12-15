package customfield_test

import (
	"context"
	"math"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/customfield"
)

// sortOrderCalls is the four calls that take a sort order, each given n.
func sortOrderCalls(ctx context.Context, t *testing.T, svc *customfield.Service, n int) map[string]func() error {
	t.Helper()
	def, err := svc.CreateFieldDef(ctx, "F", customfield.FieldTypeText, nil, 1, nil)
	require.NoError(t, err)
	a, err := svc.CreateAssignment(ctx, def.ID, customfield.CategoryScope, uuid.New(), 1, true, false, nil)
	require.NoError(t, err)
	return map[string]func() error{
		"create field": func() error {
			_, err := svc.CreateFieldDef(ctx, "N", customfield.FieldTypeText, nil, n, nil)
			return err
		},
		"patch field": func() error {
			_, err := svc.PatchFieldDef(ctx, def.ID, customfield.FieldDefPatch{SortOrder: &n}, nil)
			return err
		},
		"create assignment": func() error {
			_, err := svc.CreateAssignment(ctx, def.ID, customfield.CategoryScope, uuid.New(), n, true, false, nil)
			return err
		},
		"update assignment": func() error { x := a; x.SortOrder = n; return svc.UpdateAssignment(ctx, x, nil) },
	}
}

// A sort order the int32 column cannot hold is ErrValidation on every create
// and update, so it is a 400 and not a silent wraparound (#581).
func TestService_SortOrderOutOfRangeIsErrValidation(t *testing.T) {
	ctx := context.Background()
	for _, bad := range []int{math.MaxInt32 + 1, math.MinInt32 - 1} {
		svc := customfield.NewService(newFakeStore())
		for name, call := range sortOrderCalls(ctx, t, svc, bad) {
			t.Run(name, func(t *testing.T) {
				require.ErrorIs(t, call(), customfield.ErrValidation)
			})
		}
	}
}

// The bounds themselves are accepted: the check is inclusive.
func TestService_SortOrderAtTheInt32BoundsIsAccepted(t *testing.T) {
	ctx := context.Background()
	for _, ok := range []int{math.MaxInt32, math.MinInt32} {
		svc := customfield.NewService(newFakeStore())
		for name, call := range sortOrderCalls(ctx, t, svc, ok) {
			t.Run(name, func(t *testing.T) {
				require.NoError(t, call())
			})
		}
	}
}
