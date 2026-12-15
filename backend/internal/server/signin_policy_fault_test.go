package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/adminstore"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// captureLog collects the default logger's text output for the rest of the
// test (the package's own helper of the same name is in the other test package).
func captureLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })
	return &buf
}

// failRead makes the admin service's read of one setting fail for the rest of
// the test, as a database fault on that row would. The harness puts the real
// service back when the test ends.
func failRead(t *testing.T, h *harness, key string) {
	t.Helper()
	h.srv.SetAdminServiceForTest(admin.NewService(failOneSettingStore{Store: adminstore.New(h.q), key: key}))
	t.Cleanup(func() { h.srv.SetAdminServiceForTest(h.adminSvc) })
}

// requireNoSignIn asserts the response hands out no session that signs anyone
// in: every cookie it set is refused by /me.
func requireNoSignIn(t *testing.T, h *harness, res *http.Response) {
	t.Helper()
	h.srv.SetAdminServiceForTest(h.adminSvc)
	for _, c := range res.Cookies() {
		me := h.rawGet(t, "/api/v1/me", []*http.Cookie{c})
		me.Body.Close()
		require.NotEqual(t, http.StatusOK, me.StatusCode, "a cookie the refusal set signs someone in: %s", c.Name)
	}
}

// requireUnreadableRefusal is the shape of every refused sign-in whose policy
// read fails: the documented 500, nothing in the body that the store said, and
// an ERROR log line naming the setting.
func requireUnreadableRefusal(t *testing.T, h *harness, res *http.Response, logs *bytes.Buffer, key string) {
	t.Helper()
	body, err := io.ReadAll(res.Body)
	require.NoError(t, err)
	res.Body.Close()
	require.Equal(t, http.StatusInternalServerError, res.StatusCode, "body: %s", body)
	require.Equal(t, "internal_error", errorCodeOfBody(t, body))
	require.NotContains(t, string(body), "10.0.0.5", "the store's text must not reach the client")
	require.Contains(t, logs.String(), "level=ERROR", "the refusal is logged")
	require.Contains(t, logs.String(), key, "the log names the setting")
	requireNoSignIn(t, h, res)
}

// errorCodeOfBody reads the code from the standard error envelope.
func errorCodeOfBody(t *testing.T, body []byte) string {
	t.Helper()
	var e struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	require.NoError(t, json.Unmarshal(body, &e), "body: %s", body)
	return e.Error.Code
}

// A password sign-in whose policy cannot be read is refused: 500, no session,
// logged. Each row first shows that the policy bites when it is readable.
func TestSignIn_AnUnreadablePolicyRefusesThePasswordSignIn(t *testing.T) {
	staffSignIn := func(h *harness) *http.Response {
		return h.doUnauth(t, http.MethodPost, "/api/v1/auth/local/login",
			map[string]any{"email": "staff@test.local", "password": "password"})
	}
	cases := []struct {
		name    string
		arrange func(t *testing.T, h *harness)
		// healthy is the answer while the setting is readable: 401 for a
		// SAML-only account, or 200 with an enrolment owed.
		healthyStatus int
		healthyEnrol  bool
		key           string
	}{
		{
			name: "saml_enabled",
			arrange: func(t *testing.T, h *harness) {
				require.NoError(t, h.adminSvc.SetBool(context.Background(), admin.KeySAMLEnabled, true))
			},
			healthyStatus: http.StatusUnauthorized, key: admin.KeySAMLEnabled,
		},
		{
			name:          "mfa_enabled",
			arrange:       func(t *testing.T, h *harness) { requireMFAFor(t, h, "staff") },
			healthyStatus: http.StatusOK, healthyEnrol: true, key: admin.KeyMFAEnabled,
		},
		{
			name:          "mfa_enforced_roles",
			arrange:       func(t *testing.T, h *harness) { requireMFAFor(t, h, "staff") },
			healthyStatus: http.StatusOK, healthyEnrol: true, key: admin.KeyMFAEnforcedRoles,
		},
		{
			name:          "passkey_required_roles",
			arrange:       func(t *testing.T, h *harness) { requirePasskeysFor(t, h, "staff") },
			healthyStatus: http.StatusOK, healthyEnrol: true, key: admin.KeyPasskeyRequiredRoles,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h, cleanup := newHarness(t)
			defer cleanup()
			tc.arrange(t, h)

			healthy := staffSignIn(h)
			body, err := io.ReadAll(healthy.Body)
			require.NoError(t, err)
			healthy.Body.Close()
			require.Equal(t, tc.healthyStatus, healthy.StatusCode, "the policy must bite while readable: %s", body)
			if tc.healthyEnrol {
				var ans loginAnswer
				require.NoError(t, json.Unmarshal(body, &ans))
				require.True(t, ans.MFAEnrollmentNeeded || ans.PasskeyEnrollmentNeeded, "body: %s", body)
			}

			logs := captureLog(t)
			failRead(t, h, tc.key)
			requireUnreadableRefusal(t, h, staffSignIn(h), logs, tc.key)
		})
	}
}

