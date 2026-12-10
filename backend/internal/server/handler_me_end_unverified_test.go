package server_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// S1 WP4: POST /me/sessions/end-unverified ends every restricted session of
// the account. It is the one route a restricted session may reach besides the
// screen's reads, so it is not behind RequireMFA and asks no fresh proof. A
// session credential only.

const endUnverifiedPath = "/api/v1/me/sessions/end-unverified"

type endUnverifiedAnswer struct {
	SessionsEnded  int   `json:"sessions_ended"`
	ConnectionsEnd int64 `json:"connections_ended"`
	SignedOut      bool  `json:"signed_out"`
}

// postEndUnverified sends the request with cookie and the raw body given.
func postEndUnverified(t *testing.T, h *harness, cookie, body, contentType string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, endUnverifiedPath, strings.NewReader(body))
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	req.Header.Set("Cookie", cookie)
	rr := httptest.NewRecorder()
	h.srv.ServeHTTP(rr, req)
	return rr
}

// expiredSessionCookie reports whether the response expires the session cookie.
func expiredSessionCookie(rr *httptest.ResponseRecorder) bool {
	for _, c := range rr.Result().Cookies() {
		if c.Name == auth.SessionName && c.MaxAge < 0 {
			return true
		}
	}
	return false
}

// verifiedStaff is a session of the staff account that proved proved.
func verifiedStaff(h *harness, proved string) auth.SessionData {
	return auth.SessionData{UserID: h.staffID, Role: user.RoleStaff, MFAPassed: true, FactorVerified: true, ProvedWith: proved}
}

// The restricted caller is ended and signed out; every other restricted session
// of the account goes; verified, legacy and SSO sessions stay.
func TestEndUnverified_RestrictedCallerIsEndedAndSignedOut(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	enrollMFA(t, context.Background(), h.userStore, h.staffID)
	require.NoError(t, h.adminSvc.SetBool(context.Background(), admin.KeyMFAEnabled, true))
	fp := auth.TOTPFingerprint(staffSecret(t, h))

	caller := h.sessionCookieFor(t, auth.SessionData{UserID: h.staffID, Role: user.RoleStaff, MFAPassed: true})
	elsewhere := cookiesFrom(h.sessionCookieFor(t, auth.SessionData{UserID: h.staffID, Role: user.RoleStaff, MFAPassed: true}))
	verifiedOK := cookiesFrom(h.sessionCookieFor(t, verifiedStaff(h, "totp:"+fp)))
	legacy := cookiesFrom(h.sessionCookieFor(t, verifiedStaff(h, "")))
	sso := cookiesFrom(h.sessionCookieFor(t, verifiedStaff(h, "sso")))
	require.Equal(t, http.StatusOK, meStatus(t, h, elsewhere), "precondition: the restricted session is live")

	rr := postEndUnverified(t, h, caller, "", "")
	require.Equal(t, http.StatusOK, rr.Code, "body: %s", rr.Body.String())
	var got endUnverifiedAnswer
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &got))
	require.Equal(t, endUnverifiedAnswer{SessionsEnded: 2, SignedOut: true}, got, "the caller and the other restricted session")
	require.True(t, expiredSessionCookie(rr), "the caller's cookie must be expired, as sign-out-everywhere does")

	require.Equal(t, http.StatusUnauthorized, meStatus(t, h, cookiesFrom(caller)), "the caller's session is gone")
	require.Equal(t, http.StatusUnauthorized, meStatus(t, h, elsewhere), "the other restricted session is gone")
	require.Equal(t, http.StatusOK, meStatus(t, h, verifiedOK), "a verified session stays")
	require.Equal(t, http.StatusOK, meStatus(t, h, legacy), "a legacy session stays")
	require.Equal(t, http.StatusOK, meStatus(t, h, sso), "an SSO session stays")
}

// A verified caller is kept: its cookie is not touched and it still works.
// Only the restricted session of the account ends.
func TestEndUnverified_VerifiedCallerIsKept(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	enrollMFA(t, context.Background(), h.userStore, h.staffID)
	require.NoError(t, h.adminSvc.SetBool(context.Background(), admin.KeyMFAEnabled, true))
	fp := auth.TOTPFingerprint(staffSecret(t, h))

	caller := h.sessionCookieFor(t, verifiedStaff(h, "totp:"+fp))
	elsewhere := cookiesFrom(h.sessionCookieFor(t, auth.SessionData{UserID: h.staffID, Role: user.RoleStaff, MFAPassed: true}))

	rr := postEndUnverified(t, h, caller, "", "")
	require.Equal(t, http.StatusOK, rr.Code, "body: %s", rr.Body.String())
	var got endUnverifiedAnswer
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &got))
	require.Equal(t, endUnverifiedAnswer{SessionsEnded: 1, SignedOut: false}, got)
	require.False(t, expiredSessionCookie(rr), "a verified caller's cookie must not be expired")

	require.Equal(t, http.StatusOK, meStatus(t, h, cookiesFrom(caller)), "the caller is still signed in")
	require.Equal(t, http.StatusUnauthorized, meStatus(t, h, elsewhere))
}

