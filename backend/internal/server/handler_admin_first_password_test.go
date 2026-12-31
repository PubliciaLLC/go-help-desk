package server_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
)

// An administrator may give a password to an account that has none, so that it
// has a way in besides the provider. The rules are the reset's own: temporary,
// recorded, and the single sign-on link stays.
func TestAdminSetPassword_GivesAnAccountWithoutOneAWayIn(t *testing.T) {
	for name, strip := range map[string]func(*testing.T, *harness, string){
		"single sign-on account":     makeSSOOnly,
		"created without a password": makeLocalNoPassword,
	} {
		t.Run(name, func(t *testing.T) {
			h, cleanup := newHarness(t)
			defer cleanup()
			ctx := context.Background()
			strip(t, h, "staff@test.local")
			before, err := h.userSvc.GetByIDAdmin(ctx, h.staffID)
			require.NoError(t, err)
			require.Empty(t, before.PasswordHash)

			admin := signInAsAdmin(t, h)
			res, body := admin.send(t, http.MethodPost, "/api/v1/admin/users/"+h.staffID.String()+"/password",
				map[string]any{"new_password": "a-temporary-password"})
			require.Equal(t, http.StatusNoContent, res.StatusCode, "%s", body)

			after, err := h.userSvc.GetByIDAdmin(ctx, h.staffID)
			require.NoError(t, err)
			require.True(t, after.MustChangePassword)
			require.Equal(t, before.OIDCSubject, after.OIDCSubject, "the single sign-on link stays")

			s := &session{h: h}
			res, body = s.send(t, http.MethodPost, "/api/v1/auth/local/login",
				map[string]any{"email": "staff@test.local", "password": "a-temporary-password"})
			require.Equal(t, http.StatusOK, res.StatusCode, "%s", body)
			require.Contains(t, string(body), `"password_change_required":true`)

			entries, err := h.auditStore.ListByEntity(ctx, "user", h.staffID, 10, 0)
			require.NoError(t, err)
			require.Len(t, entries, 1)
			require.Equal(t, "password_reset_by_admin", entries[0].Action)
			require.Equal(t, h.adminID, *entries[0].ActorID)
		})
	}
}

// The caller's own password is changed on the Account page, never here.
func TestAdminSetPassword_OwnAccountUsesTheAccountPage(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	admin := signInAsAdmin(t, h)
	res, body := admin.send(t, http.MethodPost, "/api/v1/admin/users/"+h.adminID.String()+"/password",
		map[string]any{"new_password": "a-brand-new-password"})
	require.Equal(t, http.StatusConflict, res.StatusCode, "%s", body)
	require.Equal(t, "own_account", errCodeOf(t, body))

	// Nothing changed: the password still signs in and the session still works.
	res, body = (&session{h: h}).send(t, http.MethodPost, "/api/v1/auth/local/login",
		map[string]any{"email": "admin@test.local", "password": "password"})
	require.Equal(t, http.StatusOK, res.StatusCode, "%s", body)
	res, _ = admin.send(t, http.MethodGet, "/api/v1/me", nil)
	require.Equal(t, http.StatusOK, res.StatusCode)
}
