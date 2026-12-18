package server_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/pquerna/otp/totp"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// S1 WP2: a session that owes a second step it no longer has (the account
// gained or changed a factor after the session proved nothing) is restricted
// at load. It reaches the screen that ends sessions, and the verify routes
// that let it prove the factor the account has now. Nothing else.

const cleanupCode = "mfa_cleanup_required"

// restrictedStaffSession is a password-only session for the staff account, as
// one signed in before the account had a factor. Written straight into the
// store, the way the old sessions are.
func restrictedStaffSession(t *testing.T, h *harness) *session {
	t.Helper()
	// Restriction applies only while the instance's MFA setting is on (S1, B2).
	require.NoError(t, h.adminSvc.SetBool(context.Background(), admin.KeyMFAEnabled, true))
	sd := auth.SessionData{UserID: h.staffID, Role: user.RoleStaff, MFAPassed: true}
	return &session{h: h, jar: cookiesFrom(h.sessionCookieFor(t, sd))}
}

// refusedAsCleanup asserts the gate's refusal: 403, the stable code, and the
// words the person reads.
func refusedAsCleanup(t *testing.T, res *http.Response, body []byte, what string) {
	t.Helper()
	require.Equal(t, http.StatusForbidden, res.StatusCode, "%s: body: %s", what, body)
	var env struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	require.NoError(t, json.Unmarshal(body, &env), "%s: body: %s", what, body)
	require.Equal(t, cleanupCode, env.Error.Code, "%s: body: %s", what, body)
	require.Equal(t, "This session has not used the account's second step. Verify with it to carry on, or end the sessions that did not use it.", env.Error.Message, what)
}

// meFlag is the mfa_cleanup_required field of GET /me, and whether it is there.
func meFlag(t *testing.T, s *session) (bool, bool) {
	t.Helper()
	res, body := s.send(t, http.MethodGet, "/api/v1/me", nil)
	require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)
	var m map[string]any
	require.NoError(t, json.Unmarshal(body, &m))
	v, ok := m[cleanupCode]
	if !ok {
		return false, false
	}
	b, isBool := v.(bool)
	require.True(t, isBool, "mfa_cleanup_required is not a boolean: %v", v)
	return b, true
}

// wrongCode is a six-digit code that is not the current one for secret.
func wrongCode(t *testing.T, secret string) string {
	t.Helper()
	cur, err := totp.GenerateCode(secret, time.Now())
	require.NoError(t, err)
	if cur == "000000" {
		return "111111"
	}
	return "000000"
}

func TestCleanupGate_RestrictedSessionSeesOnlyTheScreenAndTheVerify(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	s := restrictedStaffSession(t, h)
	enrollMFA(t, context.Background(), h.userStore, h.staffID)

	flag, present := meFlag(t, s)
	require.True(t, present, "GET /me did not say the session is restricted")
	require.True(t, flag)

	res, body := s.send(t, http.MethodGet, "/api/v1/tickets", nil)
	refusedAsCleanup(t, res, body, "GET /tickets")

	// The owner's connected apps are not on the allow-list (S1 WP1).
	res, body = s.send(t, http.MethodGet, "/api/v1/me/connections", nil)
	refusedAsCleanup(t, res, body, "GET /me/connections")

	res, body = s.send(t, http.MethodGet, "/api/v1/site", nil)
	require.Equal(t, http.StatusOK, res.StatusCode, "the site read is on the allow-list: body: %s", body)

	// The factor routes stay closed: a restricted session may not add a factor
	// to escape the restriction.
	res, body = s.send(t, http.MethodPost, "/api/v1/me/mfa/enroll", nil)
	refusedAsCleanup(t, res, body, "POST /me/mfa/enroll")
	res, body = s.send(t, http.MethodPost, "/api/v1/me/mfa/enroll/confirm", map[string]any{"code": "000000"})
	refusedAsCleanup(t, res, body, "POST /me/mfa/enroll/confirm")
	res, body = s.send(t, http.MethodPost, "/api/v1/me/passkeys/register/start", nil)
	refusedAsCleanup(t, res, body, "POST /me/passkeys/register/start")
	res, body = s.send(t, http.MethodPost, "/api/v1/me/passkeys/register/finish?name=x", nil)
	refusedAsCleanup(t, res, body, "POST /me/passkeys/register/finish")
}

