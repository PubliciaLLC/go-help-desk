package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/pquerna/otp/totp"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

// The S1 cases (design-s1-epoch.md, "Cases") as the handlers answer them: what
// each change ends, restricts and returns, and what it refuses.
//
// Case numbers are the design's. F is the first factor, A a later add, 1 and 2
// a TOTP replacement, 3 and 5 a passkey removal, 4 and 4b a removal that would
// leave the account without the factor or passkey its role requires.

// directTOTP gives the staff account a TOTP through the service, with no
// session involved, and returns its secret.
func directTOTP(t *testing.T, h *harness) string {
	t.Helper()
	ctx := context.Background()
	secret, _, err := h.userSvc.EnrollMFA(ctx, h.staffID, "test", false)
	require.NoError(t, err)
	code, err := totp.GenerateCode(secret, time.Now())
	require.NoError(t, err)
	require.NoError(t, h.userSvc.ConfirmMFAEnrollment(ctx, h.staffID, code))
	return secret
}

// proveTOTP proves the account's TOTP in s, as a second step does.
func proveTOTP(t *testing.T, s *session, secret string) {
	t.Helper()
	code, err := totp.GenerateCode(secret, time.Now())
	require.NoError(t, err)
	res, body := s.send(t, http.MethodPost, "/api/v1/auth/local/mfa/verify", map[string]any{"code": code})
	require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", body)
}

// enrolWith stages a TOTP in s and confirms it, with extra fields added to the
// confirm body. It returns the secret and the confirm's answer.
func enrolWith(t *testing.T, s *session, extra map[string]any) (string, *http.Response, []byte) {
	t.Helper()
	res, body := s.send(t, http.MethodPost, "/api/v1/me/mfa/enroll", nil)
	require.Equal(t, http.StatusOK, res.StatusCode, "stage body: %s", body)
	var staged map[string]string
	require.NoError(t, json.Unmarshal(body, &staged))
	code, err := totp.GenerateCode(staged["secret"], time.Now())
	require.NoError(t, err)
	req := map[string]any{"code": code}
	for k, v := range extra {
		req[k] = v
	}
	res, body = s.send(t, http.MethodPost, "/api/v1/me/mfa/enroll/confirm", req)
	return staged["secret"], res, body
}

// isRestricted is the mfa_cleanup_required flag GET /me reports for s.
func isRestricted(t *testing.T, s *session) bool {
	t.Helper()
	v, _ := meFlag(t, s)
	return v
}

func ticketsStatus(t *testing.T, s *session) int {
	t.Helper()
	res, _ := s.send(t, http.MethodGet, "/api/v1/tickets", nil)
	return res.StatusCode
}

// auditActions is every action on the staff account's audit trail, oldest first.
func auditActions(t *testing.T, h *harness) []string {
	t.Helper()
	entries, err := h.auditStore.ListByEntity(context.Background(), "user", h.staffID, 100, 0)
	require.NoError(t, err)
	var out []string
	for i := len(entries) - 1; i >= 0; i-- {
		out = append(out, entries[i].Action)
	}
	return out
}

// auditAfter is the After payload of the first entry with the action given.
func auditAfter(t *testing.T, h *harness, action string) map[string]any {
	t.Helper()
	entries, err := h.auditStore.ListByEntity(context.Background(), "user", h.staffID, 100, 0)
	require.NoError(t, err)
	for i := len(entries) - 1; i >= 0; i-- {
		if entries[i].Action == action {
			return entries[i].After
		}
	}
	require.Failf(t, "no audit entry", "no %s entry on the account", action)
	return nil
}

