package server_test

import (
	"bytes"
	"compress/flate"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/crewjam/saml"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	authmw "github.com/publiciallc/go-help-desk/backend/internal/middleware"
)

// C-02, through the identity provider.

var ssoClaims = fakeOIDCClaims{Subject: "reauth-sub", Email: "reauth@sso.test", EmailVerified: true, Name: "Reauth Person"}

func (oh *oidcHarness) reauthStart(t *testing.T, cookies []*http.Cookie, query string) (*url.URL, []*http.Cookie, string) {
	t.Helper()
	res := oh.rawGet(t, "/api/v1/auth/oidc/login"+query, cookies)
	res.Body.Close()
	require.Equal(t, http.StatusFound, res.StatusCode)
	loc, err := url.Parse(res.Header.Get("Location"))
	require.NoError(t, err)
	out := res.Cookies()
	require.NotEmpty(t, out)
	return loc, out, loc.Query().Get("state")
}

// finishWith plays the provider's answer to a started login.
func (oh *oidcHarness) finishWith(t *testing.T, loc *url.URL, cookies []*http.Cookie, claims fakeOIDCClaims) *http.Response {
	t.Helper()
	claims.Nonce = loc.Query().Get("nonce")
	oh.idp.staged = oh.idp.mint(t, claims)
	res := oh.callback(t, url.Values{"state": {loc.Query().Get("state")}, "code": {"the-code"}}, cookies)
	res.Body.Close()
	return res
}

func TestProvedAt_OIDCSignIn(t *testing.T) {
	// The check is against the value staged in the token, truncated to the
	// second the claim carries, never against a second reading of the clock
	// taken after the harness has been built.
	cases := []struct {
		name     string
		authTime time.Time
		want     string // "staged", "zero" or "now"
	}{
		{"the provider's auth_time", time.Now().Add(-3 * time.Minute), "staged"},
		{"an old provider session keeps its age: a silent sign-in is asked again", time.Now().Add(-48 * time.Hour), "staged"},
		// An ordinary sign-in whose token has no auth_time proves nothing fresh:
		// OIDC Core only obliges the provider to send it when max_age was asked
		// for, so "no time" must not be read as "just now" (it would let a silent
		// round trip through a borrowed browser mint a proof).
		{"no auth_time is no proof", time.Time{}, "zero"},
		{"never later than now", time.Now().Add(time.Hour), "now"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			oh, cleanup := newOIDCHarness(t)
			defer cleanup()
			c := ssoClaims
			c.AuthTime = tc.authTime
			res := oh.login(t, c)
			res.Body.Close()
			require.Equal(t, http.StatusSeeOther, res.StatusCode)
			require.Equal(t, "/", res.Header.Get("Location"))
			got := sessionFrom(t, oh.harness, res.Cookies()).ProvedAt
			switch tc.want {
			case "staged":
				require.True(t, got.Equal(tc.authTime.Truncate(time.Second)), "ProvedAt %v, want the staged %v", got, tc.authTime.Truncate(time.Second))
			case "zero":
				require.True(t, got.IsZero(), "ProvedAt %v, want none", got)
				require.False(t, authmw.RecentAuth(&authmw.Actor{ProvedAt: got}, time.Now()), "and so no step-up route is open to it")
			case "now":
				requireJustNow(t, got, "")
			}
		})
	}
}

// auth_time is a NumericDate: any JSON number. A sign-in never fails because of
// it, whatever shape it comes in.
func TestProvedAt_OIDCAuthTimeShapes(t *testing.T) {
	at := time.Now().Add(-3 * time.Minute).Truncate(time.Second)
	cases := []struct {
		name string
		raw  any
		want time.Time // zero: no proof
	}{
		{"integer", at.Unix(), at},
		{"float with a fraction", json.RawMessage(fmt.Sprintf("%d.5", at.Unix())), at},
		{"float in exponent form", json.RawMessage("1.7e9"), time.Unix(1700000000, 0)},
		{"a string reads as absent", fmt.Sprint(at.Unix()), time.Time{}},
		{"null reads as absent", json.RawMessage("null"), time.Time{}},
		{"an array reads as absent", []int64{at.Unix()}, time.Time{}},
		{"absent", nil, time.Time{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			oh, cleanup := newOIDCHarness(t)
			defer cleanup()
			c := ssoClaims
			c.AuthTimeRaw = tc.raw
			res := oh.login(t, c)
			res.Body.Close()
			require.Equal(t, http.StatusSeeOther, res.StatusCode)
			require.Equal(t, "/", res.Header.Get("Location"), "the sign-in itself must never fail because of auth_time")
			got := sessionFrom(t, oh.harness, res.Cookies()).ProvedAt
			require.True(t, got.Equal(tc.want), "ProvedAt %v, want %v", got, tc.want)
		})
	}
}

