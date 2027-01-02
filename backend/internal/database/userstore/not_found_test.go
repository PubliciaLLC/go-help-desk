package userstore_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/userstore"
	"github.com/publiciallc/go-help-desk/backend/internal/dbgen"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

// ClearMFA and AdminSetPassword were sqlc :exec queries: an UPDATE matching
// zero rows reports no error, only "zero rows changed", which :exec discards.
// So a nonexistent target looked exactly like a successful clear or reset —
// domain code gated an audit entry on "did the store call error", and it
// never did. AdminSetPassword's HTTP handler has no re-fetch afterward, so
// this was reachable as a bare 204 "success" for an account that does not
// exist. Found by adversarial review of #306.
//
// :execrows plus a rows-affected check closes it at the one place both
// callers already share.
func TestClearFactors_ReportsNotFoundForANonexistentUser(t *testing.T) {
	db, closeDB := testutil.NewDB(t)
	defer closeDB()
	store := userstore.New(dbgen.New(db.SQL)).WithKey(testAtRestKey())

	_, err := store.ClearFactors(context.Background(), uuid.New(), nil, user.ConnReasonMFAReset)

	require.Error(t, err, "clearing MFA on an id that matches no row must fail, not silently succeed")
	require.True(t, errors.Is(err, user.ErrNotFound), "got %v, want it to wrap user.ErrNotFound", err)
}

// UpdateUserProfile skips deleted accounts, and as an :exec that looked like
// success: PATCH on a deleted account answered 200 with the old values (#419).
func TestUpdateProfile_ReportsNotFoundForANonexistentUser(t *testing.T) {
	db, closeDB := testutil.NewDB(t)
	defer closeDB()
	store := userstore.New(dbgen.New(db.SQL)).WithKey(testAtRestKey())

	err := store.UpdateProfile(context.Background(), uuid.New(), "new@test.local", "New")

	require.True(t, errors.Is(err, user.ErrNotFound), "got %v, want it to wrap user.ErrNotFound", err)
}

func TestAdminSetPassword_ReportsNotFoundForANonexistentUser(t *testing.T) {
	db, closeDB := testutil.NewDB(t)
	defer closeDB()
	store := userstore.New(dbgen.New(db.SQL)).WithKey(testAtRestKey())

	err := store.AdminSetPassword(context.Background(), uuid.New(), "$2a$10$somehashsomehashsomehashsomehashsomehash", nil, false)

	require.Error(t, err, "resetting the password of an id that matches no row must fail, not silently succeed")
	require.True(t, errors.Is(err, user.ErrNotFound), "got %v, want it to wrap user.ErrNotFound", err)
}

// The owner's own password change on an account deleted under it is not found,
// not a silent success: the statement returns no row for a deleted account,
// and the change is not written. Only a race reaches it.
func TestSetPasswordHash_ReportsNotFoundForADeletedAccount(t *testing.T) {
	db, closeDB := testutil.NewDB(t)
	defer closeDB()
	q, tx, rollback := testutil.TxQueriesTx(t, db)
	testutil.UseSecretsKey(t, tx, testAtRestKey())
	defer rollback()
	store := userstore.New(q).WithKey(testAtRestKey())
	ctx := context.Background()
	u := user.User{ID: uuid.New(), Email: "gone-" + uuid.NewString() + "@test.local", DisplayName: "Gone",
		Role: user.RoleStaff, PasswordHash: "$2a$10$theoldhashtheoldhashtheoldhashtheoldhash"}
	require.NoError(t, store.Create(ctx, u))
	_, err := tx.ExecContext(ctx, `UPDATE users SET deleted_at = now() WHERE id = $1`, u.ID)
	require.NoError(t, err)

	for _, disconnect := range []bool{false, true} {
		_, err := store.SetPasswordHash(ctx, u.ID, "$2a$10$anewhashanewhashanewhashanewhashanewhas", proofOf(u), disconnect)
		require.True(t, errors.Is(err, user.ErrNotFound), "disconnect_apps=%v: got %v, want user.ErrNotFound", disconnect, err)
	}
	var stored string
	require.NoError(t, tx.QueryRowContext(ctx, `SELECT password_hash FROM users WHERE id = $1`, u.ID).Scan(&stored))
	require.Equal(t, u.PasswordHash, stored)
}
