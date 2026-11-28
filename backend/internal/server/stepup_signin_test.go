package server_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/pquerna/otp/totp"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	authmw "github.com/publiciallc/go-help-desk/backend/internal/middleware"
)

// C-02: ProvedAt, the moment a session last proved who it is, is set by the
// sign-ins that prove it and carried, untouched, by every other rewrite.

// staleProof is a ProvedAt certainly outside auth.RecentAuthWindow.
func staleProof() time.Time { return time.Now().Add(-20 * time.Minute) }

// agedProof is a ProvedAt old enough to tell "carried" from "refreshed" and
// still inside the window. The enrolment routes will sit behind
// RequireRecentAuth (WP-R), so a test that drives them must not use a proof
// that route refuses: it would answer 403 the day that middleware lands.
func agedProof() time.Time { return time.Now().Add(-10 * time.Minute) }

// cookiesFrom is the cookie a sessionCookieFor Set-Cookie header sets.
func cookiesFrom(setCookie string) []*http.Cookie {
	return (&http.Response{Header: http.Header{"Set-Cookie": {setCookie}}}).Cookies()
}

// staleSessionFor is a signed-in session whose proof is staleProof old.
func (h *harness) staleSessionFor(t *testing.T, sd auth.SessionData) (*session, time.Time) {
	t.Helper()
	sd.ProvedAt = staleProof()
	return &session{h: h, jar: cookiesFrom(h.sessionCookieFor(t, sd))}, sd.ProvedAt
}

// agedSessionFor is a signed-in session whose proof is agedProof old: inside the
// window, so the enrolment routes accept it, and not fresh.
func (h *harness) agedSessionFor(t *testing.T, sd auth.SessionData) (*session, time.Time) {
	t.Helper()
	sd.ProvedAt = agedProof()
	return &session{h: h, jar: cookiesFrom(h.sessionCookieFor(t, sd))}, sd.ProvedAt
}

func requireJustNow(t *testing.T, at time.Time, msg string) {
	t.Helper()
	require.WithinDuration(t, time.Now(), at, 10*time.Second, msg)
}

