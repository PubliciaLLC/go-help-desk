package server_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// Changing a password takes the current one.
//
// It took a session cookie and nothing else. So anyone who got hold of a
// session — a shared machine left unlocked, a stolen cookie — could set a new
// password, and because the change also revokes every other session, the
// owner was locked out of their own account permanently. A borrowed session
// became a taken account.
//
// The frontend's API client has sent current_password since it was written.
// Nothing read it.
func TestChangePassword_RequiresTheCurrentPassword(t *testing.T) {
	cases := []struct {
		name string
		body map[string]any
		want int
		// code is the error code expected with a refusal. A wrong current
		// password is 400, not 401: the session is fine, and a 401 makes the
		// web client sign the person out as if it had expired (#555).
		code string
	}{
		{
			name: "no current password at all",
			body: map[string]any{"new_password": "a-much-better-password"},
			want: http.StatusBadRequest,
			code: "invalid_current_password",
		},
		{
			name: "the wrong current password",
			body: map[string]any{"current_password": "not-it", "new_password": "a-much-better-password"},
			want: http.StatusBadRequest,
			code: "invalid_current_password",
		},
		{
			name: "the right one",
			body: map[string]any{"current_password": "password", "new_password": "a-much-better-password"},
			want: http.StatusNoContent,
		},
		{
			// The original field name, still honoured so an API consumer
			// using it is not broken by the rename — but the current password
			// is required either way, which is the part that was missing.
			name: "the old field name, with the current password",
			body: map[string]any{"current_password": "password", "password": "a-much-better-password"},
			want: http.StatusNoContent,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h, cleanup := newHarness(t)
			defer cleanup()

			sess := loggedIn(t, h)
			res, body := sess.send(t, http.MethodPatch, "/api/v1/me/password", tc.body)
			require.Equal(t, tc.want, res.StatusCode, "body: %s", body)
			if tc.code != "" {
				require.Contains(t, string(body), tc.code)
			}
		})
	}
}

// The same minimum on every path that sets a password.
//
// It was three different rules: self-service required eight characters, and
// admin create, admin reset and first-run setup each required one. An
// administrator could create an account with the password "a", or reset one
// to "b", without trying to — and the worst case, an administrator account
// created during setup, was the least guarded of the four.
func TestPassword_TheMinimumAppliesEverywhere(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	t.Run("admin create", func(t *testing.T) {
		res := h.doAsAdminSession(t, http.MethodPost, "/api/v1/admin/users", map[string]any{
			"email": "shortpw@test.local", "display_name": "Short", "role": "user",
			"password": "a",
		})
		defer res.Body.Close()
		require.Equal(t, http.StatusBadRequest, res.StatusCode)
	})

	t.Run("admin reset", func(t *testing.T) {
		res := h.doAsAdminSession(t, http.MethodPost,
			"/api/v1/admin/users/"+h.userID.String()+"/password", map[string]any{"new_password": "b"})
		defer res.Body.Close()
		require.Equal(t, http.StatusBadRequest, res.StatusCode)
	})
}

