package server_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// S1 (b): a restricted session in a passkey-required role on an account with an
// authenticator app and no passkey. A correct code leaves the session half
// signed in, owing a first passkey, and the registration routes take it.
func TestPasskeyRequiredRole_RestrictedSessionWithOnlyTOTPVerifiesThenRegistersAKey(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	enrollMFA(t, context.Background(), h.userStore, h.staffID)
	requirePasskeysFor(t, h, "staff")
	s := restrictedStaffSession(t, h)
	require.True(t, isRestricted(t, s), "precondition")

	res, body := s.send(t, http.MethodPost, "/api/v1/me/passkeys/register/start", nil)
	refusedAsCleanup(t, res, body, "registration before the code")

	res, body = s.send(t, http.MethodPost, "/api/v1/auth/local/mfa/verify",
		map[string]any{"code": totpCodeFor(t, h, h.staffID)})
	require.Equal(t, http.StatusOK, res.StatusCode, "a correct code owing a key: body: %s", body)
	require.JSONEq(t, `{"passkey_enrollment_needed":true}`, string(body))

	// Half signed in, not restricted: the gate no longer applies, and the
	// session is refused everything but the enrolment routes.
	res, body = s.send(t, http.MethodGet, "/api/v1/tickets", nil)
	require.Equal(t, http.StatusForbidden, res.StatusCode, "a code alone gave full access: %s", body)
	require.Equal(t, "mfa_required", errCodeOf(t, body))

	_, sd, ok := storedSession(t, s)
	require.True(t, ok)
	require.False(t, sd.MFAPassed)
	require.True(t, sd.FactorVerified)
	require.Contains(t, sd.ProvedWith, "totp:")
	require.True(t, sd.PasskeyOwed)
	require.True(t, sd.PendingUntil.After(time.Now()))

	res, body = registerKey(t, s)
	require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)
	res, body = s.send(t, http.MethodGet, "/api/v1/tickets", nil)
	require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)
	_, sd, ok = storedSession(t, s)
	require.True(t, ok)
	require.Contains(t, sd.ProvedWith, "passkey:")
}

// The code in this shape is attempted through the durable budget like every
// other: wrong codes are answered 401 until the budget is spent, and then the
// correct code is refused 429.
func TestPasskeyRequiredRole_RestrictedSessionWithOnlyTOTPSpendsAttempts(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	enrollMFA(t, context.Background(), h.userStore, h.staffID)
	requirePasskeysFor(t, h, "staff")
	s := restrictedStaffSession(t, h)

	for i := 0; i < user.MFAMaxFailedAttempts; i++ {
		res, body := s.send(t, http.MethodPost, "/api/v1/auth/local/mfa/verify", map[string]any{"code": "000000"})
		require.Equal(t, http.StatusUnauthorized, res.StatusCode, "wrong code %d: body: %s", i+1, body)
		require.Equal(t, "invalid_mfa_code", errCodeOf(t, body))
	}
	res, body := s.send(t, http.MethodPost, "/api/v1/auth/local/mfa/verify",
		map[string]any{"code": totpCodeFor(t, h, h.staffID)})
	require.Equal(t, http.StatusTooManyRequests, res.StatusCode, "the budget was not spent: body: %s", body)
}
