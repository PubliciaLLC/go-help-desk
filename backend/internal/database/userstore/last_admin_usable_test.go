package userstore_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/userstore"
	"github.com/publiciallc/go-help-desk/backend/internal/dbgen"
)

// The three statements, given who can sign in: removing one of those needs
// another of them to remain. Which administrators those are is
// user.StrandedAdmins' to say and is tested there.
func TestGuardedWrites_CountOnlyAdministratorsWhoCanSignIn(t *testing.T) {
	ctx := context.Background()
	writes := map[string]func(*userstore.Store, uuid.UUID, []uuid.UUID) (bool, error){
		"disable": func(s *userstore.Store, id uuid.UUID, can []uuid.UUID) (bool, error) {
			return drop(s.DisableUnlessLastAdmin(ctx, id, can, nil))
		},
		"delete": func(s *userstore.Store, id uuid.UUID, can []uuid.UUID) (bool, error) {
			return drop(s.SoftDeleteUnlessLastAdmin(ctx, id, can, nil))
		},
		"demote": func(s *userstore.Store, id uuid.UUID, can []uuid.UUID) (bool, error) {
			return drop(s.SetRoleUnlessLastAdmin(ctx, id, "staff", nil, can, nil))
		},
	}
	for name, write := range writes {
		t.Run(name, func(t *testing.T) {
			db, closeDB := freshDatabase(t)
			defer closeDB()
			store := userstore.New(dbgen.New(db.SQL)).WithKey(testAtRestKey())
			a, b, c, d := seedAdmin(t, store), seedAdmin(t, store), seedAdmin(t, store), seedAdmin(t, store)
			apply := func(id uuid.UUID, can ...uuid.UUID) bool {
				ok, err := write(store, id, can)
				require.NoError(t, err)
				return ok
			}

			require.False(t, apply(a, a), "the only one who can sign in was removed")
			require.True(t, apply(b, a), "one who cannot sign in could not be removed")
			require.True(t, apply(a, a, c), "another who can sign in remains")
			// a was in the list when it was made and is gone since: the row decides.
			require.False(t, apply(c, a, c), "an administrator who is gone was counted")
			require.True(t, apply(c), "nobody can sign in: any other active administrator is enough")
			require.False(t, apply(d), "the last active administrator was removed")
			require.Equal(t, 1, activeAdmins(t, db))
		})
	}
}