func TestProvedAt_SetBySignIn(t *testing.T) {
	t.Run("a password sign-in", func(t *testing.T) {
		h, cleanup := newHarness(t)
		defer cleanup()
		s := staffPasswordLogin(t, h)
		sd := sessionFrom(t, h, s.jar)
		require.True(t, sd.MFAPassed)
		requireJustNow(t, sd.ProvedAt, "the password step proves who it is")
	})

	t.Run("a password sign-in that still owes a factor (the pending window never outlasts the proof)", func(t *testing.T) {
		h, cleanup := newHarness(t)
		defer cleanup()
		mfaOptionalForStaff(t, h) // enforced for administrators
		s := &session{h: h}
		res, body := s.send(t, http.MethodPost, "/api/v1/auth/local/login", map[string]any{
			"email": "admin@test.local", "password": "password",
		})
		require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)
		sd := sessionFrom(t, h, s.jar)
		require.False(t, sd.MFAPassed, "it owes the enrolment")
		requireJustNow(t, sd.ProvedAt, "set on the half-signed-in session too")
	})

	t.Run("a code from a factor the account already had, at sign-in", func(t *testing.T) {
		h, cleanup := newHarness(t)
		defer cleanup()
		secret := enrolTOTP(t, staffPasswordLogin(t, h))
		require.NoError(t, h.adminSvc.SetBool(context.Background(), admin.KeyMFAEnabled, true))
		require.NoError(t, h.adminSvc.SetRaw(context.Background(), admin.KeyMFAEnforcedRoles, []byte(`["staff"]`)))

		s := staffPasswordLogin(t, h)
		afterPassword := sessionFrom(t, h, s.jar)
		require.False(t, afterPassword.MFAPassed)
		time.Sleep(5 * time.Millisecond)

		code, err := totp.GenerateCode(secret, time.Now())
		require.NoError(t, err)
		res, body := s.send(t, http.MethodPost, "/api/v1/auth/local/mfa/verify", map[string]any{"code": code})
		require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", body)
		afterCode := sessionFrom(t, h, s.jar)
		require.True(t, afterCode.MFAPassed)
		require.True(t, afterCode.ProvedAt.After(afterPassword.ProvedAt), "the code is a proof of its own")
	})

	t.Run("a password change on the Account page", func(t *testing.T) {
		h, cleanup := newHarness(t)
		defer cleanup()
		s, stale := h.staleSessionFor(t, auth.SessionData{UserID: h.staffID, Role: user.RoleStaff, MFAPassed: true})
		res, body := s.send(t, http.MethodPatch, "/api/v1/me/password", map[string]any{
			"current_password": "password", "new_password": "a-better-password-1",
		})
		require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", body)
		sd := sessionFrom(t, h, s.jar)
		require.True(t, sd.ProvedAt.After(stale))
		requireJustNow(t, sd.ProvedAt, "it takes the current password, so it proves it")
	})

	t.Run("signup verification, which sets the password", func(t *testing.T) {
		h, cleanup := newHarness(t)
		defer cleanup()
		ctx := context.Background()
		require.NoError(t, h.adminSvc.SetBool(ctx, admin.KeySelfSignupEnabled, true))
		require.NoError(t, h.adminSvc.SetBool(ctx, admin.KeyOpenRegistrationEnabled, true))
		res := h.doUnauth(t, http.MethodPost, "/api/v1/auth/signup", map[string]any{"email": "newbie@signup.test"})
		res.Body.Close()
		require.Equal(t, http.StatusAccepted, res.StatusCode)
		res = h.doUnauth(t, http.MethodPost, "/api/v1/auth/verify-email", map[string]any{
			"token": h.verifyMail.latest(t), "display_name": "Newbie", "password": "newbie-chooses-this",
		})
		res.Body.Close()
		require.Equal(t, http.StatusOK, res.StatusCode)
		requireJustNow(t, sessionFrom(t, h, res.Cookies()).ProvedAt, "the person has just chosen a password")
	})
}

func TestReauth_MFAVerifyMidSessionRefreshesProvedAt(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	secret := enrolTOTP(t, staffPasswordLogin(t, h))

	s, stale := h.staleSessionFor(t, auth.SessionData{
		UserID: h.staffID, Role: user.RoleStaff, MFAPassed: true, FactorVerified: true,
	})
	code, err := totp.GenerateCode(secret, time.Now())
	require.NoError(t, err)
	res, body := s.send(t, http.MethodPost, "/api/v1/auth/local/mfa/verify", map[string]any{"code": code})
	require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", body)

	sd := sessionFrom(t, h, s.jar)
	require.True(t, sd.ProvedAt.After(stale))
	requireJustNow(t, sd.ProvedAt, "a code from the account's own factor is the Account page's way to prove it again")
}

// The B1 chain: a borrowed session with no proof enrols its own authenticator
// and would otherwise walk away with a fresh one. Enrolment confirms, it does
// not prove.
func TestProvedAt_EnrolmentNeverRefreshesIt(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	mfaOptionalForStaff(t, h)

	s, stale := h.agedSessionFor(t, auth.SessionData{UserID: h.staffID, Role: user.RoleStaff, MFAPassed: true})
	enrolTOTP(t, s)

	sd := sessionFrom(t, h, s.jar)
	require.True(t, sd.FactorVerified, "the factor was enrolled")
	require.True(t, sd.ProvedAt.Equal(stale), "enrolling a factor carries the earlier proof; it was %v, want %v", sd.ProvedAt, stale)
}

