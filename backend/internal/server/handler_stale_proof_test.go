package server_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/pquerna/otp/totp"
	"github.com/stretchr/testify/require"
)

// A half-signed-in session (it owes a passkey, and verified the TOTP the account
// had when it signed in) keeps no power over the account's factors once the
// owner replaces that TOTP. Its proof is one the account no longer holds, and
// MFAPassed is false, so the load rule does not restrict it; the write it asks
// for is refused under the account's lock, and the owner's secret stays.
func TestStaleProof_HalfSignedInSessionCannotReplaceAfterOwnerReplaces(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	mfaOptionalForStaff(t, h)
	old := directTOTP(t, h)
	owner := staffPasswordLogin(t, h)
	proveTOTP(t, owner, old)
	require.Equal(t, http.StatusOK, ticketsStatus(t, owner))

	requirePasskeysFor(t, h, "staff") // the policy arrives after the owner signed in

	att, got := loginAs(t, h, "staff@test.local")
	require.True(t, got.MFANeeded, "the attacker's sign-in owes a second step")
	code, err := totp.GenerateCode(old, time.Now())
	require.NoError(t, err)
	res, body := att.send(t, http.MethodPost, "/api/v1/auth/local/mfa/verify", map[string]any{"code": code})
	require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", body)
	require.NotEqual(t, http.StatusOK, ticketsStatus(t, att), "precondition: the session still owes a passkey")

	fresh, res, body := enrolWith(t, owner, nil)
	require.Equal(t, http.StatusOK, res.StatusCode, "owner replace: %s", body)
	require.Contains(t, string(body), `"sessions_ended":1`, "the session that proved the replaced TOTP is ended by the replacement")

	// The half-signed-in session is gone, not kept for a later refusal.
	res, body = att.send(t, http.MethodGet, "/api/v1/me", nil)
	require.Equal(t, http.StatusUnauthorized, res.StatusCode, "the replaced proof's session survived; body: %s", body)

	res, body = att.send(t, http.MethodPost, "/api/v1/me/mfa/enroll", nil)
	require.Equal(t, http.StatusUnauthorized, res.StatusCode, "a stale proof staged an enrolment: %s", body)
	code, err = totp.GenerateCode(fresh, time.Now())
	require.NoError(t, err)
	res, body = att.send(t, http.MethodPost, "/api/v1/me/mfa/enroll/confirm", map[string]any{"code": code})
	require.Equal(t, http.StatusUnauthorized, res.StatusCode, "a stale proof wrote the factor: %s", body)
	require.Equal(t, fresh, staffSecret(t, h), "the account's secret is the owner's")
}
