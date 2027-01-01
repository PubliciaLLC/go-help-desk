package customfield_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/customfield"
)

// Spaces in a number field are a clear, and a new ticket has nothing to clear:
// nothing is saved and nothing is warned about.
func TestSetCreationValues_ANumberOfOnlySpacesIsNeitherSavedNorWarned(t *testing.T) {
	ctx := context.Background()
	store := newFakeStore()
	svc := customfield.NewService(store)
	cat, ticket := uuid.New(), uuid.New()
	num, err := svc.CreateFieldDef(ctx, "Cost", customfield.FieldTypeNumber, nil, 1, nil)
	require.NoError(t, err)
	_, err = svc.CreateAssignment(ctx, num.ID, customfield.CategoryScope, cat, 1, true, false, nil)
	require.NoError(t, err)

	warnings, err := svc.SetCreationValues(ctx, staffV, ticket, cat, nil, nil, map[string]string{num.ID.String(): "   "})

	require.NoError(t, err)
	require.Empty(t, warnings)
	require.NotContains(t, store.values, [2]uuid.UUID{ticket, num.ID})
}
