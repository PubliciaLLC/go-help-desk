package server_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// currentProof is what the account holder holds who has just checked their
// current password from a session of the account's current epoch.
func (h *harness) currentProof(t *testing.T, id uuid.UUID) user.PasswordProof {
	t.Helper()
	u, err := h.userSvc.GetByIDAdmin(context.Background(), id)
	require.NoError(t, err)
	return user.PasswordProof{VerifiedHash: u.PasswordHash, SessionEpoch: u.SessionEpoch}
}

// epochOf is the account's security epoch as it is now; 0 for no account (the
// pre-login state, or an id a test made up).
func (h *harness) epochOf(t *testing.T, id uuid.UUID) int64 {
	t.Helper()
	u, err := h.userStore.GetByIDAdmin(context.Background(), id)
	if errors.Is(err, user.ErrNotFound) {
		return 0
	}
	require.NoError(t, err)
	return u.SessionEpoch
}
