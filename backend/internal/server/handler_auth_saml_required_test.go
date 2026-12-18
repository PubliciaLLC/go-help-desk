package server_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
)

// Under saml_enabled a non-administrator cannot sign in with a password, so a
// right password for them must not be told apart from a wrong one (S-19): the
// same status, the same body, no session, and the same count against the
// address's budget.

func TestLogin_SAMLRequired_RightPasswordAnswersLikeAWrongOne(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	require.NoError(t, h.adminSvc.SetBool(context.Background(), admin.KeySAMLEnabled, true))
	s := &session{h: h}

	post := func(password string) (*http.Response, []byte) {
		return s.send(t, http.MethodPost, "/api/v1/auth/local/login",
			map[string]any{"email": "staff@test.local", "password": password})
	}

	rightRes, rightBody := post("password")
	wrongRes, wrongBody := post("not it")

	require.Equal(t, http.StatusUnauthorized, rightRes.StatusCode, "%s", rightBody)
	require.Equal(t, http.StatusUnauthorized, wrongRes.StatusCode, "%s", wrongBody)
	require.Equal(t, string(wrongBody), string(rightBody), "a right password must answer byte for byte as a wrong one")
	require.Contains(t, string(rightBody), "invalid_credentials")
	require.NotContains(t, string(rightBody), "saml_required")
	require.NotContains(t, string(rightBody), "password_reset_required")
	require.Empty(t, rightRes.Cookies(), "a refused sign-in must not start a session")
	require.Equal(t, wrongRes.Header.Get("Content-Type"), rightRes.Header.Get("Content-Type"))
}

func TestLogin_SAMLRequired_RightPasswordIsCounted(t *testing.T) {
	h, cleanup := newHarnessWithRateLimit(t, 3)
	defer cleanup()
	require.NoError(t, h.adminSvc.SetBool(context.Background(), admin.KeySAMLEnabled, true))
	s := &session{h: h}

	post := func(password string) int {
		res, _ := s.send(t, http.MethodPost, "/api/v1/auth/local/login",
			map[string]any{"email": "staff@test.local", "password": password})
		return res.StatusCode
	}

	for i := 1; i <= 3; i++ {
		require.Equal(t, http.StatusUnauthorized, post("password"), "right password, attempt %d", i)
	}
	require.Equal(t, http.StatusTooManyRequests, post("password"),
		"the right password for a SAML-only account spends the same budget as a wrong one")
	require.Equal(t, http.StatusTooManyRequests, post("not it"),
		"the budget is shared: a wrong password is refused too")
}

func TestLogin_SAMLRequired_AdministratorStillSignsIn(t *testing.T) {
	h, cleanup := newHarnessWithRateLimit(t, 3)
	defer cleanup()
	require.NoError(t, h.adminSvc.SetBool(context.Background(), admin.KeySAMLEnabled, true))
	s := &session{h: h}

	for i := 1; i <= 3; i++ {
		res, _ := s.send(t, http.MethodPost, "/api/v1/auth/local/login",
			map[string]any{"email": "admin@test.local", "password": "not it"})
		require.Equal(t, http.StatusUnauthorized, res.StatusCode, "wrong guess %d", i)
	}
	res, body := s.send(t, http.MethodPost, "/api/v1/auth/local/login",
		map[string]any{"email": "admin@test.local", "password": "password"})
	require.Equal(t, http.StatusOK, res.StatusCode, "an administrator keeps the password as a way in: %s", body)
}