// requireMFAFor turns MFA on, enforced for role.
func requireMFAFor(t *testing.T, h *harness, role string) {
	t.Helper()
	ctx := context.Background()
	require.NoError(t, h.adminSvc.SetBool(ctx, admin.KeyMFAEnabled, true))
	raw, err := json.Marshal([]string{role})
	require.NoError(t, err)
	require.NoError(t, h.adminSvc.SetRaw(ctx, admin.KeyMFAEnforcedRoles, raw))
}

// An SSO sign-in whose passkey policy cannot be read is refused. OIDC and SAML
// send the browser to the login page with internal_error.
func TestSSO_AnUnreadablePasskeyPolicyRefusesTheSignIn(t *testing.T) {
	t.Run("OIDC", func(t *testing.T) {
		oh, cleanup := newOIDCHarness(t)
		defer cleanup()
		requirePasskeysFor(t, oh.harness, "user")

		ok := oh.login(t, fakeOIDCClaims{Subject: "pk-ok", Email: "pk-ok@test.local", EmailVerified: true, Name: "Pk"})
		ok.Body.Close()
		require.NotContains(t, ok.Header.Get("Location"), "error=", "the policy readable: the sign-in goes on")

		logs := captureLog(t)
		failRead(t, oh.harness, admin.KeyPasskeyRequiredRoles)
		resp := oh.login(t, fakeOIDCClaims{Subject: "pk-bad", Email: "pk-bad@test.local", EmailVerified: true, Name: "Pk"})
		resp.Body.Close()
		require.Contains(t, resp.Header.Get("Location"), "/login?error=internal_error")
		require.Contains(t, logs.String(), admin.KeyPasskeyRequiredRoles)
		requireNoSignIn(t, oh.harness, resp)
	})

	t.Run("SAML", func(t *testing.T) {
		h, cleanup := newHarness(t)
		defer cleanup()
		ctx := context.Background()
		idp := newFakeIdP(t, h.cfgBaseURL()+"/api/v1/auth/saml/acs")
		require.NoError(t, h.adminSvc.SetSAMLConfig(ctx, idp.srv.URL, validSAMLCert, validSAMLKey))
		h.srv.InitSAML(ctx)
		requirePasskeysFor(t, h, "user")

		// The sign-in is the completion step, as samlSignIn follows the ACS.
		complete := func() *http.Response {
			form, tracking := samlLoginStart(t, h, idp)
			acs := acsPost(t, h, form, tracking)
			acs.Body.Close()
			require.Equal(t, http.StatusFound, acs.StatusCode)
			var token *http.Cookie
			for _, c := range acs.Cookies() {
				if c.Name == "token" && c.Value != "" {
					token = c
				}
			}
			require.NotNil(t, token)
			return h.rawGet(t, "/api/v1/auth/saml/complete", []*http.Cookie{token})
		}
		healthy := complete()
		healthy.Body.Close()
		require.Equal(t, http.StatusSeeOther, healthy.StatusCode, "the policy readable: the sign-in goes on")
		require.NotContains(t, healthy.Header.Get("Location"), "error=")

		logs := captureLog(t)
		failRead(t, h, admin.KeyPasskeyRequiredRoles)
		resp := complete()
		resp.Body.Close()
		require.Equal(t, http.StatusSeeOther, resp.StatusCode)
		require.Equal(t, "/login?error=internal_error", resp.Header.Get("Location"))
		require.Contains(t, logs.String(), admin.KeyPasskeyRequiredRoles)
		requireNoSignIn(t, h, resp)
	})
}