// The same maximum on every path that sets a password.
// 72 bytes is bcrypt's limit; anything longer is refused with a 400 that names the limit.
func TestPassword_TheMaximumAppliesEverywhere(t *testing.T) {
	long := strings.Repeat("密", 25) // 25 characters × 3 bytes = 75 bytes

	t.Run("admin create", func(t *testing.T) {
		h, cleanup := newHarness(t)
		defer cleanup()

		res := h.doAsAdminSession(t, http.MethodPost, "/api/v1/admin/users", map[string]any{
			"email": "longpw@test.local", "display_name": "Long", "role": "user",
			"password": long,
		})
		defer res.Body.Close()
		require.Equal(t, http.StatusBadRequest, res.StatusCode)

		var body struct {
			Error struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		_ = json.NewDecoder(res.Body).Decode(&body)
		require.Equal(t, "bad_request", body.Error.Code)
		require.Contains(t, body.Error.Message, "72 bytes")
	})

	t.Run("admin reset", func(t *testing.T) {
		h, cleanup := newHarness(t)
		defer cleanup()

		res := h.doAsAdminSession(t, http.MethodPost,
			"/api/v1/admin/users/"+h.userID.String()+"/password", map[string]any{"new_password": long})
		defer res.Body.Close()
		require.Equal(t, http.StatusBadRequest, res.StatusCode)

		var body struct {
			Error struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		_ = json.NewDecoder(res.Body).Decode(&body)
		require.Equal(t, "bad_request", body.Error.Code)
		require.Contains(t, body.Error.Message, "72 bytes")
	})

	t.Run("self-service change", func(t *testing.T) {
		h, cleanup := newHarness(t)
		defer cleanup()

		sess := loggedIn(t, h)
		res, bodyStr := sess.send(t, http.MethodPatch, "/api/v1/me/password", map[string]any{
			"current_password": "password",
			"new_password":     long,
		})
		require.Equal(t, http.StatusBadRequest, res.StatusCode)

		var body struct {
			Error struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		_ = json.Unmarshal([]byte(bodyStr), &body)
		require.Equal(t, "bad_request", body.Error.Code)
		require.Contains(t, body.Error.Message, "72 bytes")

		// The old password still works, so the change was not applied.
		sess2 := loggedIn(t, h)
		require.NotNil(t, sess2, "login with the old password must still work after a refused change")
	})

	t.Run("setup", func(t *testing.T) {
		h, cleanup := newBareHarness(t)
		defer cleanup()

		// The long password is refused.
		res := h.doUnauth(t, http.MethodPost, "/api/v1/setup", map[string]any{
			"email": "root@test.local", "display_name": "Root", "password": long,
		})
		defer res.Body.Close()
		require.Equal(t, http.StatusBadRequest, res.StatusCode)

		var body struct {
			Error struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		_ = json.NewDecoder(res.Body).Decode(&body)
		require.Equal(t, "bad_request", body.Error.Code)
		require.Contains(t, body.Error.Message, "72 bytes")

		// Setup is still open. A 72-byte password succeeds.
		res = h.doUnauth(t, http.MethodPost, "/api/v1/setup", map[string]any{
			"email": "root@test.local", "display_name": "Root", "password": strings.Repeat("a", 72),
		})
		defer res.Body.Close()
		require.Equal(t, http.StatusCreated, res.StatusCode)
	})
}

// S-1: a password change in flight when the owner's cleanup ends the session it
// was made from writes nothing. The owner's first factor moves no epoch, so the
// change's own epoch check does not refuse it; the caller's row, read under the
// account's lock, does, and the answer is 401 session_ended.
func TestChangePassword_FromSessionEndedInFlightWritesNothing(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	mfaOptionalForStaff(t, h)
	attacker := staffPasswordLogin(t, h)
	owner := staffPasswordLogin(t, h)

	h.srv.AfterSessionLoadForTest(func() {
		_, res, body := enrolWith(t, owner, nil)
		require.Equal(t, http.StatusOK, res.StatusCode, "owner enrol: %s", body)
		res, body = owner.send(t, http.MethodPost, "/api/v1/me/sessions/end-unverified", nil)
		require.Equal(t, http.StatusOK, res.StatusCode, "owner end-unverified: %s", body)
	})
	res, body := attacker.send(t, http.MethodPatch, "/api/v1/me/password", map[string]any{
		"current_password": "password", "new_password": "attacker-chosen-password-123",
	})
	require.Equal(t, http.StatusUnauthorized, res.StatusCode, "body: %s", body)
	require.Contains(t, string(body), "session_ended")
	_, err := h.userSvc.VerifyPassword(context.Background(), "staff@test.local", "attacker-chosen-password-123")
	require.Error(t, err, "an ended session changed the owner's password")
}
