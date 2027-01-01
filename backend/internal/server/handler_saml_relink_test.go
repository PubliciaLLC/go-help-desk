package server_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/server"
	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

// SAML, step 2 (DESIGN: First sign-in provisioning and account matching): a new
// NameID that arrives with the address of a SAML-bound administrator who has a
// help desk password is parked in the browser's pre-login session, and linked
// only when that browser has then signed in locally as that administrator.
//
// The harness's administrator is the account. Its SAML subject is set to
// relinkOldSubject by SQL; the fake identity provider's NameID is "sso-"+email,
// so every sign-in here arrives under a NameID the account does not know.

const (
	relinkOldSubject = "old-subject"
	relinkAdminMail  = "admin@test.local"
	relinkNewSubject = "sso-" + relinkAdminMail
	relinkPath       = "/api/v1/auth/saml/relink"
)

type relinkEnv struct {
	h   *harness
	idp *fakeIdP
}

func newRelinkEnvOn(t *testing.T, h *harness) *relinkEnv {
	t.Helper()
	idp := samlIdPFor(t, h)
	setSAMLSubject(t, h, h.adminID, relinkOldSubject)
	return &relinkEnv{h: h, idp: idp}
}

func newRelinkEnv(t *testing.T) (*relinkEnv, func()) {
	t.Helper()
	h, cleanup := newHarness(t)
	return newRelinkEnvOn(t, h), cleanup
}

func setSAMLSubject(t *testing.T, h *harness, id uuid.UUID, subject string) {
	t.Helper()
	_, err := h.tx.ExecContext(context.Background(), `UPDATE users SET saml_provider = $3, saml_subject = $2 WHERE id = $1`, id, subject, orTestIDP(h.srv.SSOProvidersForTest().SAML))
	require.NoError(t, err)
}

func samlSubjectOf(t *testing.T, h *harness, id uuid.UUID) string {
	t.Helper()
	u, err := h.userSvc.GetByIDAdmin(context.Background(), id)
	require.NoError(t, err)
	return u.SAMLSubject
}

// prompt runs a SAML sign-in as the administrator from a browser holding
// cookies, and returns the hand-over's answer.
func (e *relinkEnv) prompt(t *testing.T, held []*http.Cookie) *http.Response {
	t.Helper()
	res := samlCompleteWith(t, e.h, e.idp, relinkAdminMail, nil, held)
	require.Equal(t, http.StatusSeeOther, res.StatusCode)
	require.Equal(t, "/login?sso_step=saml_relink", res.Header.Get("Location"))
	return res
}

// prompted is the browser the administrator's SAML sign-in leaves behind.
func (e *relinkEnv) prompted(t *testing.T) *session {
	t.Helper()
	return &session{h: e.h, jar: appCookies(e.prompt(t, nil))}
}

func (e *relinkEnv) login(t *testing.T, s *session) loginAnswer {
	t.Helper()
	res, body := s.send(t, http.MethodPost, "/api/v1/auth/local/login",
		map[string]any{"email": relinkAdminMail, "password": "password"})
	require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)
	var out loginAnswer
	require.NoError(t, json.Unmarshal(body, &out))
	return out
}

// codeOrEmpty is the envelope's error code, "" for a body that has none (a 204).
func codeOrEmpty(t *testing.T, body []byte) string {
	t.Helper()
	if len(body) == 0 {
		return ""
	}
	return errorCodeOf(t, body)
}

func confirmRelink(t *testing.T, s *session) (int, string) {
	t.Helper()
	res, body := s.send(t, http.MethodPost, relinkPath, nil)
	return res.StatusCode, codeOrEmpty(t, body)
}

// pendingRelink is the parked relink in the session behind jar, "" when there is
// none (or no session).
func pendingRelink(t *testing.T, h *harness, jar []*http.Cookie) (string, bool) {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	for _, c := range jar {
		req.AddCookie(c)
	}
	sess, err := h.sessions.Get(req, auth.SessionName)
	require.NoError(t, err)
	if sess.IsNew {
		return "", false
	}
	v, _ := sess.Values[server.SAMLRelinkKeyForTest].(string)
	return v, v != ""
}

// plantRelink replaces the parked relink in s's session with p.
func plantRelink(t *testing.T, s *session, p user.PendingSAMLRelink) {
	t.Helper()
	raw, err := json.Marshal(p)
	require.NoError(t, err)
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	for _, c := range s.jar {
		req.AddCookie(c)
	}
	sess, err := s.h.sessions.Get(req, auth.SessionName)
	require.NoError(t, err)
	require.False(t, sess.IsNew, "a session to plant it in")
	sess.Values[server.SAMLRelinkKeyForTest] = string(raw)
	require.NoError(t, s.h.sessions.Save(req, httptest.NewRecorder(), sess))
}