func TestOIDCLogin_ReauthAsksProviderToPrompt(t *testing.T) {
	oh, cleanup := newOIDCHarness(t)
	defer cleanup()

	loc, _, _ := oh.reauthStart(t, nil, "")
	require.Empty(t, loc.Query().Get("prompt"))
	require.Empty(t, loc.Query().Get("max_age"))

	loc, cookies, _ := oh.reauthStart(t, nil, "?reauth=1")
	require.Equal(t, "login", loc.Query().Get("prompt"))
	require.Equal(t, "0", loc.Query().Get("max_age"))
	require.True(t, sessionFrom(t, oh.harness, cookies).ReauthRequested, "the pre-login session remembers it was asked for")

	// A later ordinary login does not inherit it.
	_, cookies, _ = oh.reauthStart(t, cookies, "")
	require.False(t, sessionFrom(t, oh.harness, cookies).ReauthRequested)
}

// Signs in with SSO and returns the session cookies.
func (oh *oidcHarness) signedInViaOIDC(t *testing.T) []*http.Cookie {
	t.Helper()
	res := oh.login(t, ssoClaims)
	res.Body.Close()
	require.Equal(t, http.StatusSeeOther, res.StatusCode)
	return res.Cookies()
}

func TestOIDCReauth_FreshAuthTimeProves(t *testing.T) {
	oh, cleanup := newOIDCHarness(t)
	defer cleanup()
	first := oh.signedInViaOIDC(t)

	loc, cookies, _ := oh.reauthStart(t, first, "?reauth=1")
	c := ssoClaims
	c.AuthTime = time.Now().Add(-time.Minute)
	res := oh.finishWith(t, loc, cookies, c)
	require.Equal(t, http.StatusSeeOther, res.StatusCode)
	require.Equal(t, "/", res.Header.Get("Location"))
	sd := sessionFrom(t, oh.harness, res.Cookies())
	require.WithinDuration(t, c.AuthTime, sd.ProvedAt, 2*time.Second)
	require.False(t, sd.ReauthRequested)
}

func testOIDCReauthRefused(t *testing.T, authTime time.Time) {
	oh, cleanup := newOIDCHarness(t)
	defer cleanup()
	first := oh.signedInViaOIDC(t)
	before := sessionFrom(t, oh.harness, first)

	loc, cookies, _ := oh.reauthStart(t, first, "?reauth=1")
	c := ssoClaims
	c.AuthTime = authTime
	res := oh.finishWith(t, loc, cookies, c)
	require.Equal(t, http.StatusSeeOther, res.StatusCode)
	require.Equal(t, "/login?error=reauth_not_proved", res.Header.Get("Location"))

	// The session the person had is still theirs, as it was.
	after := sessionFrom(t, oh.harness, res.Cookies())
	require.Equal(t, before.UserID, after.UserID)
	require.True(t, after.MFAPassed)
	require.True(t, after.ProvedAt.Equal(before.ProvedAt), "a refused re-authentication proves nothing")
	require.False(t, after.ReauthRequested)
	require.Empty(t, after.OIDCState)
	require.Equal(t, http.StatusOK, meStatus(t, oh.harness, res.Cookies()))
}

func TestOIDCReauth_StaleAuthTimeRefused(t *testing.T) {
	testOIDCReauthRefused(t, time.Now().Add(-10*time.Minute))
}

func TestOIDCReauth_MissingAuthTimeRefused(t *testing.T) {
	testOIDCReauthRefused(t, time.Time{})
}

