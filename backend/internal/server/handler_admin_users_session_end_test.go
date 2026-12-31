package server_test

import (
	"context"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// An administrator's disable, MFA reset, role change and delete each end every
// session of the account (#1032), a half-signed-in one included. The statement
// that makes the change does it; no handler deletes sessions afterwards, so
// this is the check that they are gone.
func TestAdminUserChange_EndsEverySessionOfTheAccount(t *testing.T) {
	cases := []struct {
		name, method string
		body         any
		status       int
		// roleAfter is the role a session started after the change carries;
		// empty when the account can have no new session.
		roleAfter user.Role
		reEnable  bool // a disabled account must be enabled to start one
	}{
		{"disable", http.MethodPatch, map[string]any{"disabled": true}, http.StatusOK, user.RoleStaff, true},
		{"reset MFA", http.MethodPatch, map[string]any{"reset_mfa": true}, http.StatusOK, user.RoleStaff, false},
		{"role change", http.MethodPatch, map[string]any{"role": "user"}, http.StatusOK, user.RoleUser, false},
		{"delete", http.MethodDelete, nil, http.StatusNoContent, "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h, cleanup := newHarness(t)
			defer cleanup()

			full := h.sessionCookieFor(t, auth.SessionData{UserID: h.staffID, Role: user.RoleStaff, MFAPassed: true})
			half := h.sessionCookieFor(t, auth.SessionData{
				UserID: h.staffID, Role: user.RoleStaff, PendingUntil: time.Now().Add(time.Hour),
			})
			require.Equal(t, http.StatusOK, h.doWithCookie(t, full, "/api/v1/me").StatusCode)
			require.NotEqual(t, http.StatusUnauthorized, h.doWithCookie(t, half, "/api/v1/me").StatusCode)
			require.Equal(t, 2, sessionRows(t, h, h.staffID))

			admin := h.sessionFor(t, h.adminID, user.RoleAdmin)
			path := fmt.Sprintf("/api/v1/admin/users/%s", h.staffID)
			res, body := admin.send(t, tc.method, path, tc.body)
			require.Equal(t, tc.status, res.StatusCode, "%s", body)

			// assert, not require: a failure should say which of the three it is.
			assert.Zero(t, sessionRows(t, h, h.staffID), "session rows survived")
			assert.Equal(t, http.StatusUnauthorized, h.doWithCookie(t, full, "/api/v1/me").StatusCode, "signed-in cookie")
			assert.Equal(t, http.StatusUnauthorized, h.doWithCookie(t, half, "/api/v1/me").StatusCode, "half-signed-in cookie")

			if tc.roleAfter == "" {
				return
			}
			if tc.reEnable {
				res, body = admin.send(t, http.MethodPatch, path, map[string]any{"disabled": false})
				require.Equal(t, http.StatusOK, res.StatusCode, "%s", body)
			}
			later := h.sessionCookieFor(t, auth.SessionData{UserID: h.staffID, Role: tc.roleAfter, MFAPassed: true})
			require.Equal(t, http.StatusOK, h.doWithCookie(t, later, "/api/v1/me").StatusCode,
				"a session started after the change must survive")
		})
	}
}

func sessionRows(t *testing.T, h *harness, id uuid.UUID) int {
	t.Helper()
	var n int
	require.NoError(t, h.tx.QueryRowContext(context.Background(), `SELECT count(*) FROM sessions WHERE user_id = $1`, id).Scan(&n))
	return n
}
