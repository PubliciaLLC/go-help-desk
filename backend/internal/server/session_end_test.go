package server_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/pquerna/otp/totp"
	"github.com/stretchr/testify/require"
)

// sessionEnd is the exact end of the account's one session row.
func sessionEnd(t *testing.T, h *harness, s *session) time.Time {
	t.Helper()
	var end time.Time
	require.NoError(t, h.tx.QueryRow(`SELECT max(expires_at) FROM sessions WHERE user_id IS NOT NULL`).Scan(&end))
	require.InDelta(t, time.Until(end).Seconds(), sessionLifetimeLeft(t, h, s.jar).Seconds(), 5)
	return end
}

// A session ends seven days after the sign-in that made it. Whatever re-issues
// it keeps that end to the microsecond: a rounded number of seconds left would
// move it a little on every re-issue.
func TestSessionEnd_NoReissueMovesIt(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	s := loggedInAdmin(t, h)
	_, err := h.tx.Exec(`UPDATE sessions SET expires_at = clock_timestamp() + interval '1 hour'`)
	require.NoError(t, err)
	want := sessionEnd(t, h, s)

	step := func(name, method, path string, body map[string]any, status int) []byte {
		t.Helper()
		res, out := s.send(t, method, path, body)
		require.Equal(t, status, res.StatusCode, "%s: %s", name, out)
		keepLastCookies(s)
		require.True(t, want.Equal(sessionEnd(t, h, s)), "%s moved the end: want %s, got %s", name, want, sessionEnd(t, h, s))
		return out
	}
	for range 3 {
		step("confirming who you are", http.MethodPost, "/api/v1/me/reauth", map[string]any{"password": "password"}, http.StatusNoContent)
	}

	// A factor change, without and then with the box that moves the epoch.
	for _, box := range []bool{false, true} {
		var out struct {
			Secret string `json:"secret"`
		}
		require.NoError(t, json.Unmarshal(step("starting an enrolment", http.MethodPost, "/api/v1/me/mfa/enroll", nil, http.StatusOK), &out))
		code, err := totp.GenerateCode(out.Secret, time.Now())
		require.NoError(t, err)
		step("adopting an authenticator", http.MethodPost, "/api/v1/me/mfa/enroll/confirm",
			map[string]any{"code": code, "disconnect_other_sessions": box}, http.StatusOK)
	}

	step("changing the password", http.MethodPatch, "/api/v1/me/password",
		map[string]any{"current_password": "password", "new_password": "another-password-1"}, http.StatusNoContent)
}

// The half-signed-in row is short, but the sign-in it belongs to is not: the
// second step finishes with the whole lifetime.
func TestSessionEnd_TheSecondStepGetsTheFullLifetime(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	requireMFAFor(t, h, "staff")
	enrollMFA(t, context.Background(), h.userStore, h.staffID)
	u, err := h.userSvc.GetByID(context.Background(), h.staffID)
	require.NoError(t, err)

	s, _ := loginAs(t, h, "staff@test.local")
	require.Less(t, sessionLifetimeLeft(t, h, s.jar), time.Hour, "owing a code is short-lived")

	code, err := totp.GenerateCode(u.MFASecret, time.Now())
	require.NoError(t, err)
	res, body := s.send(t, http.MethodPost, "/api/v1/auth/local/mfa/verify", map[string]any{"code": code})
	require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", body)
	keepLastCookies(s)
	require.Greater(t, sessionLifetimeLeft(t, h, s.jar), 6*24*time.Hour)
}

// Removing the last factor leaves a session that owes an enrolment, with a few
// minutes to do it. Completing it continues the session: a caller must not get
// another seven days by removing a factor and adding it again.
func TestSessionEnd_RemovingAndAddingAFactorKeepsIt(t *testing.T) {
	h, s, id := enrolNowHarness(t)
	_, err := h.tx.Exec(`UPDATE sessions SET expires_at = clock_timestamp() + interval '1 hour'`)
	require.NoError(t, err)
	want := sessionEnd(t, h, s)

	res, body := s.send(t, http.MethodDelete, "/api/v1/me/passkeys/"+id.String(), nil)
	require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)
	keepLastCookies(s)
	require.Less(t, sessionLifetimeLeft(t, h, s.jar), 20*time.Minute, "an owed enrolment has its own short window")

	res, body = s.send(t, http.MethodPost, "/api/v1/me/mfa/enroll", nil)
	require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)
	keepLastCookies(s)
	var out struct {
		Secret string `json:"secret"`
	}
	require.NoError(t, json.Unmarshal(body, &out))
	code, err := totp.GenerateCode(out.Secret, time.Now())
	require.NoError(t, err)
	res, body = s.send(t, http.MethodPost, "/api/v1/me/mfa/enroll/confirm", map[string]any{"code": code})
	require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)
	keepLastCookies(s)
	require.True(t, want.Equal(sessionEnd(t, h, s)), "want %s, got %s", want, sessionEnd(t, h, s))
}
