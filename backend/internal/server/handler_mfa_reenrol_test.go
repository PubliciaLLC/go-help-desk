package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/pquerna/otp/totp"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
)

// These tests pin the fix for a full MFA bypass.
//
// MFA enrolment overwrites the stored TOTP secret and returns the new one to
// the caller, and the enrolment route sits outside RequireMFA on purpose — a
// user compelled to enrol has not passed a challenge yet and must still be able
// to finish. Before the fix, EnrollMFA did not distinguish "has not enrolled"
// from "is already protected", so an attacker holding only the victim's
// PASSWORD could log in, re-enrol, and verify with a code of their own making.
// Verified by running the attack end to end: enrol returned 200 with a fresh
// secret, verify returned 204, and /me behind RequireMFA returned 200.
//
// The first test is that attack, and it must fail at the enrolment step.

// session drives a cookie-carrying conversation with the server, the way a
// browser (or an attacker) would.
type session struct {
	h   *harness
	jar []*http.Cookie
}

func (s *session) send(t *testing.T, method, path string, body any) (*http.Response, []byte) {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		require.NoError(t, json.NewEncoder(&buf).Encode(body))
	}
	req := httptest.NewRequest(method, path, &buf)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for _, c := range s.jar {
		req.AddCookie(c)
	}
	rr := httptest.NewRecorder()
	s.h.srv.ServeHTTP(rr, req)
	res := rr.Result()
	if cs := res.Cookies(); len(cs) > 0 {
		s.jar = lastOfEachName(cs)
	}
	b, _ := io.ReadAll(res.Body)
	res.Body.Close()
	return res, b
}

// lastOfEachName keeps, of the cookies a response set, the last one of each
// name, as a browser does: a handler that rewrites the session twice in one
// request (a passkey ceremony's finish) sends two, and only the second names a
// session that still exists.
func lastOfEachName(cs []*http.Cookie) []*http.Cookie {
	var out []*http.Cookie
	at := map[string]int{}
	for _, c := range cs {
		if i, ok := at[c.Name]; ok {
			out[i] = c
			continue
		}
		at[c.Name] = len(out)
		out = append(out, c)
	}
	return out
}

// sendWithHeaders is send with extra request headers.
func (s *session) sendWithHeaders(t *testing.T, method, path string, body any, headers map[string]string) (*http.Response, []byte) {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		require.NoError(t, json.NewEncoder(&buf).Encode(body))
	}
	req := httptest.NewRequest(method, path, &buf)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	for _, c := range s.jar {
		req.AddCookie(c)
	}
	rr := httptest.NewRecorder()
	s.h.srv.ServeHTTP(rr, req)
	res := rr.Result()
	if cs := res.Cookies(); len(cs) > 0 {
		s.jar = lastOfEachName(cs)
	}
	b, _ := io.ReadAll(res.Body)
	res.Body.Close()
	return res, b
}

func mfaProtectedStaff(t *testing.T, h *harness) {
	t.Helper()
	ctx := context.Background()
	require.NoError(t, h.adminSvc.SetBool(ctx, admin.KeyMFAEnabled, true))
	require.NoError(t, h.adminSvc.SetRaw(ctx, admin.KeyMFAEnforcedRoles, []byte(`["staff","admin"]`)))
	enrollMFA(t, ctx, h.userSvc, h.staffID)
}

func TestMFA_PasswordAloneCannotReEnrol(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	mfaProtectedStaff(t, h)

	s := &session{h: h}

	// The attacker has the password and nothing else.
	res, body := s.send(t, http.MethodPost, "/api/v1/auth/local/login", map[string]any{
		"email": "staff@test.local", "password": "password",
	})
	require.Equal(t, http.StatusOK, res.StatusCode)
	var login map[string]any
	require.NoError(t, json.Unmarshal(body, &login))
	require.True(t, login["mfa_needed"].(bool), "precondition: the account is MFA-protected")

	// The bypass: re-enrol from a session that has not passed the challenge.
	res, body = s.send(t, http.MethodPost, "/api/v1/me/mfa/enroll", nil)
	require.Equal(t, http.StatusForbidden, res.StatusCode,
		"re-enrolment from an MFA-unverified session must be refused; got body %s", body)
	require.NotContains(t, string(body), "secret",
		"the response must not hand out a TOTP secret")

	// And the session must still be locked out of MFA-protected routes.
	res, _ = s.send(t, http.MethodGet, "/api/v1/me", nil)
	require.NotEqual(t, http.StatusOK, res.StatusCode,
		"a password-only session must not reach an MFA-protected endpoint")
}