func TestCleanupGate_CurrentTOTPEscapesAndAWrongCodeDoesNot(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	enrollMFA(t, context.Background(), h.userStore, h.staffID)
	secret := staffSecret(t, h)
	s := restrictedStaffSession(t, h)

	res, body := s.send(t, http.MethodPost, "/api/v1/auth/local/mfa/verify", map[string]any{"code": wrongCode(t, secret)})
	require.Equal(t, http.StatusUnauthorized, res.StatusCode, "a wrong code was accepted: body: %s", body)

	res, body = s.send(t, http.MethodGet, "/api/v1/tickets", nil)
	refusedAsCleanup(t, res, body, "GET /tickets after a wrong code")
	flag, present := meFlag(t, s)
	require.True(t, present)
	require.True(t, flag, "a wrong code cleared the restriction")

	code, err := totp.GenerateCode(secret, time.Now())
	require.NoError(t, err)
	res, body = s.send(t, http.MethodPost, "/api/v1/auth/local/mfa/verify", map[string]any{"code": code})
	require.Equal(t, http.StatusNoContent, res.StatusCode, "the current code was refused: body: %s", body)

	res, body = s.send(t, http.MethodGet, "/api/v1/tickets", nil)
	require.Equal(t, http.StatusOK, res.StatusCode, "after verifying with the current factor the session still cannot reach tickets: body: %s", body)
	_, present = meFlag(t, s)
	require.False(t, present, "a verified session still carries mfa_cleanup_required")
}

func TestCleanupGate_OldSecretDoesNotEscape(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	enrollMFA(t, ctx, h.userStore, h.staffID)
	oldSecret := staffSecret(t, h)
	require.NoError(t, h.userSvc.ResetMFA(ctx, h.staffID, nil))
	enrollMFA(t, ctx, h.userStore, h.staffID)
	newSecret := staffSecret(t, h)
	require.NotEqual(t, oldSecret, newSecret)

	s := restrictedStaffSession(t, h)
	oldCode, err := totp.GenerateCode(oldSecret, time.Now())
	require.NoError(t, err)
	res, body := s.send(t, http.MethodPost, "/api/v1/auth/local/mfa/verify", map[string]any{"code": oldCode})
	require.NotEqual(t, http.StatusNoContent, res.StatusCode, "the replaced secret still verified: body: %s", body)
	res, body = s.send(t, http.MethodGet, "/api/v1/tickets", nil)
	refusedAsCleanup(t, res, body, "GET /tickets after the old code")

	newCode, err := totp.GenerateCode(newSecret, time.Now())
	require.NoError(t, err)
	res, body = s.send(t, http.MethodPost, "/api/v1/auth/local/mfa/verify", map[string]any{"code": newCode})
	require.Equal(t, http.StatusNoContent, res.StatusCode, "the current secret was refused: body: %s", body)
	res, body = s.send(t, http.MethodGet, "/api/v1/tickets", nil)
	require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)
}

// The MCP chain has the same gate: a restricted session is refused there too.
func TestCleanupGate_MCPChainRefusesARestrictedSession(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	enrollMFA(t, context.Background(), h.userStore, h.staffID)
	s := restrictedStaffSession(t, h)

	probe := h.srv.ProtectMCP(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	req := httptest.NewRequest(http.MethodPost, "/mcp", nil)
	for _, c := range s.jar {
		req.AddCookie(c)
	}
	rr := httptest.NewRecorder()
	probe.ServeHTTP(rr, req)
	refusedAsCleanup(t, rr.Result(), rr.Body.Bytes(), "POST /mcp")
}

// Sessions the gate must not touch: a single sign-in-time SSO session, a
// pending sign-in, and a session that proved the factor the account has.
func TestCleanupGate_LeavesOtherSessionsAlone(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	enrollMFA(t, context.Background(), h.userStore, h.staffID)
	fp := auth.TOTPFingerprint(staffSecret(t, h))

	cases := []struct {
		name string
		sd   auth.SessionData
		want int
	}{
		{"SSO sign-in", auth.SessionData{UserID: h.staffID, Role: user.RoleStaff, MFAPassed: true, ProvedWith: "sso"}, http.StatusOK},
		{"verified with the current factor", auth.SessionData{UserID: h.staffID, Role: user.RoleStaff, MFAPassed: true, FactorVerified: true, ProvedWith: "totp:" + fp}, http.StatusOK},
		{"pending sign-in", auth.SessionData{UserID: h.staffID, Role: user.RoleStaff, PendingUntil: time.Now().Add(time.Hour)}, http.StatusForbidden},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := &session{h: h, jar: cookiesFrom(h.sessionCookieFor(t, tc.sd))}
			res, body := s.send(t, http.MethodGet, "/api/v1/tickets", nil)
			require.Equal(t, tc.want, res.StatusCode, "body: %s", body)
			if tc.want == http.StatusForbidden {
				require.Contains(t, string(body), "mfa_required", "a pending sign-in must keep its own refusal")
			}
			if tc.want == http.StatusOK {
				_, present := meFlag(t, s)
				require.False(t, present, "the session is flagged mfa_cleanup_required")
			}
		})
	}
}