// Every rewrite of a session that is not a proof leaves ProvedAt as it found
// it. Each subtest is one rewrite site.
func TestProvedAt_CarriedByEveryRewrite(t *testing.T) {
	// The enrolment routes will ask for a recent proof, so these use one that is
	// old (to tell carried from refreshed) but inside the window.
	newStale := func(t *testing.T) (*harness, *session, time.Time, func()) {
		h, cleanup := newHarness(t)
		s, stale := h.agedSessionFor(t, auth.SessionData{UserID: h.staffID, Role: user.RoleStaff, MFAPassed: true})
		return h, s, stale, cleanup
	}
	carried := func(t *testing.T, h *harness, s *session, stale time.Time) {
		t.Helper()
		sd := sessionFrom(t, h, s.jar)
		require.True(t, sd.ProvedAt.Equal(stale), "ProvedAt changed from %v to %v", stale, sd.ProvedAt)
	}

	t.Run("starting TOTP enrolment (stages the secret)", func(t *testing.T) {
		h, s, stale, cleanup := newStale(t)
		defer cleanup()
		res, body := s.send(t, http.MethodPost, "/api/v1/me/mfa/enroll", nil)
		require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)
		carried(t, h, s, stale)
	})

	t.Run("starting a passkey registration (stages the challenge)", func(t *testing.T) {
		h, s, stale, cleanup := newStale(t)
		defer cleanup()
		res, body := s.send(t, http.MethodPost, "/api/v1/me/passkeys/register/start", nil)
		require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)
		carried(t, h, s, stale)
	})

	t.Run("finishing a passkey registration that has nothing staged (takes the challenge)", func(t *testing.T) {
		h, s, stale, cleanup := newStale(t)
		defer cleanup()
		res, _ := s.send(t, http.MethodPost, "/api/v1/me/passkeys/register/finish", map[string]any{})
		require.GreaterOrEqual(t, res.StatusCode, 400)
		carried(t, h, s, stale)
	})

	t.Run("the OIDC login start, which adds state to the visitor's session", func(t *testing.T) {
		oh, cleanup := newOIDCHarness(t)
		defer cleanup()
		s, stale := oh.staleSessionFor(t, auth.SessionData{UserID: oh.staffID, Role: user.RoleStaff, MFAPassed: true})
		res := oh.rawGet(t, "/api/v1/auth/oidc/login", s.jar)
		res.Body.Close()
		require.Equal(t, http.StatusFound, res.StatusCode)
		carried(t, oh.harness, &session{h: oh.harness, jar: res.Cookies()}, stale)
	})

	t.Run("a failed OIDC callback, which clears the spent state", func(t *testing.T) {
		oh, cleanup := newOIDCHarness(t)
		defer cleanup()
		s, stale := oh.staleSessionFor(t, auth.SessionData{UserID: oh.staffID, Role: user.RoleStaff, MFAPassed: true})
		state, cookies := oh.startOIDCLogin(t, s.jar)
		res := oh.callback(t, map[string][]string{"state": {state}, "error": {"access_denied"}}, cookies)
		res.Body.Close()
		require.Equal(t, http.StatusSeeOther, res.StatusCode)
		carried(t, oh.harness, &session{h: oh.harness, jar: res.Cookies()}, stale)
	})
}

// The session an install holds after the upgrade has no ProvedAt. It stays
// signed in, has no proof (so step-up asks once), and POST /me/reauth is the
// way out.
func TestProvedAt_SessionSavedBeforeTheUpgrade(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	s := &session{h: h, jar: cookiesFrom(h.legacySessionCookieFor(t, auth.SessionData{
		UserID: h.staffID, Role: user.RoleStaff, MFAPassed: true,
	}))}

	sd := sessionFrom(t, h, s.jar)
	require.True(t, sd.ProvedAt.IsZero(), "the helper wrote it exactly as given")
	require.False(t, authmw.RecentAuth(&authmw.Actor{ProvedAt: sd.ProvedAt}, time.Now()), "a zero ProvedAt is stale")

	res, body := s.send(t, http.MethodGet, "/api/v1/me", nil)
	require.Equal(t, http.StatusOK, res.StatusCode, "nobody is signed out by the upgrade: %s", body)

	res, body = s.send(t, http.MethodPost, reauthPath, map[string]any{"password": "password"})
	require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", body)
	requireJustNow(t, sessionFrom(t, h, s.jar).ProvedAt, "confirming it is them ends the asking")
}
