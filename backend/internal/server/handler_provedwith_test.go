package server_test

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/pquerna/otp/totp"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/webauthn"
)

// ProvedWith records which factor a session's holder last proved. Each
// sign-in and enrolment writer sets it, and a password change carries it. The
// tests drive each real route and read the stored session back.

// storedProvedWith is the ProvedWith of the session behind s's cookie.
func storedProvedWith(t *testing.T, s *session) auth.SessionData {
	t.Helper()
	_, sd, ok := storedSession(t, s)
	require.True(t, ok, "no stored session behind the cookie")
	return sd
}

func staffSecret(t *testing.T, h *harness) string {
	t.Helper()
	u, err := h.userSvc.GetByID(context.Background(), h.staffID)
	require.NoError(t, err)
	return u.MFASecret
}

func staffPasskeyIDs(t *testing.T, h *harness) []uuid.UUID {
	t.Helper()
	creds, err := h.passkeyStore.ListByUser(context.Background(), h.staffID)
	require.NoError(t, err)
	ids := make([]uuid.UUID, 0, len(creds))
	for _, c := range creds {
		ids = append(ids, c.ID)
	}
	require.NotEmpty(t, ids)
	return ids
}

func TestProvedWith_PasswordSignIn(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	s := staffPasswordLogin(t, h)
	require.Equal(t, "password", storedProvedWith(t, s).ProvedWith)
}

func TestProvedWith_TOTPVerifyAtSignIn(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	s := pendingSession(t, h, true)
	require.Equal(t, "password", storedProvedWith(t, s).ProvedWith, "the pending session has the password step only")

	secret := staffSecret(t, h)
	code, err := totp.GenerateCode(secret, time.Now())
	require.NoError(t, err)
	res, body := s.send(t, http.MethodPost, "/api/v1/auth/local/mfa/verify", map[string]any{"code": code})
	require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", body)

	require.Equal(t, "totp:"+auth.TOTPFingerprint(secret), storedProvedWith(t, s).ProvedWith)
}

func TestProvedWith_TOTPEnrolment(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	mfaOptionalForStaff(t, h)

	s := staffPasswordLogin(t, h)
	secret := enrolTOTP(t, s)
	require.Equal(t, "totp:"+auth.TOTPFingerprint(secret), storedProvedWith(t, s).ProvedWith)
}

func TestProvedWith_PasskeySignIn(t *testing.T) {
	h, s, key := cloneHarness(t, 0)

	res, body := signInWithKey(t, h, s, key, 1)
	require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", body)
	keepLastCookies(s)

	ids := staffPasskeyIDs(t, h)
	require.Equal(t, "passkey:"+ids[0].String(), storedProvedWith(t, s).ProvedWith)
}

func TestProvedWith_PasskeyRegistration(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	mfaOptionalForStaff(t, h)

	s := staffPasswordLogin(t, h)
	res, body := registerKey(t, s)
	require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)

	ids := staffPasskeyIDs(t, h)
	require.Equal(t, "passkey:"+ids[0].String(), storedProvedWith(t, s).ProvedWith)
}

func TestProvedWith_SSOSignIn(t *testing.T) {
	oh, cleanup := newOIDCHarness(t)
	defer cleanup()

	cookies := oh.signedInViaOIDC(t)
	require.Equal(t, "sso", sessionFrom(t, oh.harness, cookies).ProvedWith)
}

// The key is registered before the row id is read back. If that read fails,
// registration still succeeds (204), the key is written, and the session keeps
// the ProvedWith it had rather than naming a credential it cannot identify.
func TestProvedWith_PasskeyRegistrationSurvivesFailedLookup(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	mfaOptionalForStaff(t, h)
	h.srv.SetPasskeyStoreForTest(lookupFailingStore{Store: h.passkeyStore})

	s := staffPasswordLogin(t, h)
	res, body := registerKey(t, s)
	require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)
	require.Len(t, staffPasskeyIDs(t, h), 1, "the key must be registered")
	require.Equal(t, "password", storedProvedWith(t, s).ProvedWith)
}

// lookupFailingStore fails the read-back by credential id, and nothing else.
type lookupFailingStore struct {
	webauthn.Store
}

func (lookupFailingStore) GetByCredentialID(context.Context, []byte) (webauthn.Credential, error) {
	return webauthn.Credential{}, errors.New("lookup unavailable")
}

func TestProvedWith_Signup(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	h.openSignup(t)

	h.signupFor(t, "pat@signup.test")
	link := h.verifyMail.latest(t)
	res := h.doUnauth(t, http.MethodPost, "/api/v1/auth/verify-email",
		map[string]any{"token": link, "display_name": "Pat", "password": "pat-long-password"})
	defer res.Body.Close()
	require.Equal(t, http.StatusOK, res.StatusCode)

	require.Equal(t, "password", sessionFrom(t, h, res.Cookies()).ProvedWith)
}

// A password change ends every session and hands the caller a new one. It
// must keep the factor the caller proved, or the session would look as if it
// had proved nothing and be restricted at load.
func TestProvedWith_PasswordChangeCarriesTheProof(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	s := pendingSession(t, h, true)
	secret := staffSecret(t, h)
	code, err := totp.GenerateCode(secret, time.Now())
	require.NoError(t, err)
	res, body := s.send(t, http.MethodPost, "/api/v1/auth/local/mfa/verify", map[string]any{"code": code})
	require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", body)
	want := "totp:" + auth.TOTPFingerprint(secret)
	require.Equal(t, want, storedProvedWith(t, s).ProvedWith)

	res, body = s.send(t, http.MethodPatch, "/api/v1/me/password", map[string]any{
		"current_password": "password",
		"new_password":     "staff-new-long-password",
	})
	require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", body)

	sd := storedProvedWith(t, s)
	require.Equal(t, want, sd.ProvedWith)
	require.True(t, sd.FactorVerified)
}