// An ordinary sign-in is not held to the five minutes: it sets ProvedAt from
// the provider's time and the routes that need a proof ask again.
func TestOIDCSignIn_OldAuthTimeIsNotRefusedWithoutReauth(t *testing.T) {
	oh, cleanup := newOIDCHarness(t)
	defer cleanup()
	c := ssoClaims
	c.AuthTime = time.Now().Add(-6 * time.Hour)
	res := oh.login(t, c)
	res.Body.Close()
	require.Equal(t, "/", res.Header.Get("Location"))
	// Signed in, and the old time is what the session carries: the routes that
	// need a proof will ask.
	got := sessionFrom(t, oh.harness, res.Cookies()).ProvedAt
	require.True(t, got.Equal(c.AuthTime.Truncate(time.Second)), "ProvedAt %v", got)
	require.False(t, authmw.RecentAuth(&authmw.Actor{ProvedAt: got}, time.Now()))
}

// ── SAML ─────────────────────────────────────────────────────────────────────

// signAt is sign with the time the identity provider says it authenticated the
// person (the assertion's AuthnInstant).
func (f *fakeIdP) signAt(t *testing.T, redirect, email string, authnAt time.Time) url.Values {
	t.Helper()
	req, err := saml.NewIdpAuthnRequest(f.idp, httptest.NewRequest(http.MethodGet, redirect, nil))
	require.NoError(t, err)
	require.NoError(t, req.Validate())
	require.NoError(t, f.assertionMaker().MakeAssertion(req, &saml.Session{
		ID: "s1", NameID: "sso-" + email, UserEmail: email, UserCommonName: "SSO Person", CreateTime: authnAt,
	}))
	form, err := req.PostBinding()
	require.NoError(t, err)
	return url.Values{"SAMLResponse": {form.SAMLResponse}, "RelayState": {form.RelayState}}
}

// samlRoundTrip runs a whole SAML sign-in, from the login route to
// /saml/complete, with the visitor's existing cookies on every request, and
// returns the IdP-bound redirect and the final response.
func samlRoundTrip(t *testing.T, h *harness, idp *fakeIdP, loginQuery string, authnAt time.Time, existing []*http.Cookie) (*url.URL, *http.Response) {
	t.Helper()
	return samlRoundTripAs(t, h, idp, loginQuery, authnAt, existing, "sso@test.local")
}

// samlRoundTripAs is samlRoundTrip for the person the provider signs in.
func samlRoundTripAs(t *testing.T, h *harness, idp *fakeIdP, loginQuery string, authnAt time.Time, existing []*http.Cookie, email string) (*url.URL, *http.Response) {
	t.Helper()
	res := h.rawGet(t, "/api/v1/auth/saml/login"+loginQuery, existing)
	res.Body.Close()
	require.Equal(t, http.StatusFound, res.StatusCode)
	toIdP, err := url.Parse(res.Header.Get("Location"))
	require.NoError(t, err)
	var tracking *http.Cookie
	for _, c := range res.Cookies() {
		if strings.HasPrefix(c.Name, "saml_") {
			tracking = c
		}
	}
	require.NotNil(t, tracking)

	form := idp.signAt(t, res.Header.Get("Location"), email, authnAt)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/saml/acs", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(tracking)
	rr := httptest.NewRecorder()
	h.srv.ServeHTTP(rr, req)
	acs := rr.Result()
	acs.Body.Close()
	require.Equal(t, http.StatusFound, acs.StatusCode, "ACS body: %s", rr.Body.String())
	var token *http.Cookie
	for _, c := range acs.Cookies() {
		if c.Name == "token" && c.Value != "" {
			token = c
		}
	}
	require.NotNil(t, token)

	// The browser follows the ACS's redirect, whatever it says.
	next := acs.Header.Get("Location")
	require.True(t, strings.HasPrefix(next, "/api/v1/auth/saml/complete"), "redirected to %q", next)
	res = h.rawGet(t, next, append([]*http.Cookie{token}, existing...))
	res.Body.Close()
	return toIdP, res
}