// The victim's existing authenticator must keep working — a refused attack that
// still rotated the secret would lock the victim out, which is most of the harm.
func TestMFA_RefusedReEnrolmentLeavesTheSecretIntact(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	mfaProtectedStaff(t, h)

	before, err := h.userSvc.GetByID(ctx, h.staffID)
	require.NoError(t, err)

	s := &session{h: h}
	s.send(t, http.MethodPost, "/api/v1/auth/local/login", map[string]any{
		"email": "staff@test.local", "password": "password",
	})
	s.send(t, http.MethodPost, "/api/v1/me/mfa/enroll", nil)

	after, err := h.userSvc.GetByID(ctx, h.staffID)
	require.NoError(t, err)
	require.Equal(t, before.MFASecret, after.MFASecret,
		"a refused re-enrolment must not rotate the victim's secret")
	require.True(t, after.MFAEnabled)
}

// The legitimate path must survive the fix: someone who still holds their
// current authenticator can move to a new one without an administrator.
func TestMFA_HolderOfCurrentAuthenticatorCanRotate(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	mfaProtectedStaff(t, h)

	original, err := h.userSvc.GetByID(ctx, h.staffID)
	require.NoError(t, err)

	s := &session{h: h}
	s.send(t, http.MethodPost, "/api/v1/auth/local/login", map[string]any{
		"email": "staff@test.local", "password": "password",
	})

	// Pass the challenge with the CURRENT authenticator.
	code, err := totp.GenerateCode(original.MFASecret, time.Now())
	require.NoError(t, err)
	res, body := s.send(t, http.MethodPost, "/api/v1/auth/local/mfa/verify", map[string]any{"code": code})
	require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", body)

	// Now rotating to a new authenticator is allowed.
	res, body = s.send(t, http.MethodPost, "/api/v1/me/mfa/enroll", nil)
	require.Equal(t, http.StatusOK, res.StatusCode,
		"a fully verified user must still be able to rotate authenticators; body %s", body)

	var enroll map[string]string
	require.NoError(t, json.Unmarshal(body, &enroll))
	require.NotEmpty(t, enroll["secret"])
	require.NotEqual(t, original.MFASecret, enroll["secret"], "rotation must issue a new secret")
}

// Starting enrolment must not destroy the authenticator the user is still
// using.
//
// EnrollMFA wrote the new secret to the user row while MFAEnabled stayed true,
// so merely opening the rotate-authenticator screen and closing it locked the
// user out: their real authenticator stopped working and only an administrator
// could restore it — and a sole administrator had no one to ask. The test above
// stops at "a new secret was returned" and never checks the old one still works,
// which is why this shipped.
func TestMFA_AbandonedEnrolmentLeavesTheCurrentAuthenticatorWorking(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	mfaProtectedStaff(t, h)

	original, err := h.userSvc.GetByID(ctx, h.staffID)
	require.NoError(t, err)

	s := &session{h: h}
	s.send(t, http.MethodPost, "/api/v1/auth/local/login", map[string]any{
		"email": "staff@test.local", "password": "password",
	})
	code, err := totp.GenerateCode(original.MFASecret, time.Now())
	require.NoError(t, err)
	res, _ := s.send(t, http.MethodPost, "/api/v1/auth/local/mfa/verify", map[string]any{"code": code})
	require.Equal(t, http.StatusNoContent, res.StatusCode)

	// Start enrolment and then walk away — no confirm.
	res, body := s.send(t, http.MethodPost, "/api/v1/me/mfa/enroll", nil)
	require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)
	var enroll map[string]string
	require.NoError(t, json.Unmarshal(body, &enroll))
	require.NotEqual(t, original.MFASecret, enroll["secret"])

	// The stored secret is untouched.
	after, err := h.userSvc.GetByID(ctx, h.staffID)
	require.NoError(t, err)
	require.Equal(t, original.MFASecret, after.MFASecret,
		"an unconfirmed secret must not replace the one in use")

	// And the real proof: the original authenticator still logs in.
	s2 := &session{h: h}
	s2.send(t, http.MethodPost, "/api/v1/auth/local/login", map[string]any{
		"email": "staff@test.local", "password": "password",
	})
	code, err = totp.GenerateCode(original.MFASecret, time.Now())
	require.NoError(t, err)
	res, body = s2.send(t, http.MethodPost, "/api/v1/auth/local/mfa/verify", map[string]any{"code": code})
	require.Equal(t, http.StatusNoContent, res.StatusCode,
		"the authenticator the user still holds must keep working; body: %s", body)
}