// retryWhileBusy runs a read until it stops failing with "conn busy". A passkey
// sign-in records the key's last use on a background goroutine that shares the
// test's single transaction connection, so a read made right after the sign-in
// can meet it. Any other error, or still busy after the last try, fails the test.
func retryWhileBusy(t *testing.T, read func() error) {
	t.Helper()
	var err error
	for i := 0; i < 50; i++ {
		err = read()
		if err == nil || !strings.Contains(err.Error(), "conn busy") {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	require.NoError(t, err)
}

func passkeysOnAccount(t *testing.T, h *harness) int64 {
	t.Helper()
	var n int64
	retryWhileBusy(t, func() error {
		var err error
		n, err = h.passkeyStore.CountForUser(context.Background(), h.staffID)
		return err
	})
	return n
}

// keyIDOf is the row id of the staff account's passkey with this credential id.
func keyIDOf(t *testing.T, h *harness, credID []byte) uuid.UUID {
	t.Helper()
	var found uuid.UUID
	retryWhileBusy(t, func() error {
		creds, err := h.passkeyStore.ListByUser(context.Background(), h.staffID)
		if err != nil {
			return err
		}
		for _, c := range creds {
			if bytes.Equal(c.CredentialID, credID) {
				found = c.ID
			}
		}
		return nil
	})
	require.NotEqual(t, uuid.Nil, found, "the key is not on the account")
	return found
}

// addSoftKey gives the staff account a key the test can sign with, without a
// session, and returns it.
func addSoftKey(t *testing.T, h *harness) *testutil.SoftKey {
	t.Helper()
	key := testutil.NewSoftKey(t, "help.test.local", "https://help.test.local")
	cred := passkeyFor(h.staffID, "unused")
	cred.CredentialID = key.CredentialID
	cred.PublicKey = key.PublicKey(t)
	require.NoError(t, h.passkeyStore.Create(context.Background(), cred))
	return key
}

// signedInWithSoftKey is a new password session that then signs in with key.
func signedInWithSoftKey(t *testing.T, h *harness, key *testutil.SoftKey) *session {
	t.Helper()
	s := staffPasswordLogin(t, h)
	res, body := signInWithKey(t, h, s, key, 0)
	require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", body)
	keepLastCookies(s)
	return s
}

// startRegistration runs register/start in s and returns the challenge.
func startRegistration(t *testing.T, s *session) string {
	t.Helper()
	res, body := s.send(t, http.MethodPost, "/api/v1/me/passkeys/register/start", nil)
	require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)
	var opts struct {
		PublicKey struct {
			Challenge string `json:"challenge"`
		} `json:"publicKey"`
	}
	require.NoError(t, json.Unmarshal(body, &opts))
	return opts.PublicKey.Challenge
}

// finishRegistration sends a registration answer to register/finish with the
// query given (without the question mark).
func finishRegistration(t *testing.T, s *session, query string, answer []byte) (*http.Response, []byte) {
	t.Helper()
	path := "/api/v1/me/passkeys/register/finish"
	if query != "" {
		path += "?" + query
	}
	return s.send(t, http.MethodPost, path, json.RawMessage(answer))
}

// ── Enrolment: confirm ─────────────────────────────────────────────────────────

// F: the first factor ends the session that signed in with the password alone
// and keeps the SSO session and the caller's. Nothing is restricted; the caller
// keeps working.
func TestFactorChange_FirstTOTP_EndsThePasswordOnlySessionKeepsSSO(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	mfaOptionalForStaff(t, h)
	mintConnection(t, h, h.staffID, user.RoleStaff, "tickets:read")
	other := staffPasswordLogin(t, h)
	owner := staffPasswordLogin(t, h)
	sso := &session{h: h, jar: cookiesFrom(h.sessionCookieFor(t, auth.SessionData{
		UserID: h.staffID, Role: user.RoleStaff, MFAPassed: true, FactorVerified: true, ProvedWith: "sso",
	}))}
	before := sessionCount(t, h) // includes the session the connection's approval left, which is not decodable

	_, res, body := enrolWith(t, owner, nil)
	require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)
	require.JSONEq(t, `{"replaced":false,"sessions_ended":1,"caller_restricted":false}`, string(body))

	require.Equal(t, before-1, sessionCount(t, h), "the first factor ended something other than the password-only session")
	require.Equal(t, 1, connectionCount(t, h, h.staffID), "the first factor ended a connection without the apps box")
	require.Empty(t, connectionEntriesOf(t, h, h.staffID))
	require.Equal(t, http.StatusOK, ticketsStatus(t, owner), "the caller lost access")
	require.False(t, isRestricted(t, owner))

	res, body = other.send(t, http.MethodGet, "/api/v1/me", nil)
	require.Equal(t, http.StatusUnauthorized, res.StatusCode, "the password-only session survived the first factor; body: %s", body)
	require.Equal(t, http.StatusOK, ticketsStatus(t, sso), "the SSO session lost access")
}

// F with the apps box: the connection ends, with the owner as the actor.
func TestFactorChange_FirstTOTP_AppsBoxEndsTheConnection(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	mfaOptionalForStaff(t, h)
	mintConnection(t, h, h.staffID, user.RoleStaff, "tickets:read")
	owner := staffPasswordLogin(t, h)

	_, res, body := enrolWith(t, owner, map[string]any{"disconnect_apps": true})
	require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)
	require.JSONEq(t, `{"replaced":false,"sessions_ended":0,"caller_restricted":false}`, string(body))

	require.Zero(t, connectionCount(t, h, h.staffID))
	require.Equal(t, []string{"owner_factor_change (actor)"}, connectionEntriesOf(t, h, h.staffID))
}

// The sessions box has no meaning for a first factor: refused, and nothing is
// written (not even the secret).
func TestFactorChange_SessionsBoxOnAFirstFactorIs400AndNothingIsWritten(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	mfaOptionalForStaff(t, h)
	other := staffPasswordLogin(t, h)
	owner := staffPasswordLogin(t, h)

	_, res, body := enrolWith(t, owner, map[string]any{"disconnect_other_sessions": true})
	require.Equal(t, http.StatusBadRequest, res.StatusCode, "body: %s", body)

	u, err := h.userSvc.GetByID(context.Background(), h.staffID)
	require.NoError(t, err)
	require.False(t, u.MFAEnabled, "the refused confirm wrote the factor")
	require.Equal(t, 2, sessionCount(t, h))
	require.Equal(t, http.StatusOK, ticketsStatus(t, other), "the refused confirm restricted a session")
	require.NotContains(t, auditActions(t, h), "sessions_revoked_by_owner")
}