// An ordinary SAML sign-in proves nothing, whatever time the assertion carries:
// some providers send the time of issue, not of authentication.
func TestProvedAt_SAMLSignInGivesNoProof(t *testing.T) {
	for name, authnAt := range map[string]time.Time{
		"a time of now":  time.Now(),
		"an older time":  time.Now().Add(-3 * time.Minute),
		"no time at all": {},
	} {
		t.Run(name, func(t *testing.T) {
			h, cleanup := newHarness(t)
			defer cleanup()
			idp := confirmedSAMLIdPFor(t, h)
			_, res := samlRoundTrip(t, h, idp, "", authnAt, nil)
			require.Equal(t, http.StatusSeeOther, res.StatusCode)
			require.Equal(t, "/", res.Header.Get("Location"))
			require.True(t, sessionFrom(t, h, appCookies(res)).ProvedAt.IsZero())
		})
	}
}

// samlStart opens a sign-in at path and returns where the browser is sent and
// the tracking cookie it is given.
func samlStart(t *testing.T, h *harness, path string, existing []*http.Cookie) (toIdP string, tracking *http.Cookie) {
	t.Helper()
	res := h.rawGet(t, path, existing)
	res.Body.Close()
	require.Equal(t, http.StatusFound, res.StatusCode)
	for _, c := range res.Cookies() {
		if strings.HasPrefix(c.Name, "saml_") {
			tracking = c
		}
	}
	require.NotNil(t, tracking)
	return res.Header.Get("Location"), tracking
}

// Whether a sign-in was a re-authentication is decided by the request the signed
// assertion answers, and by nothing else.
func TestSAMLReauth_DecidedByTheRequestAnswered(t *testing.T) {
	const login, complete = "/api/v1/auth/saml/login", "/api/v1/auth/saml/complete"
	cases := []struct {
		name, start, land string // land: where the browser goes after the ACS; "" follows it
		otherRelayState   bool
	}{
		{name: "the return address", start: login, land: complete + "?reauth=1"},
		{name: "the RelayState", start: login, otherRelayState: true},
		{name: "a sign-in the return address itself opened", start: complete + "?reauth=1"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h, cleanup := newHarness(t)
			defer cleanup()
			idp := confirmedSAMLIdPFor(t, h)
			first := samlSignedIn(t, h, idp)

			toIdP, tracking := samlStart(t, h, tc.start, first)
			form := idp.signAt(t, toIdP, "sso@test.local", time.Now())
			cookies := []*http.Cookie{tracking}
			if tc.otherRelayState {
				forced, other := samlStart(t, h, login+"?reauth=1", first)
				u, err := url.Parse(forced)
				require.NoError(t, err)
				form.Set("RelayState", u.Query().Get("RelayState"))
				cookies = append(cookies, other)
			}
			req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/saml/acs", strings.NewReader(form.Encode()))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			for _, c := range cookies {
				req.AddCookie(c)
			}
			rr := httptest.NewRecorder()
			h.srv.ServeHTTP(rr, req)
			acs := rr.Result()
			acs.Body.Close()
			var token *http.Cookie
			for _, c := range acs.Cookies() {
				if c.Name == "token" && c.Value != "" {
					token = c
				}
			}
			require.NotNil(t, token)
			land := tc.land
			if land == "" {
				land = acs.Header.Get("Location")
			}
			res := h.rawGet(t, land, append([]*http.Cookie{token}, first...))
			res.Body.Close()
			require.Equal(t, "/", res.Header.Get("Location"), "it is an ordinary sign-in")
			require.True(t, sessionFrom(t, h, appCookies(res)).ProvedAt.IsZero(), "and gives no proof")
		})
	}
}

// authnRequestXML is the AuthnRequest the login route sent to the provider.
func authnRequestXML(t *testing.T, toIdP *url.URL) string {
	t.Helper()
	raw, err := base64.StdEncoding.DecodeString(toIdP.Query().Get("SAMLRequest"))
	require.NoError(t, err)
	b, err := io.ReadAll(flate.NewReader(bytes.NewReader(raw)))
	require.NoError(t, err)
	return string(b)
}

