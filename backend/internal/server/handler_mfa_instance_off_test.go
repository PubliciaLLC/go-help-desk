package server_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/pquerna/otp/totp"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
)

// World B: an account that holds a factor is asked for it at a password sign-in
// whatever the instance's MFA setting says. The setting only decides which roles
// must set one up. Turning it off, on and off again changes nothing about the
// holder's sign-in.
func TestSecondStep_AHolderIsAskedWhateverTheSetting(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	enrollMFA(t, ctx, h.userSvc, h.staffID)

	for _, on := range []bool{false, true, false} {
		require.NoError(t, h.adminSvc.SetBool(ctx, admin.KeyMFAEnabled, on))
		s := &session{h: h}
		res, body := s.send(t, http.MethodPost, "/api/v1/auth/local/login", map[string]any{
			"email": "staff@test.local", "password": "password",
		})
		require.Equal(t, http.StatusOK, res.StatusCode, "setting on=%v: body: %s", on, body)
		var login map[string]any
		require.NoError(t, json.Unmarshal(body, &login))
		require.True(t, login["mfa_needed"].(bool), "setting on=%v: a holder was not asked for her factor", on)

		res, body = s.send(t, http.MethodGet, "/api/v1/tickets", nil)
		require.Equal(t, http.StatusForbidden, res.StatusCode, "setting on=%v: an unproven holder reached the tickets; body: %s", on, body)
	}
}

// A session minted before the factor existed (password only, FactorVerified
// false) on an account that now holds a factor is restricted at its next load
// even though the setting is off. It verifies, and is restored.
func TestSecondStep_AHoldersPasswordSessionFromBeforeIsRestrictedOnce(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	require.NoError(t, h.adminSvc.SetBool(ctx, admin.KeyMFAEnabled, false))

	s := staffPasswordLogin(t, h)
	// The factor is added by a write that does not come from this session.
	secret, _, err := h.userSvc.EnrollMFA(ctx, h.staffID, "test", false)
	require.NoError(t, err)
	code, err := totp.GenerateCode(secret, time.Now())
	require.NoError(t, err)
	require.NoError(t, h.userSvc.ConfirmMFAEnrollment(ctx, h.staffID, code))

	res, body := s.send(t, http.MethodGet, "/api/v1/tickets", nil)
	require.Equal(t, http.StatusForbidden, res.StatusCode, "body: %s", body)
	refusedAsCleanup(t, res, body, "the password-only session of a factor holder with the setting off")

	code, err = totp.GenerateCode(secret, time.Now())
	require.NoError(t, err)
	res, body = s.send(t, http.MethodPost, "/api/v1/auth/local/mfa/verify", map[string]any{"code": code})
	require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", body)

	res, body = s.send(t, http.MethodGet, "/api/v1/tickets", nil)
	require.Equal(t, http.StatusOK, res.StatusCode, "verifying did not restore the session: %s", body)
}

// While passkeys are unavailable, an account whose only second factor is a
// passkey is refused at a password sign-in whatever the setting says (#494).
func TestSecondStep_PasskeyOnlyHolderIsStrandedWhateverTheSetting(t *testing.T) {
	for _, on := range []bool{false, true} {
		t.Run(map[bool]string{false: "setting off", true: "setting on"}[on], func(t *testing.T) {
			h, cleanup := newHarnessPasskeysOff(t)
			defer cleanup()
			require.NoError(t, h.adminSvc.SetBool(context.Background(), admin.KeyMFAEnabled, on))
			require.NoError(t, h.passkeyStore.Create(context.Background(), passkeyFor(h.userID, "stranded")))

			s, res, out := signIn(t, h, "user@test.local")
			requireRefusedPasskeyUnavailable(t, s, res, out)
		})
	}
}
