package authstore_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/authstore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/userstore"
	"github.com/publiciallc/go-help-desk/backend/internal/dbgen"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

// A key made from a session is written only while its creator's account
// still has the session's security epoch, read FOR SHARE in the insert. An
// administrator's password reset of the creator that holds the row while the
// create runs is waited for, and the create, seeing the epoch it moved, writes
// nothing. Staged as TestCreateAPIKey_WaitsForConcurrentLifecycleChange is.
// Two creators: the owner themself, and an administrator issuing for staff.
func TestCreateAPIKeyFromSession_WaitsForARecoveryOfItsCreator(t *testing.T) {
	for _, forSelf := range []bool{true, false} {
		name := "for someone else"
		if forSelf {
			name = "for themself"
		}
		t.Run(name, func(t *testing.T) {
			db, closeDB := testutil.NewIsolatedDB(t)
			t.Cleanup(closeDB)
			ctx := context.Background()
			us := userstore.New(dbgen.New(db.SQL))
			creator := seed(t, us, user.RoleAdmin)
			owner, ownerRole := creator, user.RoleAdmin
			if !forSelf {
				owner, ownerRole = seed(t, us, user.RoleStaff), user.RoleStaff
			}

			tx, err := db.SQL.BeginTx(ctx, nil)
			require.NoError(t, err)
			t.Cleanup(func() { _ = tx.Rollback() })
			require.NoError(t, userstore.New(dbgen.New(tx)).AdminSetPassword(ctx, creator.ID, "$2a$10$recovered", nil, false))

			k := newKey(owner.ID)
			k.CreatedBy = &creator.ID
			done := make(chan error, 1)
			go func() {
				done <- authstore.New(dbgen.New(db.SQL)).CreateAPIKeyFromSession(ctx, k, ownerRole, creator.SessionEpoch)
			}()
			require.Eventually(t, blocked(db, "INSERT INTO api_keys"), 30*time.Second, 10*time.Millisecond,
				"the create never reached the creator's row lock")
			require.NoError(t, tx.Commit())

			select {
			case err := <-done:
				require.ErrorIs(t, err, user.ErrSessionStale)
			case <-time.After(30 * time.Second):
				t.Fatal("the create did not wake after the reset committed")
			}
			require.Zero(t, countKeys(t, db.SQL, owner.ID), "a key was written after the reset")

			// From the epoch the reset left, the same key goes in.
			after, err := us.GetByIDAdmin(ctx, creator.ID)
			require.NoError(t, err)
			require.NoError(t, authstore.New(dbgen.New(db.SQL)).CreateAPIKeyFromSession(ctx, k, ownerRole, after.SessionEpoch))
			require.Equal(t, 1, countKeys(t, db.SQL, owner.ID))
		})
	}
}