func (e *relinkEnv) entries(t *testing.T, id uuid.UUID, action string) []audit.Entry {
	t.Helper()
	e.h.srv.WaitBackgroundForTest()
	got, err := e.h.auditStore.ListByEntityActions(context.Background(), "user", id,
		audit.ActionFilter{Only: []string{action}}, 50, 0)
	require.NoError(t, err)
	return got
}

// adminSignInWithKey is signInWithKey for the administrator's key.
func adminSignInWithKey(t *testing.T, h *harness, s *session, key *testutil.SoftKey, counter uint32) (*http.Response, []byte) {
	t.Helper()
	res, body := s.send(t, http.MethodPost, "/api/v1/auth/local/passkey/start", nil)
	require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)
	var opts struct {
		PublicKey struct {
			Challenge string `json:"challenge"`
		} `json:"publicKey"`
	}
	require.NoError(t, json.Unmarshal(body, &opts))
	handle := [16]byte(h.adminID)
	res, body = s.send(t, http.MethodPost, "/api/v1/auth/local/passkey/finish",
		json.RawMessage(key.Assert(t, opts.PublicKey.Challenge, handle[:], counter)))
	h.srv.WaitBackgroundForTest()
	return res, body
}

// ── the prompt ───────────────────────────────────────────────────────────────

func TestSAMLComplete_AdminWithPasswordIsPromptedNotSignedIn(t *testing.T) {
	e, cleanup := newRelinkEnv(t)
	defer cleanup()
	h := e.h
	before, err := h.userSvc.GetByIDAdmin(context.Background(), h.adminID)
	require.NoError(t, err)

	// The browser already holds somebody's session: it is replaced, as a
	// successful SAML sign-in replaces it.
	held := staffPasswordLogin(t, h)
	requireSignedIn(t, held)

	res := e.prompt(t, held.jar)
	cookies := appCookies(res)
	require.NotEmpty(t, cookies)
	require.Equal(t, http.StatusUnauthorized, meStatus(t, h, cookies), "nobody is signed in")
	require.Equal(t, http.StatusUnauthorized, meStatus(t, h, held.jar), "the session the browser held is gone")

	// The row is pre-login and carries the parked identity.
	require.Equal(t, uuid.Nil, sessionFrom(t, h, cookies).UserID)
	raw, ok := pendingRelink(t, h, cookies)
	require.True(t, ok)
	var p user.PendingSAMLRelink
	require.NoError(t, json.Unmarshal([]byte(raw), &p))
	require.Equal(t, h.adminID, p.UserID)
	require.Equal(t, relinkOldSubject, p.OldSubject)
	require.Equal(t, relinkNewSubject, p.NewSubject)
	require.WithinDuration(t, time.Now().Add(auth.SAMLRelinkWindow), p.Until, time.Minute)

	// Nothing was written to the account, and the prompt is the one entry.
	require.Equal(t, relinkOldSubject, samlSubjectOf(t, h, h.adminID))
	after, err := h.userSvc.GetByIDAdmin(context.Background(), h.adminID)
	require.NoError(t, err)
	require.Equal(t, before.DisplayName, after.DisplayName, "the IdP's name is not written")
	require.True(t, before.UpdatedAt.Equal(after.UpdatedAt), "the row is untouched")
	require.Empty(t, e.entries(t, h.adminID, "saml_relinked"))
	prompted := e.entries(t, h.adminID, "saml_relink_prompted")
	require.Len(t, prompted, 1)
	require.Nil(t, prompted[0].ActorID)

	// Each prompt writes its own entry.
	e.prompt(t, nil)
	require.Len(t, e.entries(t, h.adminID, "saml_relink_prompted"), 2)
}

// ── the confirmation ─────────────────────────────────────────────────────────