// A box that is not a boolean is the caller's mistake, whatever the route.
func TestFactorChange_ANonBooleanBoxIs400(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	mfaOptionalForStaff(t, h)
	owner := staffPasswordLogin(t, h)

	_, res, body := enrolWith(t, owner, map[string]any{"disconnect_apps": "yes"})
	require.Equal(t, http.StatusBadRequest, res.StatusCode, "body: %s", body)
	u, err := h.userSvc.GetByID(context.Background(), h.staffID)
	require.NoError(t, err)
	require.False(t, u.MFAEnabled)
}

// A: a later add, by a session that proved a passkey, ends nothing and
// restricts nothing. The apps box is the only thing it can end.
func TestFactorChange_LaterTOTPAdd_EndsAndRestrictsNothing(t *testing.T) {
	h, s, key := cloneHarness(t, 0)
	res, body := signInWithKey(t, h, s, key, 0)
	require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", body)
	keepLastCookies(s)
	other := signedInWithSoftKey(t, h, key)
	require.Equal(t, 2, sessionCount(t, h), "precondition: two sessions")

	_, res, body = enrolWith(t, s, nil)
	require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)
	require.JSONEq(t, `{"replaced":false,"sessions_ended":0,"caller_restricted":false}`, string(body))

	require.Equal(t, 2, sessionCount(t, h))
	require.Equal(t, http.StatusOK, ticketsStatus(t, other))
	require.False(t, isRestricted(t, other))
	require.NotContains(t, auditActions(t, h), "mfa_replaced")
	require.NotContains(t, auditActions(t, h), "sessions_revoked_by_owner")
}

// A: the sessions box on a later add is refused before anything is written.
func TestFactorChange_LaterTOTPAdd_SessionsBoxIs400AndNothingIsWritten(t *testing.T) {
	h, s, key := cloneHarness(t, 0)
	res, body := signInWithKey(t, h, s, key, 0)
	require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", body)
	keepLastCookies(s)
	other := signedInWithSoftKey(t, h, key)

	_, res, body = enrolWith(t, s, map[string]any{"disconnect_other_sessions": true})
	require.Equal(t, http.StatusBadRequest, res.StatusCode, "body: %s", body)

	u, err := h.userSvc.GetByID(context.Background(), h.staffID)
	require.NoError(t, err)
	require.False(t, u.MFAEnabled, "the refused confirm wrote the factor")
	require.Equal(t, 2, sessionCount(t, h))
	require.Equal(t, http.StatusOK, ticketsStatus(t, other))
}

// Replacement, case 1: the caller proved the TOTP being replaced. The session
// that proved the old TOTP is deleted, not restricted: the new code cannot
// bring it back.
func TestFactorChange_ReplaceTOTP_CallerProvedTheOldOne_DeletesTheTiedSession(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	mfaOptionalForStaff(t, h)
	old := directTOTP(t, h)
	caller := staffPasswordLogin(t, h)
	proveTOTP(t, caller, old)
	tied := staffPasswordLogin(t, h)
	proveTOTP(t, tied, old)
	require.Equal(t, 2, sessionCount(t, h), "precondition: two sessions")

	_, res, body := enrolWith(t, caller, nil)
	require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)
	require.JSONEq(t, `{"replaced":true,"sessions_ended":1,"caller_restricted":false}`, string(body))

	require.Equal(t, 1, sessionCount(t, h), "the tied session was kept")
	require.Equal(t, http.StatusOK, ticketsStatus(t, caller))
	res, body = tied.send(t, http.MethodGet, "/api/v1/me", nil)
	require.Equal(t, http.StatusUnauthorized, res.StatusCode, "the tied session survived the replacement; body: %s", body)

	require.Equal(t, float64(1), auditAfter(t, h, "mfa_replaced")["sessions_ended"])
}

// Replacement, case 2: the caller proved a passkey, not the TOTP. The tied
// sessions are deleted now; the caller keeps access.
func TestFactorChange_ReplaceTOTP_CallerProvedAPasskey_DeletesTheTiedSession(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	mfaOptionalForStaff(t, h)
	old := directTOTP(t, h)
	key := addSoftKey(t, h)
	caller := signedInWithSoftKey(t, h, key)
	tied := staffPasswordLogin(t, h)
	proveTOTP(t, tied, old)

	_, res, body := enrolWith(t, caller, nil)
	require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)
	require.JSONEq(t, `{"replaced":true,"sessions_ended":1,"caller_restricted":false}`, string(body))

	res, body = tied.send(t, http.MethodGet, "/api/v1/me", nil)
	require.Equal(t, http.StatusUnauthorized, res.StatusCode, "the tied session survived; body: %s", body)
	require.Equal(t, http.StatusOK, ticketsStatus(t, caller))
	require.Equal(t, 1, sessionCount(t, h))
}