// The OIDC "Require SAML" check reads the SAML switch before anything is
// provisioned: an unreadable switch sends the browser to internal_error and
// creates no account for a new subject.
func TestOIDC_AnUnreadableSAMLSwitchRefusesTheSignIn(t *testing.T) {
	oh, cleanup := newOIDCHarness(t)
	defer cleanup()
	failRead(t, oh.harness, admin.KeySAMLEnabled)

	resp := oh.login(t, fakeOIDCClaims{Subject: "saml-switch", Email: "switch@test.local", EmailVerified: true, Name: "Switch"})
	resp.Body.Close()
	require.Contains(t, resp.Header.Get("Location"), "/login?error=internal_error")
	_, exists := findUser(t, oh.harness, "switch@test.local")
	require.False(t, exists, "no account is created for a refused sign-in")
	requireNoSignIn(t, oh.harness, resp)
}

// Signup verification reads the requirements for a new (user) account before
// it spends the link: an unreadable policy is a 500, and the same link still
// works once the store is back.
func TestVerifyEmail_AnUnreadablePolicyIs500AndKeepsTheLink(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	h.openSignup(t)
	h.signupFor(t, "eve@signup.test")
	link := h.verifyMail.latest(t)
	form := map[string]any{"token": link, "display_name": "Eve", "password": "a-long-enough-one"}

	logs := captureLog(t)
	// mfa_enabled is read first: a lists-only fault would not be read while MFA is off.
	failRead(t, h, admin.KeyMFAEnabled)
	res := h.doUnauth(t, http.MethodPost, "/api/v1/auth/verify-email", form)
	requireUnreadableRefusal(t, h, res, logs, admin.KeyMFAEnabled)

	h.srv.SetAdminServiceForTest(h.adminSvc)
	again := h.doUnauth(t, http.MethodPost, "/api/v1/auth/verify-email", form)
	again.Body.Close()
	require.Less(t, again.StatusCode, 300, "the link was not spent by the refusal")
}

// Removing your own passkey reads the policy before it removes anything: an
// unreadable policy is a 500 and the passkey is still there.
func TestRemoveOwnPasskey_AnUnreadablePolicyIs500AndKeepsThePasskey(t *testing.T) {
	h, s, id := enrolNowHarness(t)
	before := passkeysOnAccount(t, h)
	require.Equal(t, int64(1), before)
	unknown, unknownBody := s.send(t, http.MethodDelete, "/api/v1/me/passkeys/"+uuid.New().String(), nil)
	require.Equal(t, http.StatusNotFound, unknown.StatusCode, "the policy readable: an unknown passkey is a 404: %s", unknownBody)

	logs := captureLog(t)
	failRead(t, h, admin.KeyMFAEnforcedRoles)
	res, body := s.send(t, http.MethodDelete, "/api/v1/me/passkeys/"+id.String(), nil)
	require.Equal(t, http.StatusInternalServerError, res.StatusCode, "body: %s", body)
	require.Equal(t, "internal_error", errorCodeOfBody(t, body))
	require.Contains(t, logs.String(), admin.KeyMFAEnforcedRoles)
	require.Equal(t, before, passkeysOnAccount(t, h), "the passkey is still on the account")
}

// The re-authentication step reads whether a password is allowed. When the
// read fails it is a 500, and the session is not re-minted (ProvedAt is not
// rewritten).
func TestReauth_AnUnreadableSAMLSwitchIs500(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	s, _ := loginAs(t, h, "staff@test.local")
	healthy, healthyBody := s.send(t, http.MethodPost, "/api/v1/me/reauth", map[string]any{"password": "password"})
	require.Equal(t, http.StatusNoContent, healthy.StatusCode, "the policy readable: re-authentication works: %s", healthyBody)

	logs := captureLog(t)
	failRead(t, h, admin.KeySAMLEnabled)
	res, body := s.send(t, http.MethodPost, "/api/v1/me/reauth", map[string]any{"password": "password"})
	require.Equal(t, http.StatusInternalServerError, res.StatusCode, "body: %s", body)
	require.Equal(t, "internal_error", errorCodeOfBody(t, body))
	require.Contains(t, logs.String(), admin.KeySAMLEnabled)
	for _, c := range res.Cookies() {
		require.NotEqual(t, auth.SessionName, c.Name, "a refused re-authentication writes no session")
	}
}

