package server_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
)

// Logout whose session row cannot be deleted says so: 500 internal_error, and the
// cookie is cleared all the same. A 204 would tell the person the session ended
// when the server still holds it.
func TestLogout_ADeleteFaultIs500AndClearsTheCookie(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	login := h.doUnauth(t, http.MethodPost, "/api/v1/auth/local/login",
		map[string]any{"email": "staff@test.local", "password": "password"})
	defer login.Body.Close()
	require.Equal(t, http.StatusOK, login.StatusCode)
	var set *http.Cookie
	for _, c := range login.Cookies() {
		if c.Name == auth.SessionName {
			set = c
		}
	}
	require.NotNil(t, set, "login must set the session cookie")

	f := failStatement(h, "name: DeleteSession :execrows")
	log := captureLogs(t)
	res := h.doUnauthWithCookie(t, http.MethodPost, "/api/v1/auth/local/logout", set)
	body := readBody(t, res)
	requireInternal(t, res.StatusCode, body)
	require.Positive(t, f.hits)
	require.Contains(t, log.String(), "ending a session at logout failed")

	var cleared *http.Cookie
	for _, c := range res.Cookies() {
		if c.Name == auth.SessionName {
			cleared = c
		}
	}
	require.NotNil(t, cleared, "the deletion cookie is sent even when the row was not deleted")
	require.Less(t, cleared.MaxAge, 0)
}

// A session row that cannot be read at logout is a fault: the answer is not a
// 204 for a session the server never looked at, so it is 500. The cookie is
// expired all the same: the person asked to sign out, and the browser must
// forget the id. The row may still exist until it expires or is revoked.
func TestLogout_AReadFaultIs500AndExpiresTheCookie(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	login := h.doUnauth(t, http.MethodPost, "/api/v1/auth/local/login",
		map[string]any{"email": "staff@test.local", "password": "password"})
	defer login.Body.Close()
	require.Equal(t, http.StatusOK, login.StatusCode)
	var set *http.Cookie
	for _, c := range login.Cookies() {
		if c.Name == auth.SessionName {
			set = c
		}
	}
	require.NotNil(t, set)

	requireExpired := func(t *testing.T, cookies []*http.Cookie) {
		t.Helper()
		var cleared *http.Cookie
		for _, c := range cookies {
			if c.Name == auth.SessionName {
				cleared = c
			}
		}
		require.NotNil(t, cleared, "the cookie is expired even when the session row cannot be read")
		require.Less(t, cleared.MaxAge, 0)
	}

	f := failStatement(h, "name: GetSession :one")
	res := h.doUnauthWithCookie(t, http.MethodPost, "/api/v1/auth/local/logout", set)
	requireInternal(t, res.StatusCode, readBody(t, res))
	require.Positive(t, f.hits)
	requireExpired(t, res.Cookies())

	// With an API key present the middleware does not read the session, so the
	// read fault reaches the handler. It must expire the cookie the same way.
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/local/logout", nil)
	req.AddCookie(set)
	req.Header.Set("Authorization", "ApiKey "+h.apiKey)
	rr := httptest.NewRecorder()
	h.srv.ServeHTTP(rr, req)
	keyed := rr.Result()
	requireInternal(t, keyed.StatusCode, readBody(t, keyed))
	requireExpired(t, keyed.Cookies())
}