func TestSAMLReauth_ForceAuthnSent(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	idp := samlIdPFor(t, h)

	toIdP, _ := samlRoundTrip(t, h, idp, "", time.Now(), nil)
	require.NotContains(t, authnRequestXML(t, toIdP), "ForceAuthn", "an ordinary sign-in does not force authentication")

	toIdP, _ = samlRoundTrip(t, h, idp, "?reauth=1", time.Now(), nil)
	require.Contains(t, authnRequestXML(t, toIdP), `ForceAuthn="true"`)

	// The per-request copy leaves the live provider alone.
	toIdP, _ = samlRoundTrip(t, h, idp, "", time.Now(), nil)
	require.NotContains(t, authnRequestXML(t, toIdP), "ForceAuthn", "ForceAuthn leaked from one request to the next")
}

func samlSignedIn(t *testing.T, h *harness, idp *fakeIdP) []*http.Cookie {
	t.Helper()
	_, res := samlRoundTrip(t, h, idp, "", time.Now().Add(-time.Hour), nil)
	require.Equal(t, "/", res.Header.Get("Location"))
	return appCookies(res)
}

func TestSAMLReauth_FreshAuthnInstantProves(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	idp := confirmedSAMLIdPFor(t, h)
	first := samlSignedIn(t, h, idp)

	at := time.Now().Add(-30 * time.Second)
	_, res := samlRoundTrip(t, h, idp, "?reauth=1", at, first)
	require.Equal(t, http.StatusSeeOther, res.StatusCode)
	require.Equal(t, "/", res.Header.Get("Location"))
	require.True(t, sessionFrom(t, h, appCookies(res)).ProvedAt.Equal(at.Truncate(time.Second)))
}

func TestSAMLReauth_StaleAuthnInstantRefused(t *testing.T) {
	for name, at := range map[string]time.Time{
		"stale": time.Now().Add(-10 * time.Minute),
		"none":  {},
	} {
		t.Run(name, func(t *testing.T) {
			h, cleanup := newHarness(t)
			defer cleanup()
			idp := samlIdPFor(t, h)
			first := samlSignedIn(t, h, idp)
			before := sessionFrom(t, h, first)

			_, res := samlRoundTrip(t, h, idp, "?reauth=1", at, first)
			require.Equal(t, http.StatusSeeOther, res.StatusCode)
			require.Equal(t, "/login?error=reauth_not_proved", res.Header.Get("Location"))

			// Nothing was written: the cookie the person already holds is the
			// session, unchanged.
			require.Empty(t, appCookies(res), "the existing session is not replaced")
			after := sessionFrom(t, h, first)
			require.Equal(t, before, after)
			require.Equal(t, http.StatusOK, meStatus(t, h, first))
		})
	}
}

// The AuthnInstant reaches /saml/complete in the signed hand-over token; a
// provider's own attribute cannot take its place.
func TestSAMLSignIn_AnAttributeCannotChooseTheAuthnInstant(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	idp := samlIdPFor(t, h)
	res := h.rawGet(t, "/api/v1/auth/saml/login?reauth=1", nil)
	res.Body.Close()
	var tracking *http.Cookie
	for _, c := range res.Cookies() {
		if strings.HasPrefix(c.Name, "saml_") {
			tracking = c
		}
	}
	require.NotNil(t, tracking)
	// An attribute under the reserved name, claiming a fresh time, with a
	// stale real AuthnInstant.
	form := idp.signWithAttrsAt(t, res.Header.Get("Location"), "sso@test.local",
		[]saml.Attribute{{Name: auth.SAMLAuthnInstantAttr, Values: []saml.AttributeValue{{Type: "xs:string", Value: time.Now().UTC().Format(time.RFC3339)}}}},
		time.Now().Add(-time.Hour))
	acs := acsPost(t, h, form, tracking)
	require.Equal(t, http.StatusFound, acs.StatusCode)
	var token *http.Cookie
	for _, c := range acs.Cookies() {
		if c.Name == "token" && c.Value != "" {
			token = c
		}
	}
	require.NotNil(t, token)
	done := h.rawGet(t, acs.Header.Get("Location"), []*http.Cookie{token})
	done.Body.Close()
	require.Equal(t, "/login?error=reauth_not_proved", done.Header.Get("Location"))
}

