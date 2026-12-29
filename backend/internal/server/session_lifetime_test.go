package server_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
)

// requireFullLifetime checks both halves of a signed-in session: the row and
// the cookie the browser was told to keep.
func requireFullLifetime(t *testing.T, s *session) {
	t.Helper()
	require.Greater(t, sessionLifetimeLeft(t, s.h, s.jar), 6*24*time.Hour, "session row")
	for _, c := range s.jar {
		if c.Name == auth.SessionName {
			require.Greater(t, c.MaxAge, int((6 * 24 * time.Hour).Seconds()), "cookie Max-Age")
			return
		}
	}
	t.Fatal("no session cookie")
}

// A passkey sign-in writes the session twice in one request: once half signed
// in, to take the challenge, and once complete. The complete one gets the full
// lifetime, not the few minutes the first had.
func TestSessionLifetime_APasskeySignInLastsSevenDays(t *testing.T) {
	h, s, key := cloneHarness(t, 5)
	res, body := signInWithKey(t, h, s, key, 6)
	require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", body)
	keepLastCookies(s)
	requireFullLifetime(t, s)
}

// The same shape, finishing the sign-in by registering the first passkey.
func TestSessionLifetime_ASignInFinishedByRegisteringAPasskeyLastsSevenDays(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	requirePasskeysFor(t, h, "staff")

	s, _ := loginAs(t, h, "staff@test.local")
	require.Less(t, sessionLifetimeLeft(t, h, s.jar), time.Hour, "owing a passkey is short-lived")

	res, body := registerKey(t, s)
	require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)
	keepLastCookies(s)
	requireFullLifetime(t, s)
}