// The TOTP cleanup step (a restricted session) refuses to check a code while
// the passkey policy cannot be read: a 500, not a code answer.
func TestMFAVerify_CleanupWithAnUnreadablePasskeyPolicyIs500(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	s := restrictedStaffSession(t, h)
	enrollMFA(t, context.Background(), h.userStore, h.staffID)
	_, secret := h.staffTOTP(t)

	healthy, healthyBody := s.send(t, http.MethodPost, "/api/v1/auth/local/mfa/verify", map[string]any{"code": wrongCode(t, secret)})
	require.Equal(t, http.StatusUnauthorized, healthy.StatusCode, "the policy readable: a wrong code is a code answer: %s", healthyBody)

	logs := captureLog(t)
	failRead(t, h, admin.KeyPasskeyRequiredRoles)
	res, body := s.send(t, http.MethodPost, "/api/v1/auth/local/mfa/verify", map[string]any{"code": wrongCode(t, secret)})
	require.Equal(t, http.StatusInternalServerError, res.StatusCode, "body: %s", body)
	require.Equal(t, "internal_error", errorCodeOfBody(t, body))
	require.Contains(t, logs.String(), admin.KeyPasskeyRequiredRoles)
}

// A password change whose SAML switch cannot be read is 500 and changes
// nothing. The read decides whether the change is a fresh proof, so a read that
// fails must not be taken as "SAML off": that stamped a proof for an account
// sign-in would refuse a password. Read before the current password is checked,
// the fault also writes no hash and ends no session.
func TestChangePassword_AnUnreadableSAMLSwitchIs500AndChangesNothing(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	s, stale := h.staleSessionFor(t, auth.SessionData{UserID: h.staffID, Role: user.RoleStaff, MFAPassed: true})
	change := map[string]any{"current_password": "password", "new_password": "a-better-password-1", "disconnect_apps": true}
	before, err := h.userStore.GetByID(ctx, h.staffID)
	require.NoError(t, err)

	logs := captureLog(t)
	failRead(t, h, admin.KeySAMLEnabled)
	res, body := s.send(t, http.MethodPatch, "/api/v1/me/password", change)
	require.Equal(t, http.StatusInternalServerError, res.StatusCode, "body: %s", body)
	require.Equal(t, "internal_error", errorCodeOfBody(t, body))
	require.NotContains(t, string(body), "10.0.0.5", "the store's text must not reach the client")
	require.Contains(t, logs.String(), "level=ERROR")
	require.Contains(t, logs.String(), admin.KeySAMLEnabled)
	for _, c := range res.Cookies() {
		require.NotEqual(t, auth.SessionName, c.Name, "a refused change writes no session")
	}

	h.srv.SetAdminServiceForTest(h.adminSvc)
	require.True(t, sessionFrom(t, h, s.jar).ProvedAt.Equal(stale), "no proof is stamped")
	me, meBody := s.send(t, http.MethodGet, "/api/v1/me", nil)
	require.Equal(t, http.StatusOK, me.StatusCode, "the change ended no session: %s", meBody)
	after, err := h.userStore.GetByID(ctx, h.staffID)
	require.NoError(t, err)
	require.Equal(t, before.PasswordHash, after.PasswordHash, "the password is unchanged")

	// Positive control: the same request, with the setting readable, succeeds
	// and stamps a proof, so the 500 came from the read.
	res, body = s.send(t, http.MethodPatch, "/api/v1/me/password", change)
	require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", body)
	requireJustNow(t, sessionFrom(t, h, s.jar).ProvedAt, "a healthy change stamps the proof")
}