// Replacement with both boxes ticked: the others go by the epoch, the caller is
// handed a new session, and the connections go with the owner as the actor.
func TestFactorChange_ReplaceTOTP_BothBoxesEndTheOthersAndTheConnections(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	mfaOptionalForStaff(t, h)
	old := directTOTP(t, h)
	caller := staffPasswordLogin(t, h)
	proveTOTP(t, caller, old)
	tied := staffPasswordLogin(t, h)
	proveTOTP(t, tied, old)
	mintConnection(t, h, h.staffID, user.RoleStaff, "tickets:read")

	// Ended: the tied session, and the session the connection's approval left
	// (every other session of the account goes).
	others := sessionCount(t, h) - 1
	_, res, body := enrolWith(t, caller, map[string]any{"disconnect_other_sessions": true, "disconnect_apps": true})
	require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)
	require.JSONEq(t, fmt.Sprintf(`{"replaced":true,"sessions_ended":%d,"caller_restricted":false}`, others), string(body))

	res, body = tied.send(t, http.MethodGet, "/api/v1/me", nil)
	require.Equal(t, http.StatusUnauthorized, res.StatusCode, "the other session survived; body: %s", body)
	require.Equal(t, http.StatusOK, ticketsStatus(t, caller), "the caller lost access it should keep")
	require.Equal(t, 1, sessionCount(t, h))
	require.Zero(t, connectionCount(t, h, h.staffID))
	require.Equal(t, []string{"owner_factor_change (actor)"}, connectionEntriesOf(t, h, h.staffID))
	require.Equal(t, float64(others), auditAfter(t, h, "sessions_revoked_by_owner")["count"])
}

// ── Enrolment: passkey register/finish ─────────────────────────────────────────

// F for a passkey: the first passkey ends the session that signed in with the
// password alone, keeps the SSO session and the caller's, and leaves the
// connection alone (the apps box is not ticked).
func TestFactorChange_FirstPasskey_EndsThePasswordOnlySessionKeepsSSO(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	mfaOptionalForStaff(t, h)
	mintConnection(t, h, h.staffID, user.RoleStaff, "tickets:read")
	other := staffPasswordLogin(t, h)
	owner := staffPasswordLogin(t, h)
	sso := &session{h: h, jar: cookiesFrom(h.sessionCookieFor(t, auth.SessionData{
		UserID: h.staffID, Role: user.RoleStaff, MFAPassed: true, FactorVerified: true, ProvedWith: "sso",
	}))}
	before := sessionCount(t, h) // includes the session the connection's approval left, which is not decodable

	res, body := registerKey(t, owner)
	require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)

	require.Equal(t, before-1, sessionCount(t, h), "the first passkey ended something other than the password-only session")
	require.Equal(t, 1, connectionCount(t, h, h.staffID), "the first passkey ended a connection without the apps box")
	require.Empty(t, connectionEntriesOf(t, h, h.staffID))
	require.Equal(t, http.StatusOK, ticketsStatus(t, owner), "the caller lost access")
	require.False(t, isRestricted(t, owner))

	res, body = other.send(t, http.MethodGet, "/api/v1/me", nil)
	require.Equal(t, http.StatusUnauthorized, res.StatusCode, "the password-only session survived the first passkey; body: %s", body)
	require.Equal(t, http.StatusOK, ticketsStatus(t, sso), "the SSO session lost access")
}

// F for a passkey with the apps box: the connection ends, and the caller's
// session is re-minted with the passkey it proved.
func TestFactorChange_FirstPasskey_AppsBoxEndsTheConnection(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	mfaOptionalForStaff(t, h)
	mintConnection(t, h, h.staffID, user.RoleStaff, "tickets:read")
	owner := staffPasswordLogin(t, h)

	challenge := startRegistration(t, owner)
	answer := testutil.NewSoftKey(t, "help.test.local", "https://help.test.local").Register(t, challenge)
	res, body := finishRegistration(t, owner, "disconnect_apps=true", answer)
	require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)

	require.Zero(t, connectionCount(t, h, h.staffID))
	require.Equal(t, []string{"owner_factor_change (actor)"}, connectionEntriesOf(t, h, h.staffID))
	require.Equal(t, http.StatusOK, ticketsStatus(t, owner))
}

// A later passkey, from a session that proved a factor, ends nothing. The
// sessions box is refused BEFORE the challenge is taken, so the same answer
// finishes once the query is right.
func TestFactorChange_LaterPasskeyAdd_SessionsBoxIs400AndTheChallengeSurvives(t *testing.T) {
	h, s, key := cloneHarness(t, 0)
	res, body := signInWithKey(t, h, s, key, 0)
	require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", body)
	keepLastCookies(s)
	other := signedInWithSoftKey(t, h, key)

	challenge := startRegistration(t, s)
	answer := testutil.NewSoftKey(t, "help.test.local", "https://help.test.local").Register(t, challenge)

	res, body = finishRegistration(t, s, "disconnect_other_sessions=true", answer)
	require.Equal(t, http.StatusBadRequest, res.StatusCode, "body: %s", body)
	require.EqualValues(t, 1, passkeysOnAccount(t, h), "the refused finish wrote a key")
	require.Equal(t, http.StatusOK, ticketsStatus(t, other), "the refused finish restricted a session")

	res, body = finishRegistration(t, s, "", answer)
	require.Equal(t, http.StatusOK, res.StatusCode, "the refused finish used up the challenge; body: %s", body)
	require.EqualValues(t, 2, passkeysOnAccount(t, h))
	require.Equal(t, 2, sessionCount(t, h), "a later passkey ended a session")
	require.Equal(t, http.StatusOK, ticketsStatus(t, other))
}

