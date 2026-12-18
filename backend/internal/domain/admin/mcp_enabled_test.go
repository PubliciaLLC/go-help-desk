package admin_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
)

// failingGetStore is a store whose reads fail with err, as a database fault does.
type failingGetStore struct {
	*fakeAdminStore
	err error
}

func (f failingGetStore) Get(context.Context, string) ([]byte, error) { return nil, f.err }

// MCP is on until an administrator turns it off: an upgraded install has no
// row, and the upgrade must not switch the assistants off. Only a stored false
// is off, and a read that fails for any other reason is an error, so the caller
// can answer neither "on" (a switch that fails open) nor "off" (an outage that
// looks like a decision).
func TestMCPEnabled_AbsentIsOn(t *testing.T) {
	ctx := context.Background()
	fault := errors.New("connection refused")

	cases := []struct {
		name    string
		store   admin.Store
		want    bool
		wantErr bool
	}{
		{name: "absent", store: newFakeAdminStore(), want: true},
		{name: "stored true", store: &fakeAdminStore{data: map[string][]byte{admin.KeyMCPEnabled: []byte("true")}}, want: true},
		{name: "stored false", store: &fakeAdminStore{data: map[string][]byte{admin.KeyMCPEnabled: []byte("false")}}, want: false},
		{name: "unparseable", store: &fakeAdminStore{data: map[string][]byte{admin.KeyMCPEnabled: []byte(`"no"`)}}, wantErr: true},
		{name: "database fault", store: failingGetStore{newFakeAdminStore(), fault}, wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := admin.NewService(tc.store).MCPEnabled(ctx)
			if tc.wantErr {
				require.Error(t, err)
				require.False(t, got, "a read that failed is not 'on'")
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.want, got)
		})
	}
}
