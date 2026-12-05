package server_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
)

// B2: the restriction applies only while the instance's MFA setting is on. An
// account that holds a factor, signed in with a password while MFA is off, is
// an ordinary full session. Turning MFA on restricts that session at its next
// load; turning it off again lifts the restriction.
func TestInstanceMFAOff_AnAccountWithAFactorSignsInNormally(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	enrollMFA(t, ctx, h.userSvc, h.staffID)
	require.NoError(t, h.adminSvc.SetBool(ctx, admin.KeyMFAEnabled, false))

	s := staffPasswordLogin(t, h)
	res, body := s.send(t, http.MethodGet, "/api/v1/tickets", nil)
	require.Equal(t, http.StatusOK, res.StatusCode, "a password sign-in with MFA off was restricted: %s", body)

	require.NoError(t, h.adminSvc.SetBool(ctx, admin.KeyMFAEnabled, true))
	res, body = s.send(t, http.MethodGet, "/api/v1/tickets", nil)
	require.Equal(t, http.StatusForbidden, res.StatusCode, "body: %s", body)
	refusedAsCleanup(t, res, body, "the password-only session after MFA was turned on")

	require.NoError(t, h.adminSvc.SetBool(ctx, admin.KeyMFAEnabled, false))
	res, body = s.send(t, http.MethodGet, "/api/v1/tickets", nil)
	require.Equal(t, http.StatusOK, res.StatusCode, "turning MFA off again did not lift the restriction: %s", body)
}