// A flag that does not parse is refused before the challenge is taken too.
func TestFactorChange_PasskeyFinishRefusesAnUnparseableFlagBeforeTheChallenge(t *testing.T) {
	h, s, key := cloneHarness(t, 0)
	res, body := signInWithKey(t, h, s, key, 0)
	require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", body)
	keepLastCookies(s)

	challenge := startRegistration(t, s)
	answer := testutil.NewSoftKey(t, "help.test.local", "https://help.test.local").Register(t, challenge)
	res, body = finishRegistration(t, s, "disconnect_apps=maybe", answer)
	require.Equal(t, http.StatusBadRequest, res.StatusCode, "body: %s", body)
	require.EqualValues(t, 1, passkeysOnAccount(t, h))

	res, body = finishRegistration(t, s, "", answer)
	require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)
}

// ── Removal: DELETE /me/passkeys/{id} ──────────────────────────────────────────

// enrolNowHarness signs the staff account in with its key under a role that
// enforces MFA, so the key is the account's last factor and the caller proved it.
func enrolNowHarness(t *testing.T) (*harness, *session, uuid.UUID) {
	t.Helper()
	h, s, key := cloneHarness(t, 0)
	require.NoError(t, h.adminSvc.SetRaw(context.Background(), admin.KeyMFAEnforcedRoles, []byte(`["staff","admin"]`)))
	res, body := signInWithKey(t, h, s, key, 0)
	require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", body)
	keepLastCookies(s)
	return h, s, keyIDOf(t, h, key.CredentialID)
}

// Case 4, enrol now: the role enforces MFA and the key is the account's last
// factor. The key goes, the caller is handed a session that owes an enrolment
// (and can do nothing else), and the enrol routes finish it.
func TestDeleteOwnPasskey_LastFactorUnderAnEnforcedRole_CallerMustEnrol(t *testing.T) {
	h, s, id := enrolNowHarness(t)

	res, body := s.send(t, http.MethodDelete, "/api/v1/me/passkeys/"+id.String(), nil)
	require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)
	require.JSONEq(t, `{"sessions_ended":0,"caller_restricted":false,"mfa_enrollment_needed":true}`, string(body))
	require.NotEmpty(t, res.Cookies(), "the caller was not handed a session owing an enrolment")
	require.EqualValues(t, 0, passkeysOnAccount(t, h))

	res, body = s.send(t, http.MethodGet, "/api/v1/me", nil)
	require.Equal(t, http.StatusForbidden, res.StatusCode, "body: %s", body)
	require.Contains(t, string(body), "mfa_required")

	enrolTOTP(t, s)
	res, body = s.send(t, http.MethodGet, "/api/v1/me", nil)
	require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)
	require.Equal(t, 1, sessionCount(t, h), "a session other than the caller's survived the last factor's removal")
}

// SF-4 over HTTP: a single sign-on caller that removes the last factor under an
// enforced role keeps its session, and the answer says its next password sign-in
// will ask for a second step. The field is the only thing that tells the page
// which sentence to show, so the JSON is pinned here, not only in the store.
func TestDeleteOwnPasskey_LastFactorSSOCaller_AnswerSaysSecondStepAtNextSignIn(t *testing.T) {
	_, s, id := enrolNowHarness(t)
	rewrite(t, s, func(sd *auth.SessionData) { sd.ProvedWith = "sso" })

	res, body := s.send(t, http.MethodDelete, "/api/v1/me/passkeys/"+id.String(), nil)
	require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)
	require.JSONEq(t, `{"sessions_ended":0,"caller_restricted":false,"second_step_at_next_sign_in":true}`, string(body))

	res, body = s.send(t, http.MethodGet, "/api/v1/me", nil)
	require.Equal(t, http.StatusOK, res.StatusCode, "the SSO caller lost its session; body: %s", body)
}

// The enrolment window the caller is left with ends when its proof does: a
// proof 14 minutes old leaves one minute.
func TestDeleteOwnPasskey_LastFactor_EnrolNowWindowEndsWithTheProof(t *testing.T) {
	_, s, id := enrolNowHarness(t)
	rewrite(t, s, func(sd *auth.SessionData) { sd.ProvedAt = sd.ProvedAt.Add(-14 * time.Minute) })

	res, body := s.send(t, http.MethodDelete, "/api/v1/me/passkeys/"+id.String(), nil)
	require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)

	_, sd, ok := storedSession(t, s)
	require.True(t, ok)
	require.WithinDuration(t, time.Now().Add(time.Minute), sd.PendingUntil, 10*time.Second)
}