// The apps box: on, the account's connections end with the restricted
// sessions and are counted; off, they stay.
func TestEndUnverified_AppsBox(t *testing.T) {
	for _, tc := range []struct {
		name      string
		body      string
		wantEnded int64
		wantLeft  int
	}{
		{"box off keeps the connections", `{"disconnect_apps":false}`, 0, 1},
		{"box on ends them", `{"disconnect_apps":true}`, 1, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, cleanup := newHarness(t)
			defer cleanup()
			enrollMFA(t, context.Background(), h.userStore, h.staffID)
			require.NoError(t, h.adminSvc.SetBool(context.Background(), admin.KeyMFAEnabled, true))
			fp := auth.TOTPFingerprint(staffSecret(t, h))
			mintConnection(t, h, h.staffID, user.RoleStaff, "tickets:read")
			caller := h.sessionCookieFor(t, verifiedStaff(h, "totp:"+fp))

			rr := postEndUnverified(t, h, caller, tc.body, "application/json")
			require.Equal(t, http.StatusOK, rr.Code, "body: %s", rr.Body.String())
			var got endUnverifiedAnswer
			require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &got))
			require.Equal(t, tc.wantEnded, got.ConnectionsEnd)
			require.Equal(t, tc.wantLeft, connectionCount(t, h, h.staffID))
		})
	}
}

// An account with no second factor has nothing to restrict against: the route
// answers 409 and ends nothing, the caller included.
func TestEndUnverified_NoSecondFactorIs409AndEndsNothing(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	caller := h.sessionCookieFor(t, auth.SessionData{UserID: h.staffID, Role: user.RoleStaff, MFAPassed: true})

	rr := postEndUnverified(t, h, caller, `{"disconnect_apps":true}`, "application/json")
	require.Equal(t, http.StatusConflict, rr.Code, "body: %s", rr.Body.String())
	require.Equal(t, "no_second_factor", errCodeOf(t, rr.Body.Bytes()))
	require.False(t, expiredSessionCookie(rr))
	require.Equal(t, http.StatusOK, meStatus(t, h, cookiesFrom(caller)), "the caller's session was ended by a refusal")
}

// A key and an OAuth client are not the person: session credentials only.
func TestEndUnverified_MachineCredentialsAreRefused(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	enrollMFA(t, context.Background(), h.userStore, h.staffID)
	require.NoError(t, h.adminSvc.SetBool(context.Background(), admin.KeyMFAEnabled, true))
	_, token, _ := h.staffWithKey(t)

	res := withKey(t, h, token, http.MethodPost, endUnverifiedPath, nil)
	b := readAll(t, res)
	require.Equal(t, http.StatusForbidden, res.StatusCode, "body: %s", b)
	require.Equal(t, "session_required", errCodeOf(t, b))
}

// The body is optional; anything else is held to the JSON rules. A refused
// body ends nothing, and a valid one ends what it should; each case has its
// own harness, so one case's end cannot reach another's restricted session.
func TestEndUnverified_BodyIsValidatedAndRefusalsEndNothing(t *testing.T) {
	for name, tc := range map[string]struct {
		body, ctype string
		want        int
		ended       int
	}{
		"invalid JSON":           {`{`, "application/json", http.StatusBadRequest, 0},
		"a string for the box":   {`{"disconnect_apps":"yes"}`, "application/json", http.StatusBadRequest, 0},
		"a member nobody reads":  {`{"disconnect_apps":true,"extra":1}`, "application/json", http.StatusBadRequest, 0},
		"a JSON array":           {`[]`, "application/json", http.StatusBadRequest, 0},
		"trailing data":          {`{} {}`, "application/json", http.StatusBadRequest, 0},
		"a body of another type": {`x=1`, "application/x-www-form-urlencoded", http.StatusUnsupportedMediaType, 0},
		"no body":                {"", "", http.StatusOK, 1},
		"an empty object":        {`{}`, "application/json", http.StatusOK, 1},
	} {
		t.Run(name, func(t *testing.T) {
			h, cleanup := newHarness(t)
			defer cleanup()
			enrollMFA(t, context.Background(), h.userStore, h.staffID)
			require.NoError(t, h.adminSvc.SetBool(context.Background(), admin.KeyMFAEnabled, true))
			fp := auth.TOTPFingerprint(staffSecret(t, h))
			caller := h.sessionCookieFor(t, verifiedStaff(h, "totp:"+fp))
			elsewhere := cookiesFrom(h.sessionCookieFor(t, auth.SessionData{UserID: h.staffID, Role: user.RoleStaff, MFAPassed: true}))

			rr := postEndUnverified(t, h, caller, tc.body, tc.ctype)
			require.Equal(t, tc.want, rr.Code, "body: %s", rr.Body.String())
			require.Equal(t, http.StatusOK, meStatus(t, h, cookiesFrom(caller)), "the verified caller was signed out")
			if tc.ended == 0 {
				require.Equal(t, http.StatusOK, meStatus(t, h, elsewhere), "a refused body ended a restricted session")
			} else {
				require.Equal(t, http.StatusUnauthorized, meStatus(t, h, elsewhere), "a valid body did not end the restricted session")
			}
		})
	}
}