func TestSAMLRelink_PasswordOnlyAdmin(t *testing.T) {
	e, cleanup := newRelinkEnv(t)
	defer cleanup()
	h := e.h

	s := e.prompted(t)
	require.Equal(t, loginAnswer{}, e.login(t, s), "nothing else is owed")
	code, _ := confirmRelink(t, s)
	require.Equal(t, http.StatusNoContent, code)
	require.Equal(t, relinkNewSubject, samlSubjectOf(t, h, h.adminID))

	linked := e.entries(t, h.adminID, "saml_relinked")
	require.Len(t, linked, 1)
	require.Equal(t, map[string]any{"saml_subject_changed": true, "local_proof": true}, linked[0].After)
	require.NotNil(t, linked[0].ActorID)
	require.Equal(t, h.adminID, *linked[0].ActorID)

	// The session carries on as the ordinary local session it is.
	requireSignedIn(t, s)

	// And the new NameID signs straight in.
	res := samlComplete(t, h, e.idp, relinkAdminMail, nil)
	require.Equal(t, "/", res.Header.Get("Location"))

	// The prompt was single use.
	code, errCode := confirmRelink(t, s)
	require.Equal(t, http.StatusConflict, code)
	require.Equal(t, "saml_relink_not_pending", errCode)
}

func TestSAMLRelink_TOTPAdminMustVerifyFirst(t *testing.T) {
	e, cleanup := newRelinkEnv(t)
	defer cleanup()
	h := e.h
	enrollMFA(t, context.Background(), h.userStore, h.adminID)

	s := e.prompted(t)
	require.Equal(t, loginAnswer{MFANeeded: true}, e.login(t, s))

	code, errCode := confirmRelink(t, s)
	require.Equal(t, http.StatusForbidden, code)
	require.Equal(t, "mfa_required", errCode)
	_, ok := pendingRelink(t, h, s.jar)
	require.True(t, ok, "a refusal for a step still owed does not spend the prompt")
	require.Equal(t, relinkOldSubject, samlSubjectOf(t, h, h.adminID))

	res, body := s.send(t, http.MethodPost, "/api/v1/auth/local/mfa/verify",
		map[string]any{"code": totpCodeFor(t, h, h.adminID)})
	require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", body)
	code, _ = confirmRelink(t, s)
	require.Equal(t, http.StatusNoContent, code)
	require.Equal(t, relinkNewSubject, samlSubjectOf(t, h, h.adminID))
}

func TestSAMLRelink_PasskeyRequiredAdminMustUseKey(t *testing.T) {
	t.Run("a registered key", func(t *testing.T) {
		e, cleanup := newRelinkEnv(t)
		defer cleanup()
		h := e.h
		key := addKey(t, h, h.adminID)
		requirePasskeysFor(t, h, "admin")

		s := e.prompted(t)
		require.Equal(t, loginAnswer{PasskeyNeeded: true}, e.login(t, s))
		code, errCode := confirmRelink(t, s)
		require.Equal(t, http.StatusForbidden, code)
		require.Equal(t, "mfa_required", errCode)

		res, body := adminSignInWithKey(t, h, s, key, 1)
		require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", body)
		keepLastCookies(s)
		code, _ = confirmRelink(t, s)
		require.Equal(t, http.StatusNoContent, code)
		require.Equal(t, relinkNewSubject, samlSubjectOf(t, h, h.adminID))
	})

	t.Run("an authenticator code alone does not pass", func(t *testing.T) {
		e, cleanup := newRelinkEnv(t)
		defer cleanup()
		h := e.h
		enrollMFA(t, context.Background(), h.userStore, h.adminID)
		requirePasskeysFor(t, h, "admin")

		s := e.prompted(t)
		require.Equal(t, loginAnswer{MFANeeded: true, PasskeyEnrollmentNeeded: true}, e.login(t, s))
		res, body := s.send(t, http.MethodPost, "/api/v1/auth/local/mfa/verify",
			map[string]any{"code": totpCodeFor(t, h, h.adminID)})
		require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", body)

		code, errCode := confirmRelink(t, s)
		require.Equal(t, http.StatusForbidden, code)
		require.Equal(t, "mfa_required", errCode)
		require.Equal(t, relinkOldSubject, samlSubjectOf(t, h, h.adminID))
	})
}

// ── brute force through this path is brute force on the sign-in page ─────────