// An enrolment the person walks away from: once the window closes the caller's
// session is gone, and the next password sign-in owes the enrolment.
func TestDeleteOwnPasskey_LastFactor_AbandonedEnrolmentSignsInToEnrolment(t *testing.T) {
	h, s, id := enrolNowHarness(t)
	res, body := s.send(t, http.MethodDelete, "/api/v1/me/passkeys/"+id.String(), nil)
	require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)

	rewrite(t, s, func(sd *auth.SessionData) { sd.PendingUntil = time.Now().Add(-time.Second) })
	res, body = s.send(t, http.MethodGet, "/api/v1/me", nil)
	require.Equal(t, http.StatusUnauthorized, res.StatusCode, "an expired enrolment still answered; body: %s", body)

	fresh := &session{h: h}
	res, body = fresh.send(t, http.MethodPost, "/api/v1/auth/local/login", map[string]any{
		"email": "staff@test.local", "password": "password",
	})
	require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)
	require.Contains(t, string(body), `"mfa_enrollment_needed":true`)
}

// Case 4b, refused: the role requires a passkey, TOTP remains, and the key is
// the account's last passkey.
func TestDeleteOwnPasskey_LastPasskeyUnderAPasskeyRoleIs409AndNothingChanges(t *testing.T) {
	h, s, key := cloneHarness(t, 0)
	directTOTP(t, h)
	require.NoError(t, h.adminSvc.SetRaw(context.Background(), admin.KeyPasskeyRequiredRoles, []byte(`["staff"]`)))
	res, body := signInWithKey(t, h, s, key, 0)
	require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", body)
	keepLastCookies(s)
	id := keyIDOf(t, h, key.CredentialID)

	res, body = s.send(t, http.MethodDelete, "/api/v1/me/passkeys/"+id.String(), nil)
	require.Equal(t, http.StatusConflict, res.StatusCode, "body: %s", body)
	require.Contains(t, string(body), "last_passkey_required")
	require.Contains(t, string(body), "Your role requires a passkey. Add another passkey before removing this one.")

	require.EqualValues(t, 1, passkeysOnAccount(t, h))
	require.NotContains(t, auditActions(t, h), "passkey_removed")
	require.Equal(t, http.StatusOK, ticketsStatus(t, s))
}

// Case 4b, allowed: the role does not require a passkey, so the last one may go.
func TestDeleteOwnPasskey_LastPasskeyIsAllowedWhenTheRoleDoesNotRequireOne(t *testing.T) {
	h, s, key := cloneHarness(t, 0)
	directTOTP(t, h)
	require.NoError(t, h.adminSvc.SetRaw(context.Background(), admin.KeyPasskeyRequiredRoles, []byte(`["admin"]`)))
	res, body := signInWithKey(t, h, s, key, 0)
	require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", body)
	keepLastCookies(s)
	id := keyIDOf(t, h, key.CredentialID)

	res, body = s.send(t, http.MethodDelete, "/api/v1/me/passkeys/"+id.String(), nil)
	require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)
	require.EqualValues(t, 0, passkeysOnAccount(t, h))
}

// Case 4b, allowed: the role requires a passkey, and another one remains.
func TestDeleteOwnPasskey_AnotherPasskeyLeftSatisfiesTheRole(t *testing.T) {
	h, s, key := cloneHarness(t, 0)
	directTOTP(t, h)
	require.NoError(t, h.adminSvc.SetRaw(context.Background(), admin.KeyPasskeyRequiredRoles, []byte(`["staff"]`)))
	require.NoError(t, h.passkeyStore.Create(context.Background(), passkeyFor(h.staffID, "second-key")))
	res, body := signInWithKey(t, h, s, key, 0)
	require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", body)
	keepLastCookies(s)
	id := keyIDOf(t, h, key.CredentialID)

	res, body = s.send(t, http.MethodDelete, "/api/v1/me/passkeys/"+id.String(), nil)
	require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)
	require.EqualValues(t, 1, passkeysOnAccount(t, h))
}

// A session whose epoch the account has moved past is refused, and the key
// stays. The service refuses the same at its own lock.
func TestDeleteOwnPasskey_AStaleSessionIs401AndKeepsTheKey(t *testing.T) {
	h, s, key := cloneHarness(t, 0)
	ctx := context.Background()
	res, body := signInWithKey(t, h, s, key, 0)
	require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", body)
	keepLastCookies(s)
	require.NoError(t, h.passkeyStore.Create(ctx, passkeyFor(h.staffID, "second-key")))
	creds, err := h.passkeyStore.ListByUser(ctx, h.staffID)
	require.NoError(t, err)
	second := creds[len(creds)-1].ID

	_, err = h.tx.Exec(`UPDATE users SET session_epoch = session_epoch + 1 WHERE id = $1`, h.staffID)
	require.NoError(t, err)

	res, body = s.send(t, http.MethodDelete, "/api/v1/me/passkeys/"+second.String(), nil)
	require.Equal(t, http.StatusUnauthorized, res.StatusCode, "body: %s", body)
	require.EqualValues(t, 2, passkeysOnAccount(t, h), "the stale removal removed the key")

	_, err = h.userSvc.RemoveOwnPasskey(ctx, h.staffID, second, "stale", 0, false, false, user.FactorChangeEnds{})
	require.ErrorIs(t, err, user.ErrSessionStale)
	require.EqualValues(t, 2, passkeysOnAccount(t, h))
}

