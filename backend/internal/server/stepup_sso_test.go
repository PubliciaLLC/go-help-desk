package server_test

import (
	"bytes"
	"compress/flate"
	"encoding/base64"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/crewjam/saml"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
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
	cases := []struct {
		name     string
		authTime time.Time
		check    func(t *testing.T, got time.Time)
	}{
		{"the provider's auth_time", time.Now().Add(-3 * time.Minute), func(t *testing.T, got time.Time) {
			require.WithinDuration(t, time.Now().Add(-3*time.Minute), got, 2*time.Second)
		}},
		{"an old provider session keeps its age: a silent sign-in is asked again", time.Now().Add(-48 * time.Hour), func(t *testing.T, got time.Time) {
			require.WithinDuration(t, time.Now().Add(-48*time.Hour), got, 2*time.Second)
		}},
		{"no auth_time is now", time.Time{}, func(t *testing.T, got time.Time) { requireJustNow(t, got, "") }},
		{"never later than now", time.Now().Add(time.Hour), func(t *testing.T, got time.Time) { requireJustNow(t, got, "") }},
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
			tc.check(t, sessionFrom(t, oh.harness, res.Cookies()).ProvedAt)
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
}

// ── SAML ─────────────────────────────────────────────────────────────────────

// signAt is sign with the time the identity provider says it authenticated the
// person (the assertion's AuthnInstant).
func (f *fakeIdP) signAt(t *testing.T, redirect, email string, authnAt time.Time) url.Values {
	t.Helper()
	req, err := saml.NewIdpAuthnRequest(f.idp, httptest.NewRequest(http.MethodGet, redirect, nil))
	require.NoError(t, err)
	require.NoError(t, req.Validate())
	require.NoError(t, saml.DefaultAssertionMaker{}.MakeAssertion(req, &saml.Session{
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

	form := idp.signAt(t, res.Header.Get("Location"), "sso@test.local", authnAt)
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

func TestProvedAt_SAMLSignIn(t *testing.T) {
	cases := []struct {
		name    string
		authnAt time.Time
		want    time.Time // zero means now
	}{
		{"the assertion's AuthnInstant", time.Now().Add(-3 * time.Minute), time.Now().Add(-3 * time.Minute)},
		{"an old identity provider session keeps its age", time.Now().Add(-48 * time.Hour), time.Now().Add(-48 * time.Hour)},
		{"none is now", time.Time{}, time.Now()},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h, cleanup := newHarness(t)
			defer cleanup()
			idp := samlIdPFor(t, h)
			_, res := samlRoundTrip(t, h, idp, "", tc.authnAt, nil)
			require.Equal(t, http.StatusSeeOther, res.StatusCode)
			require.Equal(t, "/", res.Header.Get("Location"))
			require.WithinDuration(t, tc.want, sessionFrom(t, h, appCookies(res)).ProvedAt, 3*time.Second)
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
	idp := samlIdPFor(t, h)
	first := samlSignedIn(t, h, idp)
	require.WithinDuration(t, time.Now().Add(-time.Hour), sessionFrom(t, h, first).ProvedAt, 3*time.Second)

	at := time.Now().Add(-30 * time.Second)
	_, res := samlRoundTrip(t, h, idp, "?reauth=1", at, first)
	require.Equal(t, http.StatusSeeOther, res.StatusCode)
	require.Equal(t, "/", res.Header.Get("Location"))
	require.WithinDuration(t, at, sessionFrom(t, h, appCookies(res)).ProvedAt, 3*time.Second)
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
	require.NoError(t, saml.DefaultAssertionMaker{}.MakeAssertion(req, &saml.Session{
		ID: "s1", NameID: "sso-" + email, UserEmail: email, UserCommonName: "SSO Person",
		CustomAttributes: attrs, CreateTime: authnAt,
	}))
	form, err := req.PostBinding()
	require.NoError(t, err)
	return url.Values{"SAMLResponse": {form.SAMLResponse}, "RelayState": {form.RelayState}}
}