func TestSAMLRelink_GuessesShareTheSignInBudget(t *testing.T) {
	h, cleanup := newHarnessWithRateLimit(t, 3)
	defer cleanup()
	e := newRelinkEnvOn(t, h)

	s := e.prompted(t)
	var codes []int
	for range 4 {
		res, _ := s.send(t, http.MethodPost, "/api/v1/auth/local/login",
			map[string]any{"email": relinkAdminMail, "password": "wrong"})
		codes = append(codes, res.StatusCode)
		// The guess that spends the budget writes its audit entry in the
		// background, on the one transaction this harness has. Wait for it, or
		// the next request can collide with it and answer 500.
		h.srv.WaitBackgroundForTest()
	}
	require.Equal(t, []int{401, 401, 401, 429}, codes)

	// A browser that never saw the prompt meets the same spent budget.
	fresh := &session{h: h}
	res, _ := fresh.send(t, http.MethodPost, "/api/v1/auth/local/login",
		map[string]any{"email": relinkAdminMail, "password": "wrong"})
	require.Equal(t, http.StatusTooManyRequests, res.StatusCode)

	require.Len(t, e.entries(t, h.adminID, "login_throttled"), 1, "the one entry the sign-in page writes")
}

func TestSAMLRelink_WrongCodesSpendTheSharedMFABudget(t *testing.T) {
	e, cleanup := newRelinkEnv(t)
	defer cleanup()
	h := e.h
	enrollMFA(t, context.Background(), h.userStore, h.adminID)

	s := e.prompted(t)
	require.Equal(t, loginAnswer{MFANeeded: true}, e.login(t, s))
	for i := range 5 { // user.MFAMaxFailedAttempts
		res, _ := s.send(t, http.MethodPost, "/api/v1/auth/local/mfa/verify", map[string]any{"code": "00000" + string(rune('0'+i))})
		require.Equal(t, http.StatusUnauthorized, res.StatusCode, "guess %d", i+1)
	}

	// The ordinary sign-in sees the account locked.
	plain, _ := loginAs(t, h, relinkAdminMail)
	res, _ := plain.send(t, http.MethodPost, "/api/v1/auth/local/mfa/verify",
		map[string]any{"code": totpCodeFor(t, h, h.adminID)})
	require.Equal(t, http.StatusTooManyRequests, res.StatusCode)
	require.Equal(t, relinkOldSubject, samlSubjectOf(t, h, h.adminID))
}

// ── what the confirmation refuses ────────────────────────────────────────────

func TestSAMLRelink_WrongAccount(t *testing.T) {
	e, cleanup := newRelinkEnv(t)
	defer cleanup()
	h := e.h

	s := e.prompted(t)
	res, body := s.send(t, http.MethodPost, "/api/v1/auth/local/login",
		map[string]any{"email": "staff@test.local", "password": "password"})
	require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)

	code, errCode := confirmRelink(t, s)
	require.Equal(t, http.StatusForbidden, code)
	require.Equal(t, "saml_relink_wrong_account", errCode)
	require.Equal(t, relinkOldSubject, samlSubjectOf(t, h, h.adminID))
	require.Empty(t, samlSubjectOf(t, h, h.staffID))

	code, errCode = confirmRelink(t, s)
	require.Equal(t, http.StatusConflict, code, "spent whatever the outcome")
	require.Equal(t, "saml_relink_not_pending", errCode)
}

func TestSAMLRelink_Expired(t *testing.T) {
	e, cleanup := newRelinkEnv(t)
	defer cleanup()
	h := e.h

	s := e.prompted(t)
	plantRelink(t, s, user.PendingSAMLRelink{
		UserID: h.adminID, Provider: h.srv.SSOProvidersForTest().SAML, OldSubject: relinkOldSubject, NewSubject: relinkNewSubject,
		Until: time.Now().Add(-time.Second),
	})
	e.login(t, s)
	code, errCode := confirmRelink(t, s)
	require.Equal(t, http.StatusConflict, code)
	require.Equal(t, "saml_relink_not_pending", errCode)
	require.Equal(t, relinkOldSubject, samlSubjectOf(t, h, h.adminID))
}

func TestSAMLRelink_AccountChangedMeanwhile(t *testing.T) {
	e, cleanup := newRelinkEnv(t)
	defer cleanup()
	h := e.h

	s := e.prompted(t)
	e.login(t, s)
	setSAMLSubject(t, h, h.adminID, "another-subject") // cleared and re-bound elsewhere
	code, errCode := confirmRelink(t, s)
	require.Equal(t, http.StatusConflict, code)
	require.Equal(t, "saml_relink_not_pending", errCode)
	require.Equal(t, "another-subject", samlSubjectOf(t, h, h.adminID))
}