// A half-signed-in session (the password, the factor still owed) is refused
// as every signed-in-only route refuses it: the route is not for it.
func TestEndUnverified_HalfSignedInIsRefusedAsMFARequired(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	s := pendingSession(t, h, true)

	res, body := s.send(t, http.MethodPost, endUnverifiedPath, nil)
	require.Equal(t, http.StatusForbidden, res.StatusCode, "body: %s", body)
	require.Equal(t, "mfa_required", errCodeOf(t, body))
}

// A restricted session reaches the route; the route is on the allow-list and
// nothing beside it is. The sign-out-everywhere route answers the screen's
// refusal to the same session.
func TestEndUnverified_GateLetsARestrictedSessionThroughAndNothingBeside(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	s := restrictedStaffSession(t, h)
	enrollMFA(t, context.Background(), h.userStore, h.staffID)
	require.NoError(t, h.adminSvc.SetBool(context.Background(), admin.KeyMFAEnabled, true))

	res, body := s.send(t, http.MethodPost, endUnverifiedPath, map[string]any{"disconnect_apps": false})
	require.Equal(t, http.StatusOK, res.StatusCode, "the screen's own route was refused: body: %s", body)

	// The connections list is not on the screen's allow-list (S1 WP1): a
	// restricted session neither reads nor disconnects the owner's apps.
	s = restrictedStaffSession(t, h)
	res, body = s.send(t, http.MethodGet, "/api/v1/me/connections", nil)
	refusedAsCleanup(t, res, body, "GET /me/connections")

	s = restrictedStaffSession(t, h)
	res, body = s.send(t, http.MethodPost, "/api/v1/me/sessions/revoke", nil)
	refusedAsCleanup(t, res, body, "POST /me/sessions/revoke")
}

// S1 WP1: the apps box from a restricted caller is refused 403
// mfa_cleanup_required, and nothing ends: the connection stays, the other
// restricted session stays alive, and the caller's cookie is not expired. The
// caller's escape (the box unticked) still works.
func TestEndUnverified_RestrictedCallerWithAppsBoxIs403AndEndsNothing(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	enrollMFA(t, context.Background(), h.userStore, h.staffID)
	require.NoError(t, h.adminSvc.SetBool(context.Background(), admin.KeyMFAEnabled, true))
	mintConnection(t, h, h.staffID, user.RoleStaff, "tickets:read")
	caller := h.sessionCookieFor(t, auth.SessionData{UserID: h.staffID, Role: user.RoleStaff, MFAPassed: true})
	elsewhere := cookiesFrom(h.sessionCookieFor(t, auth.SessionData{UserID: h.staffID, Role: user.RoleStaff, MFAPassed: true}))

	rr := postEndUnverified(t, h, caller, `{"disconnect_apps":true}`, "application/json")
	require.Equal(t, http.StatusForbidden, rr.Code, "body: %s", rr.Body.String())
	require.Equal(t, "mfa_cleanup_required", errCodeOf(t, rr.Body.Bytes()))
	require.False(t, expiredSessionCookie(rr), "a refused end expired the caller's cookie")
	require.Equal(t, 1, connectionCount(t, h, h.staffID), "a refused end disconnected the apps")
	require.True(t, isRestricted(t, &session{h: h, jar: elsewhere}), "a refused end ended the other restricted session")

	rr = postEndUnverified(t, h, caller, `{"disconnect_apps":false}`, "application/json")
	require.Equal(t, http.StatusOK, rr.Code, "the box unticked is the escape: body: %s", rr.Body.String())
	var got endUnverifiedAnswer
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &got))
	require.True(t, got.SignedOut)
	require.Equal(t, 1, connectionCount(t, h, h.staffID), "the unticked box disconnected the apps")
}
