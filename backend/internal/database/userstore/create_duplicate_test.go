package userstore_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// Create names a duplicate address itself, so the domain layer never has to
// read a driver error.
func TestCreate_DuplicateAddressIsErrEmailTaken(t *testing.T) {
	e := newEmailCaseEnv(t)
	addr := uuid.NewString() + "@example.com"
	e.insert(t, addr, "user", "")
	err := e.store.Create(context.Background(), user.User{ID: uuid.New(), Email: addr, DisplayName: "Twin", Role: user.RoleUser})
	require.ErrorIs(t, err, user.ErrEmailTaken)
}

// A taken address is not a database error: the transaction the create ran in
// can still be used. The import relies on it to answer "exists" for a row and
// carry on (#876).
func TestCreate_ATakenAddressLeavesTheTransactionUsable(t *testing.T) {
	e := newSAMLEnv(t)
	addr := uniqueAddr("taken")
	e.localUser(t, addr)
	twin := user.User{ID: uuid.New(), Email: addr, DisplayName: "Twin", Role: user.RoleUser, Theme: user.ThemeDevice}

	require.ErrorIs(t, e.store.Create(e.ctx, twin), user.ErrEmailTaken)
	_, err := e.store.CreateReleasingDeleted(e.ctx, twin, user.ReleaseAnyDeleted)
	require.ErrorIs(t, err, user.ErrEmailTaken)

	require.Equal(t, 1, e.count(t, `SELECT count(*) FROM users WHERE email = $1`, addr))
}