// A session an identity provider signed in is not a local proof, whatever is
// parked in it.
func TestSAMLRelink_SSOSessionIsNotAProof(t *testing.T) {
	e, cleanup := newRelinkEnv(t)
	defer cleanup()
	h := e.h

	res := samlComplete(t, h, e.idp, "sso-only@test.local", nil)
	require.Equal(t, "/", res.Header.Get("Location"))
	s := &session{h: h, jar: appCookies(res)}
	who, ok := findUser(t, h, "sso-only@test.local")
	require.True(t, ok)
	plantRelink(t, s, user.PendingSAMLRelink{
		UserID: who.ID, Provider: who.SAMLProvider, OldSubject: who.SAMLSubject, NewSubject: "planted-subject",
		Until: time.Now().Add(time.Minute),
	})

	code, errCode := confirmRelink(t, s)
	require.Equal(t, http.StatusForbidden, code)
	require.Equal(t, "saml_relink_needs_password", errCode)
	require.Equal(t, who.SAMLSubject, samlSubjectOf(t, h, who.ID))
	_, ok = pendingRelink(t, h, s.jar)
	require.False(t, ok, "spent whatever the outcome")
}

// A parked value does not survive any single sign-on sign-in in the same
// browser. If it did, an account that also holds an OIDC subject could finish
// the relink with a passkey step an OIDC sign-in owed, which rewrites
// ProvedWith to "passkey:..." and so would pass as a local proof, without the
// password ever being typed.
func TestSAMLRelink_OIDCSignInThenPasskeyIsNotAProof(t *testing.T) {
	e, cleanup := newRelinkEnv(t)
	defer cleanup()
	h := e.h
	key := addKey(t, h, h.adminID)
	requirePasskeysFor(t, h, "admin")
	const oidcSub = "admin-oidc-sub"
	oh := newOIDCHarnessOn(t, h)
	_, err := h.tx.ExecContext(context.Background(), `UPDATE users SET oidc_provider = $3, oidc_subject = $2 WHERE id = $1`, h.adminID, oidcSub, oh.idp.issuer())
	require.NoError(t, err)

	s := e.prompted(t)
	_, ok := pendingRelink(t, h, s.jar)
	require.True(t, ok)

	// The same browser now signs in through OIDC, which owes the passkey step.
	state, nonce, started := oh.startOIDCLoginFull(t, s.jar)
	s.jar = append(s.jar, started...)
	keepLastCookies(s)
	oh.idp.staged = oh.idp.mint(t, fakeOIDCClaims{
		Subject: oidcSub, Email: relinkAdminMail, EmailVerified: true, Name: "Admin", Nonce: nonce,
	})
	res := oh.callback(t, url.Values{"state": {state}, "code": {"the-code"}}, s.jar)
	res.Body.Close()
	require.Equal(t, "/login?sso_step=passkey", res.Header.Get("Location"))
	s.jar = append(s.jar, appCookies(res)...)
	keepLastCookies(s)
	_, ok = pendingRelink(t, h, s.jar)
	require.False(t, ok, "an SSO sign-in drops the parked identity")

	// Finishing the step it owed makes the session passkey-proved, not
	// password-proved; with nothing parked there is nothing to confirm.
	pres, body := adminSignInWithKey(t, h, s, key, 1)
	require.Equal(t, http.StatusNoContent, pres.StatusCode, "body: %s", body)
	keepLastCookies(s)
	code, errCode := confirmRelink(t, s)
	require.Equal(t, http.StatusConflict, code)
	require.Equal(t, "saml_relink_not_pending", errCode)
	require.Equal(t, relinkOldSubject, samlSubjectOf(t, h, h.adminID))
}

func TestSAMLRelink_Doors(t *testing.T) {
	e, cleanup := newRelinkEnv(t)
	defer cleanup()
	h := e.h

	t.Run("not signed in", func(t *testing.T) {
		res, body := (&session{h: h}).send(t, http.MethodPost, relinkPath, nil)
		require.Equal(t, http.StatusUnauthorized, res.StatusCode, "body: %s", body)
	})
	t.Run("an API key", func(t *testing.T) {
		res := h.doAsAdmin(t, http.MethodPost, relinkPath, nil)
		defer res.Body.Close()
		require.Equal(t, http.StatusForbidden, res.StatusCode)
	})
	t.Run("signed in with nothing parked", func(t *testing.T) {
		s := &session{h: h}
		e.login(t, s)
		code, errCode := confirmRelink(t, s)
		require.Equal(t, http.StatusConflict, code)
		require.Equal(t, "saml_relink_not_pending", errCode)
	})
	t.Run("a cross-origin POST", func(t *testing.T) {
		s := e.prompted(t)
		e.login(t, s)
		res, body := s.sendWithHeaders(t, http.MethodPost, relinkPath, nil, map[string]string{"Origin": "https://evil.example"})
		require.Equal(t, http.StatusForbidden, res.StatusCode, "body: %s", body)
		require.Equal(t, "origin_not_allowed", errorCodeOf(t, body))
		_, ok := pendingRelink(t, h, s.jar)
		require.True(t, ok, "the guard answers before the handler spends anything")
	})
}

