package server_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

// S5 (Fable): with passkeys unavailable on the instance (#494) the passkey
// requirement is suspended, so removing the account's last passkey is allowed
// even under a role that lists passkeys as required. The handler asks the
// requirement through passkeyRequiredFor, which carries the suspension; asking
// the admin service directly would refuse this removal (409) and lock out the
// account whose passkeys cannot be used.
func TestDeletePasskey_PasskeysOffSuspendsTheRoleRequirement(t *testing.T) {
	h, cleanup := newHarnessPasskeysOff(t)
	defer cleanup()
	ctx := context.Background()
	mfaOptionalForStaff(t, h)
	require.NoError(t, h.adminSvc.SetRaw(ctx, admin.KeyPasskeyRequiredRoles, []byte(`["staff"]`)))
	testutil.SetUserTOTP(t, h.dbtx, harnessAtRestKey(t), h.staffID, "PASSKEYS-OFF-TOTP", true)
	require.NoError(t, h.passkeyStore.Create(ctx, passkeyFor(h.staffID, "last-key")))
	creds, err := h.passkeyStore.ListByUser(ctx, h.staffID)
	require.NoError(t, err)
	require.Len(t, creds, 1)

	s := verifiedSession(t, h, h.staffID, user.RoleStaff)
	res, body := s.send(t, http.MethodDelete, "/api/v1/me/passkeys/"+creds[0].ID.String(), nil)
	require.Equal(t, http.StatusOK, res.StatusCode, "the requirement applied while passkeys are unavailable: %s", body)
	require.Equal(t, int64(0), passkeysOnAccount(t, h))
}