// Confirming with the staged secret completes the rotation — a fix that simply
// never saved anything would pass the test above.
func TestMFA_ConfirmingCompletesTheRotation(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	mfaProtectedStaff(t, h)

	original, err := h.userSvc.GetByID(ctx, h.staffID)
	require.NoError(t, err)

	s := &session{h: h}
	s.send(t, http.MethodPost, "/api/v1/auth/local/login", map[string]any{
		"email": "staff@test.local", "password": "password",
	})
	code, err := totp.GenerateCode(original.MFASecret, time.Now())
	require.NoError(t, err)
	s.send(t, http.MethodPost, "/api/v1/auth/local/mfa/verify", map[string]any{"code": code})

	res, body := s.send(t, http.MethodPost, "/api/v1/me/mfa/enroll", nil)
	require.Equal(t, http.StatusOK, res.StatusCode)
	var enroll map[string]string
	require.NoError(t, json.Unmarshal(body, &enroll))

	newCode, err := totp.GenerateCode(enroll["secret"], time.Now())
	require.NoError(t, err)
	res, body = s.send(t, http.MethodPost, "/api/v1/me/mfa/enroll/confirm",
		map[string]any{"code": newCode})
	require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", body)

	after, err := h.userSvc.GetByID(ctx, h.staffID)
	require.NoError(t, err)
	require.Equal(t, enroll["secret"], after.MFASecret, "confirming must adopt the new secret")
	require.True(t, after.MFAEnabled)
}

// #327: a time-of-check/time-of-use hole. handleMFAEnrollConfirm never
// re-ran requireFactorOrFirstEnrolment, so it only mattered whether the
// account was unprotected when enrolment was STAGED, not when it was
// CONFIRMED. An attacker who knows the password stages a secret while the
// account is still unprotected, waits for the legitimate owner to enrol and
// confirm their own, and then confirms with the stale staged secret —
// silently overwriting the victim's.
//
// This is the attack from the issue, reproduced end to end: it must be
// refused at the attacker's confirm, and the victim's secret must survive.
func TestMFA_ConfirmCannotOverwriteAFactorAddedDuringEnrollment(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	require.NoError(t, h.adminSvc.SetBool(ctx, admin.KeyMFAEnabled, true))
	require.NoError(t, h.adminSvc.SetRaw(ctx, admin.KeyMFAEnforcedRoles, []byte(`["staff","admin"]`)))

	// The account has no factor yet, so logging in with just the password
	// succeeds (mfa_enrollment_needed, not mfa_needed) for anyone who knows
	// it — attacker included.
	attacker := &session{h: h}
	res, _ := attacker.send(t, http.MethodPost, "/api/v1/auth/local/login", map[string]any{
		"email": "staff@test.local", "password": "password",
	})
	require.Equal(t, http.StatusOK, res.StatusCode)

	// The attacker stages a secret of their own while the account is still
	// unprotected — this step is legitimately allowed; nothing tells
	// enrolment apart from the owner enrolling at this point.
	res, body := attacker.send(t, http.MethodPost, "/api/v1/me/mfa/enroll", nil)
	require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)
	var staged map[string]string
	require.NoError(t, json.Unmarshal(body, &staged))

	// The legitimate owner, in a separate session, enrols and confirms
	// their own secret.
	victim := &session{h: h}
	victim.send(t, http.MethodPost, "/api/v1/auth/local/login", map[string]any{
		"email": "staff@test.local", "password": "password",
	})
	res, body = victim.send(t, http.MethodPost, "/api/v1/me/mfa/enroll", nil)
	require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)
	var victimEnroll map[string]string
	require.NoError(t, json.Unmarshal(body, &victimEnroll))

	victimCode, err := totp.GenerateCode(victimEnroll["secret"], time.Now())
	require.NoError(t, err)
	res, body = victim.send(t, http.MethodPost, "/api/v1/me/mfa/enroll/confirm",
		map[string]any{"code": victimCode})
	require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", body)

	// The attacker now confirms with the secret staged before the account
	// had any factor. Without a re-check at confirm time, this silently
	// adopts the attacker's secret and locks the victim out.
	attackerCode, err := totp.GenerateCode(staged["secret"], time.Now())
	require.NoError(t, err)
	res, body = attacker.send(t, http.MethodPost, "/api/v1/me/mfa/enroll/confirm",
		map[string]any{"code": attackerCode})
	// 401, not 403: since #333 the victim's confirm ends every other session,
	// so the attacker's is gone before the confirm-time re-check is reached.
	// That re-check is pinned on its own by
	// TestMFA_ConfirmReChecksEvenWhenTheSessionSurvives.
	require.Equal(t, http.StatusUnauthorized, res.StatusCode,
		"the attacker's session should have ended when the victim enrolled; got body %s", body)

	// The victim's secret must still be the one in the database, and still
	// work for signing in.
	after, err := h.userSvc.GetByID(ctx, h.staffID)
	require.NoError(t, err)
	require.Equal(t, victimEnroll["secret"], after.MFASecret,
		"the attacker's refused confirm must not have overwritten the victim's secret")

	victim2 := &session{h: h}
	victim2.send(t, http.MethodPost, "/api/v1/auth/local/login", map[string]any{
		"email": "staff@test.local", "password": "password",
	})
	code, err := totp.GenerateCode(victimEnroll["secret"], time.Now())
	require.NoError(t, err)
	res, body = victim2.send(t, http.MethodPost, "/api/v1/auth/local/mfa/verify", map[string]any{"code": code})
	require.Equal(t, http.StatusNoContent, res.StatusCode,
		"the victim's own authenticator must keep working; body: %s", body)
}