func (f *fakeIdP) signWithAttrsAt(t *testing.T, redirect, email string, attrs []saml.Attribute, authnAt time.Time) url.Values {
	t.Helper()
	req, err := saml.NewIdpAuthnRequest(f.idp, httptest.NewRequest(http.MethodGet, redirect, nil))
	require.NoError(t, err)
	require.NoError(t, req.Validate())
	require.NoError(t, f.assertionMaker().MakeAssertion(req, &saml.Session{
		ID: "s1", NameID: "sso-" + email, UserEmail: email, UserCommonName: "SSO Person",
		CustomAttributes: attrs, CreateTime: authnAt,
	}))
	form, err := req.PostBinding()
	require.NoError(t, err)
	return url.Values{"SAMLResponse": {form.SAMLResponse}, "RelayState": {form.RelayState}}
}

// ── forced enrolment (B1) ────────────────────────────────────────────────────

// An SSO sign-in that leaves the session pending for a second factor it has
// none of is the person's one way in, and the enrolment routes it must use will
// ask for a recent proof. The provider's own time (an hour-old session is the
// normal case) is no reason to refuse the enrolment: the pending session is
// stamped now, as the password step stamps it.
func TestProvedAt_SSOPendingEnrolment(t *testing.T) {
	old := time.Now().Add(-3 * time.Hour)

	t.Run("OIDC", func(t *testing.T) {
		oh, cleanup := newOIDCHarness(t)
		defer cleanup()
		require.NoError(t, oh.adminSvc.SetBool(context.Background(), "mfa_enabled", true))
		first := oh.login(t, ssoClaims) // provisions the requester
		first.Body.Close()
		requirePasskeysFor(t, oh.harness, "user")

		c := ssoClaims
		c.AuthTime = old
		res := oh.login(t, c)
		res.Body.Close()
		require.Equal(t, "/login?sso_step=passkey_enroll", res.Header.Get("Location"))
		sd := sessionFrom(t, oh.harness, res.Cookies())
		require.False(t, sd.MFAPassed, "pending")
		requireJustNow(t, sd.ProvedAt, "a pending enrolment is stamped now, not 3 hours ago")
		require.True(t, authmw.RecentAuth(&authmw.Actor{ProvedAt: sd.ProvedAt}, time.Now()), "so the enrolment routes accept it")
	})

	t.Run("SAML, and the stamp ages normally once the person is in", func(t *testing.T) {
		h, cleanup := newHarness(t)
		defer cleanup()
		idp := samlIdPFor(t, h)
		requirePasskeysFor(t, h, "user")

		_, res := samlRoundTrip(t, h, idp, "", old, nil)
		require.Equal(t, "/login?sso_step=passkey_enroll", res.Header.Get("Location"))
		s := &session{h: h, jar: appCookies(res)}
		pending := sessionFrom(t, h, s.jar)
		require.False(t, pending.MFAPassed)
		requireJustNow(t, pending.ProvedAt, "stamped now while it owes the enrolment")

		// Registering the key finishes the sign-in and does not refresh the proof:
		// the window is measured from the sign-in, not from the enrolment.
		reg, body := registerKey(t, s)
		require.Equal(t, http.StatusOK, reg.StatusCode, "body: %s", body)
		keepLastCookies(s)
		in := sessionFrom(t, h, s.jar)
		require.True(t, in.MFAPassed)
		require.True(t, in.ProvedAt.Equal(pending.ProvedAt), "registering a key carries the proof it was given")
		require.True(t, authmw.RecentAuth(&authmw.Actor{ProvedAt: in.ProvedAt}, in.ProvedAt.Add(14*time.Minute)))
		require.False(t, authmw.RecentAuth(&authmw.Actor{ProvedAt: in.ProvedAt}, in.ProvedAt.Add(16*time.Minute)),
			"the stamp given to a pending session gives a signed-in one no more than the 15 minutes")
	})

	t.Run("a sign-in that owes nothing has no proof", func(t *testing.T) {
		h, cleanup := newHarness(t)
		defer cleanup()
		idp := confirmedSAMLIdPFor(t, h)
		_, res := samlRoundTrip(t, h, idp, "", old, nil)
		require.Equal(t, "/", res.Header.Get("Location"))
		require.True(t, sessionFrom(t, h, appCookies(res)).ProvedAt.IsZero())
	})
}

// ── a re-authentication is the same person (S-7) ─────────────────────────────

