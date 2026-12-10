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

// A session row that cannot be read at logout is the same fault: the answer is
// not a 204 for a session the server never looked at. It is answered before the
// handler runs, so the cookie is left as it was: nothing was ended to clear it.
func TestLogout_AReadFaultIs500(t *testing.T) {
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

	f := failStatement(h, "name: GetSession :one")
	res := h.doUnauthWithCookie(t, http.MethodPost, "/api/v1/auth/local/logout", set)
	requireInternal(t, res.StatusCode, readBody(t, res))
	require.Positive(t, f.hits)

	for _, c := range res.Cookies() {
		require.NotEqual(t, auth.SessionName, c.Name, "a read fault leaves the cookie alone: it is not cleared")
	}

	// With an API key present the middleware does not read the session, so the
	// read fault reaches the handler. It must still leave the cookie alone.
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/local/logout", nil)
	req.AddCookie(set)
	req.Header.Set("Authorization", "ApiKey "+h.apiKey)
	rr := httptest.NewRecorder()
	h.srv.ServeHTTP(rr, req)
	keyed := rr.Result()
	requireInternal(t, keyed.StatusCode, readBody(t, keyed))
	for _, c := range keyed.Cookies() {
		require.NotEqual(t, auth.SessionName, c.Name, "a read fault with an API key still leaves the cookie alone")
	}
}
