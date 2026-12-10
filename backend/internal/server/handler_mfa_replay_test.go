package server_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/pquerna/otp/totp"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// S-21: a TOTP code is accepted once. POST /auth/local/mfa/verify refuses a
// code whose time step an earlier accepted code already used, with the same
// status and code as a wrong code and its own message.

const verifyPath = "/api/v1/auth/local/mfa/verify"

// mfaFailedAttempts is the durable attempt count of the account (the budget
// that ClaimMFAAttempt spends and a correct code clears).
func mfaFailedAttempts(t *testing.T, h *harness, id uuid.UUID) int {
	t.Helper()
	var n int
	var err error
	const q = `SELECT mfa_failed_attempts FROM users WHERE id = $1`
	if h.tx != nil {
		err = h.tx.QueryRowContext(context.Background(), q, id).Scan(&n)
	} else {
		err = h.sqlDB.QueryRowContext(context.Background(), q, id).Scan(&n)
	}
	require.NoError(t, err)
	return n
}

// mfaLastStepSet reports whether the account has a recorded TOTP step.
func mfaLastStepSet(t *testing.T, h *harness, id uuid.UUID) bool {
	t.Helper()
	var step sql.NullInt64
	var err error
	const q = `SELECT totp_last_step FROM users WHERE id = $1`
	if h.tx != nil {
		err = h.tx.QueryRowContext(context.Background(), q, id).Scan(&step)
	} else {
		err = h.sqlDB.QueryRowContext(context.Background(), q, id).Scan(&step)
	}
	require.NoError(t, err)
	return step.Valid
}

// The four states a code is verified in. Each returns a fresh session for the
// staff account in that state; the first and second sessions of a case are
// both built by setup.
func TestMFAVerify_ACodeIsAcceptedOnce(t *testing.T) {
	cases := []struct {
		name      string
		setup     func(t *testing.T, h *harness) *session
		wantFirst int
	}{
		{
			name: "sign-in half session",
			setup: func(t *testing.T, h *harness) *session {
				s, _ := loginAs(t, h, "staff@test.local")
				return s
			},
			wantFirst: http.StatusNoContent,
		},
		{
			name: "S1 restricted session",
			setup: func(t *testing.T, h *harness) *session {
				return restrictedStaffSession(t, h)
			},
			wantFirst: http.StatusNoContent,
		},
		{
			name: "passkey-required role owing a key",
			setup: func(t *testing.T, h *harness) *session {
				requirePasskeysFor(t, h, "staff")
				return restrictedStaffSession(t, h)
			},
			wantFirst: http.StatusOK,
		},
		{
			name: "step-up on a full session",
			setup: func(t *testing.T, h *harness) *session {
				sd := auth.SessionData{UserID: h.staffID, Role: user.RoleStaff, MFAPassed: true}
				return &session{h: h, jar: cookiesFrom(h.sessionCookieFor(t, sd))}
			},
			wantFirst: http.StatusNoContent,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h, cleanup := newHarness(t)
			defer cleanup()
			enrollMFA(t, context.Background(), h.userStore, h.staffID)
			code := totpCodeFor(t, h, h.staffID)

			first := tc.setup(t, h)
			res, body := first.send(t, http.MethodPost, verifyPath, map[string]any{"code": code})
			require.Equal(t, tc.wantFirst, res.StatusCode, "body: %s", body)

			second := tc.setup(t, h)
			res, body = second.send(t, http.MethodPost, verifyPath, map[string]any{"code": code})
			require.Equal(t, http.StatusUnauthorized, res.StatusCode, "body: %s", body)
			require.Contains(t, string(body), "invalid_mfa_code")
			require.Contains(t, string(body), "already been used")
			require.Equal(t, 1, mfaFailedAttempts(t, h, h.staffID), "a refused replay spends one attempt")
		})
	}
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
	enrollMFA(t, ctx, h.userStore, h.staffID)
	s, _ := loginAs(t, h, "staff@test.local")
	res, body := s.send(t, http.MethodPost, verifyPath, map[string]any{"code": totpCodeFor(t, h, h.staffID)})
	require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", body)

	require.NoError(t, h.userSvc.ResetMFA(ctx, h.staffID, nil))
	// The enrolment below would overwrite a stale step, so pin the reset itself.
	require.False(t, mfaLastStepSet(t, h, h.staffID), "a reset forgets the last accepted step")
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

// failAcceptTOTP wraps the real store and fails only the write that records a
// right code's time step: a database outage at the point of acceptance.
type failAcceptTOTP struct{ user.Store }

func (failAcceptTOTP) AcceptTOTPStep(context.Context, uuid.UUID, string, int64) (bool, error) {
	return false, errors.New("connection refused")
}

// A database error from the step write is a fault: 500 internal_error, logged,
// and not answered as a wrong code. The cause stays out of the body.
func TestMFAVerify_AStorageFaultIsA500NotAWrongCode(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	enrollMFA(t, context.Background(), h.userStore, h.staffID)
	code := totpCodeFor(t, h, h.staffID)

	s, _ := loginAs(t, h, "staff@test.local")
	h.srv.SetUsersForTest(user.NewService(failAcceptTOTP{h.userStore}, auth.KeyCeiling))

	res, body := s.send(t, http.MethodPost, verifyPath, map[string]any{"code": code})
	require.Equal(t, http.StatusInternalServerError, res.StatusCode, "body: %s", body)
	require.Contains(t, string(body), "internal_error")
	require.NotContains(t, string(body), "invalid_mfa_code")
	require.NotContains(t, string(body), "connection refused", "the cause is for the log")
}