// The provider answers a "confirm it's you" with a different account: that must
// not swap the tab's identity, provision the other account, or leave anything
// but the session the person already had.
func TestOIDCReauth_AnotherAccountIsRefused(t *testing.T) {
	oh, cleanup := newOIDCHarness(t)
	defer cleanup()
	first := oh.signedInViaOIDC(t)
	before := sessionFrom(t, oh.harness, first)

	loc, cookies, _ := oh.reauthStart(t, first, "?reauth=1")
	other := fakeOIDCClaims{Subject: "someone-else-sub", Email: "other@sso.test", EmailVerified: true, Name: "Someone Else", AuthTime: time.Now()}
	res := oh.finishWith(t, loc, cookies, other)
	require.Equal(t, http.StatusSeeOther, res.StatusCode)
	require.Equal(t, "/login?error=reauth_wrong_account", res.Header.Get("Location"))

	after := sessionFrom(t, oh.harness, res.Cookies())
	require.Equal(t, before.UserID, after.UserID, "still the person who asked")
	require.True(t, after.ProvedAt.Equal(before.ProvedAt), "and nothing was proved")
	require.False(t, after.ReauthRequested)
	require.Equal(t, http.StatusOK, meStatus(t, oh.harness, res.Cookies()))
	_, provisioned := findUser(t, oh.harness, "other@sso.test")
	require.False(t, provisioned, "the other account was not provisioned")
}

// A known account that is not the session's own is refused the same way.
func TestOIDCReauth_AnotherExistingAccountIsRefused(t *testing.T) {
	oh, cleanup := newOIDCHarness(t)
	defer cleanup()
	first := oh.signedInViaOIDC(t)
	who := sessionFrom(t, oh.harness, first).UserID // read now: starting the flow rotates the session
	oh.makeSSOOnly(t, oh.staffID, "staff-sub")

	loc, cookies, _ := oh.reauthStart(t, first, "?reauth=1")
	staff, err := oh.userSvc.GetByID(context.Background(), oh.staffID)
	require.NoError(t, err)
	res := oh.finishWith(t, loc, cookies, fakeOIDCClaims{Subject: "staff-sub", Email: staff.Email, EmailVerified: true, Name: "Staff", AuthTime: time.Now()})
	require.Equal(t, "/login?error=reauth_wrong_account", res.Header.Get("Location"))
	require.Equal(t, who, sessionFrom(t, oh.harness, res.Cookies()).UserID)
}

// An ordinary sign-in as someone else is just a sign-in (the account switcher's
// ordinary use): only a re-authentication has to come back as the same person.
func TestOIDCSignIn_AnotherAccountWithoutReauthIsASignIn(t *testing.T) {
	oh, cleanup := newOIDCHarness(t)
	defer cleanup()
	first := oh.signedInViaOIDC(t)
	who := sessionFrom(t, oh.harness, first).UserID
	loc, cookies, _ := oh.reauthStart(t, first, "")
	other := fakeOIDCClaims{Subject: "someone-else-sub", Email: "other@sso.test", EmailVerified: true, Name: "Someone Else"}
	res := oh.finishWith(t, loc, cookies, other)
	require.Equal(t, "/", res.Header.Get("Location"))
	require.NotEqual(t, who, sessionFrom(t, oh.harness, res.Cookies()).UserID)
}

func TestSAMLReauth_AnotherAccountIsRefused(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	idp := samlIdPFor(t, h)
	first := samlSignedIn(t, h, idp)
	before := sessionFrom(t, h, first)

	_, res := samlRoundTripAs(t, h, idp, "?reauth=1", time.Now(), first, "other@sso.test")
	require.Equal(t, http.StatusSeeOther, res.StatusCode)
	require.Equal(t, "/login?error=reauth_wrong_account", res.Header.Get("Location"))
	require.Empty(t, appCookies(res), "the session the person holds is not replaced")
	require.Equal(t, before, sessionFrom(t, h, first))
	require.Equal(t, http.StatusOK, meStatus(t, h, first))
	_, provisioned := findUser(t, h, "other@sso.test")
	require.False(t, provisioned, "the other account was not provisioned")
}

