package server_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

const revokePath = "/api/v1/me/sessions/revoke"

// POST /me/sessions/revoke is "sign out everywhere": every session of the
// caller ends, this one included, and API keys are not touched (C-02, R-15).

func TestRevokeMySessions_EndsEverySessionIncludingThisOne(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	sd := auth.SessionData{UserID: h.staffID, Role: user.RoleStaff, MFAPassed: true}
	here := &session{h: h, jar: cookiesFrom(h.sessionCookieFor(t, sd))}
	elsewhere := cookiesFrom(h.sessionCookieFor(t, sd))
	other := cookiesFrom(h.sessionCookieFor(t, auth.SessionData{UserID: h.adminID, Role: user.RoleAdmin, MFAPassed: true}))
	require.Equal(t, http.StatusOK, meStatus(t, h, elsewhere), "precondition")

	res, body := here.send(t, http.MethodPost, revokePath, nil)
	require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", body)

	// The caller's cookie is expired, as handleLogout does.
	var expired bool
	for _, c := range res.Cookies() {
		if c.Name == auth.SessionName && c.MaxAge < 0 {
			expired = true
		}
	}
	require.True(t, expired, "the response must expire this session's cookie")

	require.Equal(t, http.StatusUnauthorized, meStatus(t, h, elsewhere), "another session of the account is gone")
	require.Equal(t, http.StatusOK, meStatus(t, h, other), "somebody else's session is untouched")
}

func TestRevokeMySessions_ReplayingTheCallersOwnCookieFails(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	cookie := cookiesFrom(h.sessionCookieFor(t, auth.SessionData{UserID: h.staffID, Role: user.RoleStaff, MFAPassed: true}))
	res, body := (&session{h: h, jar: cookie}).send(t, http.MethodPost, revokePath, nil)
	require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", body)
	// The server side is gone, not just the cookie: replaying the old one fails.
	require.Equal(t, http.StatusUnauthorized, meStatus(t, h, cookie))
}

func TestRevokeMySessions_KeysAreUntouched(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	u, token, _ := h.staffWithKey(t)
	s := &session{h: h, jar: cookiesFrom(h.sessionCookieFor(t, auth.SessionData{UserID: u.ID, Role: user.RoleStaff, MFAPassed: true}))}

	res, body := s.send(t, http.MethodPost, revokePath, nil)
	require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", body)
	require.Equal(t, http.StatusOK, requestWithKey(t, h, token, "/api/v1/tickets").StatusCode,
		"signing out everywhere ends sessions; a key the person made for a script keeps working")
	// And the listing still shows it.
	var n int
	require.NoError(t, h.tx.QueryRow(`SELECT count(*) FROM api_keys WHERE user_id = $1`, u.ID).Scan(&n))
	require.Equal(t, 1, n)
}

// The body is optional since H6 (the "Also disconnect connected apps" box): the
// SPA sends none, and axios drops the Content-Type with it, so an empty body is
// as it always was. A body is held to the rules of every other JSON route.
func TestRevokeMySessions_TakesAnOptionalBody(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	sd := auth.SessionData{UserID: h.staffID, Role: user.RoleStaff, MFAPassed: true}
	for name, tc := range map[string]struct {
		mk   func() *http.Request
		want int
	}{
		"no body, no content type": {func() *http.Request { return httptest.NewRequest(http.MethodPost, revokePath, nil) }, http.StatusNoContent},
		"a JSON body with the box": {func() *http.Request {
			r := httptest.NewRequest(http.MethodPost, revokePath, strings.NewReader(`{"disconnect_apps":false}`))
			r.Header.Set("Content-Type", "application/json")
			return r
		}, http.StatusNoContent},
		"a body of another type": {func() *http.Request {
			r := httptest.NewRequest(http.MethodPost, revokePath, strings.NewReader("x=1"))
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			return r
		}, http.StatusUnsupportedMediaType},
		"a member nobody reads": {func() *http.Request {
			r := httptest.NewRequest(http.MethodPost, revokePath, strings.NewReader(`{"anything":true}`))
			r.Header.Set("Content-Type", "application/json")
			return r
		}, http.StatusBadRequest},
	} {
		t.Run(name, func(t *testing.T) {
			req := tc.mk()
			req.Header.Set("Cookie", h.sessionCookieFor(t, sd))
			rr := httptest.NewRecorder()
			h.srv.ServeHTTP(rr, req)
			require.Equal(t, tc.want, rr.Code, "body: %s", rr.Body.String())
		})
	}
}

func TestRevokeMySessions_NeedsNoFreshProof(t *testing.T) {
	// A session that cannot prove itself must still be able to leave.
	h, cleanup := newHarness(t)
	defer cleanup()
	s, _ := h.staleSessionFor(t, auth.SessionData{UserID: h.staffID, Role: user.RoleStaff, MFAPassed: true})
	res, body := s.send(t, http.MethodPost, revokePath, nil)
	require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", body)
}

func TestRevokeMySessions_EveryRoleMayLeave(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	for name, sd := range map[string]auth.SessionData{
		"requester": {UserID: h.userID, Role: user.RoleUser, MFAPassed: true},
		"admin":     {UserID: h.adminID, Role: user.RoleAdmin, MFAPassed: true},
	} {
		t.Run(name, func(t *testing.T) {
			s := &session{h: h, jar: cookiesFrom(h.sessionCookieFor(t, sd))}
			res, body := s.send(t, http.MethodPost, revokePath, nil)
			require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", body)
		})
	}
}

func TestRevokeMySessions_RefusedToMachinesAndToHalfSignedIn(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	_, token, _ := h.staffWithKey(t)

	res := withKey(t, h, token, http.MethodPost, revokePath, nil)
	body := readAll(t, res)
	require.Equal(t, http.StatusForbidden, res.StatusCode)
	require.Equal(t, "session_required", errCodeOf(t, body), "a key cannot sign its owner out")

	res = h.doUnauth(t, http.MethodPost, revokePath, nil)
	require.Equal(t, http.StatusUnauthorized, res.StatusCode)

	half := &session{h: h, jar: cookiesFrom(h.sessionCookieFor(t, auth.SessionData{
		UserID: h.staffID, Role: user.RoleStaff, MFAPassed: false, PendingUntil: time.Now().Add(time.Hour),
	}))}
	res2, body2 := half.send(t, http.MethodPost, revokePath, nil)
	require.Equal(t, http.StatusForbidden, res2.StatusCode, "body: %s", body2)
	require.Equal(t, "mfa_required", errCodeOf(t, body2))
}

func TestRevokeMySessions_IsAudited(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	s := &session{h: h, jar: cookiesFrom(h.sessionCookieFor(t, auth.SessionData{UserID: h.staffID, Role: user.RoleStaff, MFAPassed: true}))}
	res, body := s.send(t, http.MethodPost, revokePath, nil)
	require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", body)

	var n int
	require.NoError(t, h.tx.QueryRow(
		`SELECT count(*) FROM audit_log WHERE action = 'sessions_revoked_by_owner' AND entity_type = 'user' AND entity_id = $1 AND actor_id = $1`,
		h.staffID).Scan(&n))
	require.Equal(t, 1, n)
}
