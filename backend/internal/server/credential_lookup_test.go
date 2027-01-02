package server_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/server"
)

type fakeKeys struct {
	key auth.APIKey
	err error
}

func (f fakeKeys) GetByHash(context.Context, string) (auth.APIKey, error) { return f.key, f.err }

type fakeOwners struct {
	u   user.User
	err error
}

func (f fakeOwners) GetByID(context.Context, uuid.UUID) (user.User, error) { return f.u, f.err }

// The API key lookup of the server: a key that is not there, or whose owner is
// gone, is not found; any other error is a fault. The server, the command and
// the tests all take it from one place.
func TestAPIKeyLookup_MissingKeyOrOwnerIsNotFound(t *testing.T) {
	ctx := context.Background()
	key := auth.APIKey{ID: uuid.New(), UserID: uuid.New()}
	boom := errors.New("pq: the database is down")

	cases := []struct {
		name      string
		keys      fakeKeys
		owners    fakeOwners
		wantFound bool
		wantErr   bool
	}{
		{"a live key and owner", fakeKeys{key: key}, fakeOwners{u: user.User{ID: key.UserID}}, true, false},
		{"an unknown key", fakeKeys{err: auth.ErrNotFound}, fakeOwners{}, false, false},
		{"a key whose owner is gone", fakeKeys{key: key}, fakeOwners{err: user.ErrNotFound}, false, false},
		{"a key read that fails", fakeKeys{err: boom}, fakeOwners{}, false, true},
		{"an owner read that fails", fakeKeys{key: key}, fakeOwners{err: boom}, false, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, _, found, err := server.APIKeyLookup(tc.keys, tc.owners)(ctx, "hash")
			require.Equal(t, tc.wantFound, found)
			if tc.wantErr {
				require.ErrorIs(t, err, boom)
				return
			}
			require.NoError(t, err)
		})
	}
}