// A refused re-authentication writes nothing: the freshness check runs before
// the user is provisioned or updated.
func TestSAMLReauth_RefusedBeforeAnythingIsProvisioned(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	idp := samlIdPFor(t, h)

	_, res := samlRoundTripAs(t, h, idp, "?reauth=1", time.Now().Add(-time.Hour), nil, "newcomer@sso.test")
	require.Equal(t, "/login?error=reauth_not_proved", res.Header.Get("Location"))
	_, provisioned := findUser(t, h, "newcomer@sso.test")
	require.False(t, provisioned, "a refused re-authentication must not provision an account")
}

func TestOIDCReauth_RefusedBeforeAnythingIsProvisioned(t *testing.T) {
	oh, cleanup := newOIDCHarness(t)
	defer cleanup()
	loc, cookies, _ := oh.reauthStart(t, nil, "?reauth=1")
	res := oh.finishWith(t, loc, cookies, fakeOIDCClaims{Subject: "new-sub", Email: "newcomer@sso.test", EmailVerified: true, Name: "N", AuthTime: time.Now().Add(-time.Hour)})
	require.Equal(t, "/login?error=reauth_not_proved", res.Header.Get("Location"))
	_, provisioned := findUser(t, oh.harness, "newcomer@sso.test")
	require.False(t, provisioned)
}

// authTimeMaker is the library's assertion maker with an auth_time attribute, as
// Keycloak's User Session Note mapper writes it.
type authTimeMaker struct{ at time.Time }

func (m authTimeMaker) MakeAssertion(req *saml.IdpAuthnRequest, s *saml.Session) error {
	if err := (saml.DefaultAssertionMaker{}).MakeAssertion(req, s); err != nil {
		return err
	}
	req.Assertion.AttributeStatements = append(req.Assertion.AttributeStatements, saml.AttributeStatement{
		Attributes: []saml.Attribute{{
			FriendlyName: "auth_time", Name: "auth_time", NameFormat: "urn:oasis:names:tc:SAML:2.0:attrname-format:basic",
			Values: []saml.AttributeValue{{Type: "xs:string", Value: fmt.Sprint(m.at.Unix())}},
		}},
	})
	return nil
}

// The named attribute's time becomes the proof; without a name it is ignored.
// Naming, changing or clearing it needs a proof of its own.
func TestSAMLReauth_SignInTimeAttribute(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	idp := confirmedSAMLIdPFor(t, h)
	fresh := time.Now().Add(-30 * time.Second)
	confirm := func(attr time.Time) *http.Response {
		idp.idp.AssertionMaker = authTimeMaker{attr}
		_, res := samlRoundTrip(t, h, idp, "?reauth=1", fresh, samlSignedIn(t, h, idp))
		return res
	}
	set := func(s *session, name string) int {
		res, _ := s.send(t, http.MethodPatch, "/api/v1/admin/settings", map[string]any{admin.KeySAMLAuthTimeAttribute: name})
		return res.StatusCode
	}
	old := time.Now().Add(-time.Hour)

	res := confirm(old)
	require.Equal(t, "/", res.Header.Get("Location"), "no name: the attribute is not read")
	require.True(t, sessionFrom(t, h, appCookies(res)).ProvedAt.Equal(fresh.Truncate(time.Second)))

	require.Equal(t, http.StatusNoContent, set(adminSession(t, h), "auth_time"))
	require.Equal(t, "/login?error=reauth_not_proved", confirm(old).Header.Get("Location"))

	at := time.Now().Add(-2 * time.Minute)
	res = confirm(at)
	require.Equal(t, "/", res.Header.Get("Location"))
	require.True(t, sessionFrom(t, h, appCookies(res)).ProvedAt.Equal(at.Truncate(time.Second)))

	// An ordinary sign-in is not held to it.
	idp.idp.AssertionMaker = nil
	_, res = samlRoundTrip(t, h, idp, "", time.Now(), nil)
	require.Equal(t, "/", res.Header.Get("Location"))

	stale := h.staleAdmin(t)
	require.Equal(t, http.StatusForbidden, set(stale, ""))
	require.Equal(t, http.StatusForbidden, set(stale, "email"))
	name, err := h.adminSvc.ReadSAMLAuthTimeAttribute(context.Background())
	require.NoError(t, err)
	require.Equal(t, "auth_time", name)
}
