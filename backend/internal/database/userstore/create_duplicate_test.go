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
