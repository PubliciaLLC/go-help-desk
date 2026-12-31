package server_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
)

// A sign-in that gets no turn is told to come back, and is not counted against
// the account: no password was checked. It waits user.CheckWait first.
func TestLogin_BusyIsNotAFailedAttempt(t *testing.T) {
	h, cleanup := newHarnessWithRateLimit(t, 3)
	defer cleanup()

	login := func() *http.Response {
		res := h.doUnauth(t, http.MethodPost, "/api/v1/auth/local/login",
			map[string]any{"email": "staff@test.local", "password": "wrong-password"})
		res.Body.Close()
		return res
	}

	free := h.userSvc.HoldSignInTurns()
	res := login()
	free()
	require.Equal(t, http.StatusServiceUnavailable, res.StatusCode)
	require.Equal(t, "5", res.Header.Get("Retry-After"))

	for i := 1; i <= 3; i++ {
		require.Equal(t, http.StatusUnauthorized, login().StatusCode, "attempt %d", i)
	}
}
