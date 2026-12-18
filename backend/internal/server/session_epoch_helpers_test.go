package server_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// currentProof is what the account holder holds who has just checked their
// current password from a session of the account's current epoch: a live
// session row of the account, which the change checks under its lock. The row
// is a legacy one (no ProvedWith), which Restricted trusts at load, so it is
// not restricted whatever factors the account holds.
func (h *harness) currentProof(t *testing.T, id uuid.UUID) user.PasswordProof {
	t.Helper()
	u, err := h.userSvc.GetByIDAdmin(context.Background(), id)
	require.NoError(t, err)
	_, sid := h.legacySessionFor(t, auth.SessionData{UserID: id, Role: u.Role, MFAPassed: true, FactorVerified: true})
	return user.PasswordProof{VerifiedHash: u.PasswordHash, SessionEpoch: u.SessionEpoch, CallerSession: sid}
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
