package server_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/pquerna/otp/totp"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// S-21: a TOTP code is accepted once. POST /auth/local/mfa/verify refuses a
// code whose time step an earlier accepted code already used, with the same
// status and code as a wrong code and its own message.

const verifyPath = "/api/v1/auth/local/mfa/verify"

func TestMFAVerify_ACodeIsAcceptedOnce(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	enrollMFA(t, context.Background(), h.userSvc, h.staffID)
	code := totpCodeFor(t, h, h.staffID)

	first, _ := loginAs(t, h, "staff@test.local")
	res, body := first.send(t, http.MethodPost, verifyPath, map[string]any{"code": code})
	require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", body)

	second, _ := loginAs(t, h, "staff@test.local")
	res, body = second.send(t, http.MethodPost, verifyPath, map[string]any{"code": code})
	require.Equal(t, http.StatusUnauthorized, res.StatusCode, "body: %s", body)
	require.Contains(t, string(body), "invalid_mfa_code")
	require.Contains(t, string(body), "already been used")
	requireMFARefused(t, second)
}

// enrolFirstFactor runs first enrolment through the routes, in a session that
// passed the password, and returns the code that confirmed it.
func enrolFirstFactor(t *testing.T, h *harness) string {
	t.Helper()
	s := &session{h: h, jar: cookiesFrom(h.sessionCookieFor(t, auth.SessionData{UserID: h.staffID, Role: user.RoleStaff, MFAPassed: true}))}
	res, body := s.send(t, http.MethodPost, "/api/v1/me/mfa/enroll", nil)
	require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)
	var staged map[string]string
	require.NoError(t, json.Unmarshal(body, &staged))
	code, err := totp.GenerateCode(staged["secret"], time.Now())
	require.NoError(t, err)
	res, body = s.send(t, http.MethodPost, "/api/v1/me/mfa/enroll/confirm", map[string]any{"code": code})
	require.Less(t, res.StatusCode, 300, "body: %s", body)
	return code
}

// The code that confirmed an enrolment is recorded, so the same code cannot
// then be used to sign in within its window.
func TestMFAVerify_TheEnrolmentCodeCannotBeReused(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	code := enrolFirstFactor(t, h)

	s, _ := loginAs(t, h, "staff@test.local")
	res, body := s.send(t, http.MethodPost, verifyPath, map[string]any{"code": code})
	require.Equal(t, http.StatusUnauthorized, res.StatusCode, "body: %s", body)
	require.Contains(t, string(body), "already been used")
}

// Reset MFA forgets the last step, so the account that enrols again is not
// refused a later code from its new authenticator.
func TestMFAVerify_AfterResetMFANewEnrolmentWorks(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	enrollMFA(t, ctx, h.userSvc, h.staffID)
	s, _ := loginAs(t, h, "staff@test.local")
	res, body := s.send(t, http.MethodPost, verifyPath, map[string]any{"code": totpCodeFor(t, h, h.staffID)})
	require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", body)

	require.NoError(t, h.userSvc.ResetMFA(ctx, h.staffID, nil))
	confirmed := enrolFirstFactor(t, h)
	u, err := h.userSvc.GetByID(ctx, h.staffID)
	require.NoError(t, err)
	later, err := totp.GenerateCode(u.MFASecret, time.Now().Add(30*time.Second))
	require.NoError(t, err)
	require.NotEqual(t, confirmed, later)

	s2, _ := loginAs(t, h, "staff@test.local")
	res, body = s2.send(t, http.MethodPost, verifyPath, map[string]any{"code": later})
	require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", body)
}
