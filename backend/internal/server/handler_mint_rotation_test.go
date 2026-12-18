package server_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// WP6: the re-mint of a session is one transaction in the store, so a
// restricted session cannot be freed by a last-factor removal that races its
// own re-mint. The race itself is staged at the store (sessionstore's
// TestMint_WaitsForAnOwnerFactorWriteAndRefusesAnEndedRow). This pins the
// result over HTTP: the account's last factor goes, and the restricted session
// that was waiting on the account does not come back.
func TestMint_AcrossALastFactorRemovalDoesNotFreeARestrictedSession(t *testing.T) {
	h, s, key := cloneHarness(t, 0)
	res, body := signInWithKey(t, h, s, key, 0)
	require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", body)
	keepLastCookies(s)
	id := keyIDOf(t, h, key.CredentialID)

	// A password-only session of the account: it proved nothing the account
	// still holds, so it is restricted while the key is there.
	restricted := cookiesFrom(h.sessionCookieFor(t, auth.SessionData{UserID: h.staffID, Role: user.RoleStaff, MFAPassed: true}))
	require.Equal(t, http.StatusOK, meStatus(t, h, restricted), "precondition: the restricted session is live")

	// The caller removes the last factor. The removal ends every session the
	// account holds but the caller's, and the caller is kept.
	res, body = s.send(t, http.MethodDelete, "/api/v1/me/passkeys/"+id.String(), nil)
	require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)

	require.Equal(t, 1, sessionCount(t, h), "only the caller's session remains")
	require.Equal(t, http.StatusUnauthorized, meStatus(t, h, restricted),
		"the restricted session must not come back on an account with no factor")
}