// A flag that does not parse is 400 and nothing changes.
func TestDeleteOwnPasskey_AnUnparseableFlagIs400AndNothingChanges(t *testing.T) {
	h, s, key := cloneHarness(t, 0)
	res, body := signInWithKey(t, h, s, key, 0)
	require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", body)
	keepLastCookies(s)
	require.NoError(t, h.passkeyStore.Create(context.Background(), passkeyFor(h.staffID, "second-key")))
	creds, err := h.passkeyStore.ListByUser(context.Background(), h.staffID)
	require.NoError(t, err)
	second := creds[len(creds)-1].ID
	before := sessionCount(t, h)

	for _, q := range []string{"disconnect_other_sessions=maybe", "disconnect_apps=yes"} {
		res, body = s.send(t, http.MethodDelete, "/api/v1/me/passkeys/"+second.String()+"?"+q, nil)
		require.Equal(t, http.StatusBadRequest, res.StatusCode, "%s: body: %s", q, body)
	}
	require.EqualValues(t, 2, passkeysOnAccount(t, h))
	require.Equal(t, before, sessionCount(t, h))
	require.NotContains(t, auditActions(t, h), "passkey_removed")
}

// The sessions box on a removal: the others end by the epoch, the caller is
// handed a new session, and the answer counts what ended.
func TestDeleteOwnPasskey_SessionsBoxEndsTheOthersAndRemakesTheCaller(t *testing.T) {
	h, s, key := cloneHarness(t, 0)
	res, body := signInWithKey(t, h, s, key, 0)
	require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", body)
	keepLastCookies(s)
	require.NoError(t, h.passkeyStore.Create(context.Background(), passkeyFor(h.staffID, "second-key")))
	creds, err := h.passkeyStore.ListByUser(context.Background(), h.staffID)
	require.NoError(t, err)
	second := creds[len(creds)-1].ID
	other := staffPasswordLogin(t, h)

	res, body = s.send(t, http.MethodDelete, "/api/v1/me/passkeys/"+second.String()+"?disconnect_other_sessions=true", nil)
	require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)
	require.JSONEq(t, `{"sessions_ended":1,"caller_restricted":false}`, string(body))
	require.NotEmpty(t, res.Cookies(), "the caller was handed a new session under the new epoch")

	res, _ = other.send(t, http.MethodGet, "/api/v1/me", nil)
	require.Equal(t, http.StatusUnauthorized, res.StatusCode)
	require.Equal(t, http.StatusOK, ticketsStatus(t, s))
	require.Equal(t, 1, sessionCount(t, h))
}

// Pre-upgrade sessions (""): the first own removal after the upgrade deletes
// every one of them, once.
func TestDeleteOwnPasskey_PreUpgradeSessionsEndAtTheFirstOwnRemoval(t *testing.T) {
	h, s, key := cloneHarness(t, 0)
	res, body := signInWithKey(t, h, s, key, 0)
	require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", body)
	keepLastCookies(s)
	require.NoError(t, h.passkeyStore.Create(context.Background(), passkeyFor(h.staffID, "second-key")))
	creds, err := h.passkeyStore.ListByUser(context.Background(), h.staffID)
	require.NoError(t, err)
	second := creds[len(creds)-1].ID
	legacy := &session{h: h, jar: cookiesFrom(h.legacySessionCookieFor(t, auth.SessionData{
		UserID: h.staffID, Role: user.RoleStaff, MFAPassed: true, FactorVerified: true,
	}))}
	require.Equal(t, 2, sessionCount(t, h), "precondition: this session and a pre-upgrade one")

	res, body = s.send(t, http.MethodDelete, "/api/v1/me/passkeys/"+second.String(), nil)
	require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)
	require.JSONEq(t, `{"sessions_ended":1,"caller_restricted":false}`, string(body))
	res, _ = legacy.send(t, http.MethodGet, "/api/v1/me", nil)
	require.Equal(t, http.StatusUnauthorized, res.StatusCode, "the pre-upgrade session survived the first removal")
	require.Equal(t, http.StatusOK, ticketsStatus(t, s))
}