// ── the rest of the sign-in is as it was ─────────────────────────────────────

// A SAML sign-in that goes through drops an older prompt the browser held.
func TestSAMLComplete_SuccessDropsAStalePrompt(t *testing.T) {
	e, cleanup := newRelinkEnv(t)
	defer cleanup()
	h := e.h

	s := e.prompted(t)
	_, ok := pendingRelink(t, h, s.jar)
	require.True(t, ok)

	res := samlCompleteWith(t, h, e.idp, "someone-else@test.local", nil, s.jar)
	require.Equal(t, "/", res.Header.Get("Location"))
	_, ok = pendingRelink(t, h, appCookies(res))
	require.False(t, ok)
}

func TestSAMLComplete_RelinkUnchangedForOthers(t *testing.T) {
	cases := []struct {
		name  string
		email string
		setup func(t *testing.T, h *harness) uuid.UUID
	}{
		{"an administrator with no password", "saml-only-admin@test.local", func(t *testing.T, h *harness) uuid.UUID {
			u, err := h.userSvc.Create(context.Background(), user.CreateUserInput{
				Email: "saml-only-admin@test.local", DisplayName: "SAML Only", Role: user.RoleAdmin, SAMLSubject: "other-old-subject", SAMLProvider: h.srv.SSOProvidersForTest().SAML,
			})
			require.NoError(t, err)
			return u.ID
		}},
		{"staff with a password", "staff@test.local", func(t *testing.T, h *harness) uuid.UUID {
			setSAMLSubject(t, h, h.staffID, "other-old-subject")
			return h.staffID
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e, cleanup := newRelinkEnv(t)
			defer cleanup()
			id := tc.setup(t, e.h)

			res := samlComplete(t, e.h, e.idp, tc.email, nil)
			require.Equal(t, http.StatusSeeOther, res.StatusCode)
			require.Equal(t, "/", res.Header.Get("Location"))
			require.Equal(t, http.StatusOK, meStatus(t, e.h, appCookies(res)))
			require.Equal(t, "sso-"+tc.email, samlSubjectOf(t, e.h, id))
			require.Len(t, e.entries(t, id, "saml_relinked"), 1)
			require.Empty(t, e.entries(t, id, "saml_relink_prompted"))
		})
	}
}

func TestSAMLRelink_LogoutDropsThePrompt(t *testing.T) {
	e, cleanup := newRelinkEnv(t)
	defer cleanup()
	h := e.h

	s := e.prompted(t)
	res, body := s.send(t, http.MethodPost, "/api/v1/auth/local/logout", nil)
	require.Less(t, res.StatusCode, 300, "body: %s", body)
	_, ok := pendingRelink(t, h, s.jar)
	require.False(t, ok)

	res, body = s.send(t, http.MethodPost, relinkPath, nil)
	require.Equal(t, http.StatusUnauthorized, res.StatusCode, "body: %s", body)
}

// The user service trims a NameID before it stores it, so a re-authentication
// that looks the account up by the untrimmed one would miss it.
func TestSAMLReauth_ANameIDWithSurroundingSpaceIsTheSamePerson(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	idp := samlIdPFor(t, h)

	// The fake provider's NameID is "sso-"+email, so this one ends in a space.
	const padded = "sso@test.local "
	_, res := samlRoundTripAs(t, h, idp, "", time.Now().Add(-time.Hour), nil, padded)
	require.Equal(t, "/", res.Header.Get("Location"))
	first := appCookies(res)

	_, res = samlRoundTripAs(t, h, idp, "?reauth=1", time.Now().Add(-30*time.Second), first, padded)
	require.Equal(t, http.StatusSeeOther, res.StatusCode)
	require.Equal(t, "/", res.Header.Get("Location"))
}

func TestSAMLSignIn_ABlankNameIDIsRefused(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	idp := newFakeIdP(t, h.cfgBaseURL()+"/api/v1/auth/saml/acs")
	configurePastedIdP(t, h, idp.idp.Metadata())

	_, complete := samlSignInWithClaims(t, h, idp, "   ", map[string]string{"email": "blank@test.local"})
	require.Equal(t, "/login?error=invalid_assertion", complete.Header.Get("Location"))
}
