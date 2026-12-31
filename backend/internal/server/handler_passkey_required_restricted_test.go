package server_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/pquerna/otp/totp"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

// S1 (Opus): a session restricted in a role that requires a passkey must not
// regain access with a TOTP code alone. The account holds TOTP and two keys;
// the session proved key X, and removing X (case 3) restricted it, the other
// key remaining. A code is refused (403 passkey_required); a passkey assertion
// with the other key restores access.
func TestPasskeyRequiredRole_ARestrictedSessionCannotLiftWithTOTPAlone(t *testing.T) {
	h, _, keyX := cloneHarness(t, 0)
	ctx := context.Background()
	secret := directTOTP(t, h)
	keyY := addSoftKey(t, h)

	sx := signedInWithSoftKey(t, h, keyX)
	require.NoError(t, h.adminSvc.SetRaw(ctx, admin.KeyPasskeyRequiredRoles, []byte(`["staff"]`)))

	res, body := sx.send(t, http.MethodDelete, "/api/v1/me/passkeys/"+keyIDOf(t, h, keyX.CredentialID).String(), nil)
	require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)
	require.JSONEq(t, `{"sessions_ended":1,"caller_restricted":true}`, string(body)) // the harness's password-only session
	require.True(t, isRestricted(t, sx), "precondition: the session that proved the removed key is restricted")

	code, err := totp.GenerateCode(secret, time.Now())
	require.NoError(t, err)
	res, body = sx.send(t, http.MethodPost, "/api/v1/auth/local/mfa/verify", map[string]any{"code": code})
	require.Equal(t, http.StatusForbidden, res.StatusCode, "a code alone lifted the restriction in a passkey-required role: %s", body)
	require.Equal(t, "passkey_required", errCodeOf(t, body))
	require.Contains(t, string(body), "If you no longer have your passkey, ask an administrator to remove it.")
	res, body = sx.send(t, http.MethodGet, "/api/v1/tickets", nil)
	refusedAsCleanup(t, res, body, "after a refused code")

	res, body = signInWithKey(t, h, sx, keyY, 0)
	require.Equal(t, http.StatusNoContent, res.StatusCode, "a passkey assertion did not restore access: %s", body)
	res, body = sx.send(t, http.MethodGet, "/api/v1/tickets", nil)
	require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)
}

// S-3: while passkeys are unavailable (#494) the passkey policy is suspended, so
// the 403 passkey_required is not answered: a restricted session in a listed role
// lifts its restriction with a TOTP code, as it would with no policy at all. The
// session proved the TOTP the owner then replaced, so it is restricted by the
// fingerprint change; the new code restores it.
func TestPasskeyRequiredRole_PasskeysUnavailableStillLiftsWithTOTP(t *testing.T) {
	h, cleanup := newHarnessPasskeysOff(t)
	defer cleanup()
	enrollMFA(t, context.Background(), h.dbtx, h.staffID)
	requirePasskeysFor(t, h, "staff")

	s, got := loginAs(t, h, "staff@test.local")
	require.True(t, got.MFANeeded)
	res, body := s.send(t, http.MethodPost, "/api/v1/auth/local/mfa/verify",
		map[string]any{"code": totpCodeFor(t, h, h.staffID)})
	require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", body)
	requireSignedIn(t, s)

	// The owner replaces the TOTP the session proved (written under the store, as
	// the service refuses a second enrolment while one is set).
	testutil.SetUserTOTP(t, h.dbtx, harnessAtRestKey(t), h.staffID, "JBSWY3DPEHPK3PXP", true)
	require.True(t, isRestricted(t, s), "precondition: the session proved the replaced TOTP")

	res, body = s.send(t, http.MethodPost, "/api/v1/auth/local/mfa/verify",
		map[string]any{"code": totpCodeFor(t, h, h.staffID)})
	require.Equal(t, http.StatusNoContent, res.StatusCode, "passkeys are unavailable: the policy is suspended, body: %s", body)
	require.False(t, isRestricted(t, s), "a code did not lift the restriction")
	res, body = s.send(t, http.MethodGet, "/api/v1/tickets", nil)
	require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)
}