// The last factor goes, and the role does not require one: the account is
// password-only, so a restricted session (one that signed in with a password
// before the factor was set up) can no longer be freed by the removal. It is
// signed out; the caller, which proved the key, keeps working.
func TestDeleteOwnPasskey_LastFactorSignsOutTheRestrictedSession(t *testing.T) {
	h, s, key := cloneHarness(t, 0)
	res, body := signInWithKey(t, h, s, key, 0)
	require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", body)
	keepLastCookies(s)
	restricted := &session{h: h, jar: cookiesFrom(h.sessionCookieFor(t, auth.SessionData{
		UserID: h.staffID, Role: user.RoleStaff, MFAPassed: true, ProvedWith: "password",
	}))}
	res, body = restricted.send(t, http.MethodGet, "/api/v1/tickets", nil)
	refusedAsCleanup(t, res, body, "precondition: the password-only session is restricted")
	id := keyIDOf(t, h, key.CredentialID)

	res, body = s.send(t, http.MethodDelete, "/api/v1/me/passkeys/"+id.String(), nil)
	require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)
	require.JSONEq(t, `{"sessions_ended":1,"caller_restricted":false}`, string(body))

	res, body = restricted.send(t, http.MethodGet, "/api/v1/me", nil)
	require.Equal(t, http.StatusUnauthorized, res.StatusCode, "the restricted session survived the last factor's removal; body: %s", body)
	require.Equal(t, http.StatusOK, ticketsStatus(t, s), "the caller lost access")
}

// A pre-upgrade caller that removes a key is re-minted as "none": restricted,
// and it may verify to escape.
func TestDeleteOwnPasskey_APreUpgradeCallerIsRestrictedAndRemadeAsNone(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	mfaOptionalForStaff(t, h)
	secret := directTOTP(t, h)
	require.NoError(t, h.passkeyStore.Create(context.Background(), passkeyFor(h.staffID, "first-key")))
	require.NoError(t, h.passkeyStore.Create(context.Background(), passkeyFor(h.staffID, "second-key")))
	creds, err := h.passkeyStore.ListByUser(context.Background(), h.staffID)
	require.NoError(t, err)
	second := creds[len(creds)-1].ID
	// Recent (ProvedAt now, so the removal is not refused for reauthentication)
	// but with no ProvedWith: a session saved before the upgrade.
	caller := &session{h: h, jar: cookiesFrom(h.sessionCookieFor(t, auth.SessionData{
		UserID: h.staffID, Role: user.RoleStaff, MFAPassed: true, FactorVerified: true,
	}))}

	res, body := caller.send(t, http.MethodDelete, "/api/v1/me/passkeys/"+second.String(), nil)
	require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)
	require.JSONEq(t, `{"sessions_ended":0,"caller_restricted":true}`, string(body))
	require.NotEmpty(t, res.Cookies(), "the restricted caller's cookie was not re-minted")
	require.True(t, isRestricted(t, caller))

	proveTOTP(t, caller, secret)
	require.Equal(t, http.StatusOK, ticketsStatus(t, caller), "the caller could not escape by verifying")
}

// answerKeys is the sorted key set of a JSON object answer.
func answerKeys(t *testing.T, body []byte) []string {
	t.Helper()
	var m map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(body, &m))
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// The factor changes answer with the counts and the caller's flags only: no
// a restricted-session count, in the confirm, the removal or the passkey finish (S1
// design, section 7).
func TestFactorChange_AnswersCarryNoSessionsRestricted(t *testing.T) {
	t.Run("confirm", func(t *testing.T) {
		h, cleanup := newHarness(t)
		defer cleanup()
		mfaOptionalForStaff(t, h)
		s := staffPasswordLogin(t, h)
		_, res, body := enrolWith(t, s, nil)
		require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)
		require.Equal(t, []string{"caller_restricted", "replaced", "sessions_ended"}, answerKeys(t, body))
	})
	t.Run("delete", func(t *testing.T) {
		h, s, key := cloneHarness(t, 0)
		res, body := signInWithKey(t, h, s, key, 0)
		require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", body)
		keepLastCookies(s)
		gone := addSoftKey(t, h)
		res, body = s.send(t, http.MethodDelete, "/api/v1/me/passkeys/"+keyIDOf(t, h, gone.CredentialID).String(), nil)
		require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)
		require.Equal(t, []string{"caller_restricted", "sessions_ended"}, answerKeys(t, body))
	})
	t.Run("finish", func(t *testing.T) {
		h, cleanup := newHarness(t)
		defer cleanup()
		mfaOptionalForStaff(t, h)
		owner := staffPasswordLogin(t, h)
		res, body := registerKey(t, owner)
		require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)
		require.Equal(t, []string{"sessions_ended"}, answerKeys(t, body))
	})
}

// The first passkey answers 200 {sessions_ended}, the count of the other
// sessions it ended. A later passkey answers 200 with 0.
func TestFactorChange_FirstPasskeyAnswers200WithSessionsEnded(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	mfaOptionalForStaff(t, h)
	_ = staffPasswordLogin(t, h) // a password-only session the first passkey ends
	owner := staffPasswordLogin(t, h)

	res, body := registerKey(t, owner)
	require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)
	require.JSONEq(t, `{"sessions_ended":1}`, string(body))
	require.Equal(t, http.StatusOK, ticketsStatus(t, owner), "the caller lost access")

	res, body = registerKey(t, owner)
	require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)
	require.JSONEq(t, `{"sessions_ended":0}`, string(body))
}
