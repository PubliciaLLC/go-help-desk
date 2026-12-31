package cannedresponse_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/cannedresponse"
)

// fixedStore lists in the order given, so that the order of what the service
// returns is its own doing and not the map order of fakeStore.
type fixedStore struct {
	*fakeStore
	list []cannedresponse.CannedResponse
}

func (f fixedStore) List(context.Context) ([]cannedresponse.CannedResponse, error) {
	return f.list, nil
}

func TestService_List_IsInSortOrderThenByName(t *testing.T) {
	svc := cannedresponse.NewService(fixedStore{newFakeStore(), []cannedresponse.CannedResponse{
		{Name: "b-last", SortOrder: 2},
		{Name: "zulu", SortOrder: 1},
		{Name: "alpha", SortOrder: 2},
		{Name: "mike", SortOrder: 1},
	}})

	got, err := svc.List(context.Background())
	require.NoError(t, err)

	names := make([]string, len(got))
	for i, cr := range got {
		names[i] = cr.Name
	}
	require.Equal(t, []string{"mike", "zulu", "alpha", "b-last"}, names)
}
