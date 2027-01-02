package server_test

import (
	"bytes"
	"context"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/crewjam/saml"
	"github.com/stretchr/testify/require"
)

// fakeIdP is the library's own saml.IdentityProvider, signing with the
// harness's throwaway EC pair. Its metadata (with the signing cert) is what
// the SP is configured from, so the SP verifies the assertion for real.
type fakeIdP struct {
	idp *saml.IdentityProvider
	srv *httptest.Server
}

// spOnlyACS answers the IdP's "who is this SP" lookup with an ACS endpoint and
// no KeyDescriptor, so the IdP does not try to encrypt the assertion to the
// SP's EC certificate (xmlenc's key transport is RSA only).
type spOnlyACS struct{ acs string }

func (s spOnlyACS) GetServiceProvider(_ *http.Request, id string) (*saml.EntityDescriptor, error) {
	return &saml.EntityDescriptor{
		EntityID: id,
		SPSSODescriptors: []saml.SPSSODescriptor{{
			AssertionConsumerServices: []saml.IndexedEndpoint{{
				Binding: saml.HTTPPostBinding, Location: s.acs, Index: 1,
			}},
		}},
	}, nil
}

// newFakeIdP is an https identity provider, which a saved metadata URL must be.
func newFakeIdP(t *testing.T, acs string) *fakeIdP {
	t.Helper()
	return newFakeIdPOn(t, acs, httptest.NewTLSServer)
}

// newPlainFakeIdP is an http identity provider. Only a stored legacy URL can
// hold one (a 1.2 install, or the database), so only a test of that uses it.
func newPlainFakeIdP(t *testing.T, acs string) *fakeIdP {
	t.Helper()
	return newFakeIdPOn(t, acs, httptest.NewServer)
}

func newFakeIdPOn(t *testing.T, acs string, start func(http.Handler) *httptest.Server) *fakeIdP {
	t.Helper()
	block, _ := pem.Decode([]byte(validSAMLKey))
	key, err := x509.ParseECPrivateKey(block.Bytes)
	require.NoError(t, err)
	cblock, _ := pem.Decode([]byte(validSAMLCert))
	cert, err := x509.ParseCertificate(cblock.Bytes)
	require.NoError(t, err)

	f := &fakeIdP{}
	f.srv = start(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.idp.ServeMetadata(w, r)
	}))
	t.Cleanup(f.srv.Close)
	base, _ := url.Parse(f.srv.URL)
	f.idp = &saml.IdentityProvider{
		Key:                     key,
		Signer:                  key,
		Certificate:             cert,
		MetadataURL:             *base.ResolveReference(&url.URL{Path: "/metadata"}),
		SSOURL:                  *base.ResolveReference(&url.URL{Path: "/sso"}),
		ServiceProviderProvider: spOnlyACS{acs: acs},
		SignatureMethod:         "http://www.w3.org/2001/04/xmldsig-more#ecdsa-sha256", // the library defaults to rsa-sha1; the harness key is EC
	}
	return f
}

// sign plays the IdP's half: it takes the SAMLRequest redirect our login route
// produced and returns the auto-POST form (SAMLResponse, RelayState) a real IdP
// would send the browser back with.
func (f *fakeIdP) sign(t *testing.T, redirect string, email string) url.Values {
	t.Helper()
	req, err := saml.NewIdpAuthnRequest(f.idp, httptest.NewRequest(http.MethodGet, redirect, nil))
	require.NoError(t, err)
	require.NoError(t, req.Validate())
	require.NoError(t, f.assertionMaker().MakeAssertion(req, &saml.Session{
		ID: "s1", NameID: "sso-" + email, UserEmail: email, UserCommonName: "SSO Person",
	}))
	form, err := req.PostBinding()
	require.NoError(t, err)
	return url.Values{"SAMLResponse": {form.SAMLResponse}, "RelayState": {form.RelayState}}
}

func TestSAMLSignIn_EndToEndWithASignedAssertion(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	idp := newFakeIdP(t, h.cfgBaseURL()+"/api/v1/auth/saml/acs")
	require.NoError(t, h.adminSvc.SetSAMLConfig(ctx, idp.srv.URL, validSAMLCert, validSAMLKey))
	h.srv.InitSAML(ctx)

	// 1. Login: redirect to the IdP, tracking cookie set.
	res := h.rawGet(t, "/api/v1/auth/saml/login", nil)
	res.Body.Close()
	require.Equal(t, http.StatusFound, res.StatusCode)
	var tracking *http.Cookie
	for _, c := range res.Cookies() {
		if strings.HasPrefix(c.Name, "saml_") {
			tracking = c
		}
	}
	require.NotNil(t, tracking)

	// 2. IdP signs; browser POSTs to the ACS carrying the tracking cookie.
	form := idp.sign(t, res.Header.Get("Location"), "sso@test.local")
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/saml/acs", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(tracking)
	rr := httptest.NewRecorder()
	h.srv.ServeHTTP(rr, req)
	res = rr.Result()
	res.Body.Close()
	require.Equal(t, http.StatusFound, res.StatusCode, "ACS body: %s", rr.Body.String())
	require.Equal(t, "/api/v1/auth/saml/complete", res.Header.Get("Location"))
	var token *http.Cookie
	for _, c := range res.Cookies() {
		if c.Name == "token" && c.Value != "" {
			token = c
		}
	}
	require.NotNil(t, token)

	// 3. /complete spends the hand-over and writes the app session.
	res = h.rawGet(t, "/api/v1/auth/saml/complete", []*http.Cookie{token})
	res.Body.Close()
	require.Equal(t, http.StatusSeeOther, res.StatusCode)
	require.Equal(t, "/", res.Header.Get("Location"))
	var app *http.Cookie
	for _, c := range res.Cookies() {
		if c.Name != "token" && c.Value != "" {
			app = c
		}
	}
	require.NotNil(t, app, "an app session cookie is issued")
	me := h.doUnauthWithCookie(t, http.MethodGet, "/api/v1/me", app)
	me.Body.Close()
	require.Equal(t, http.StatusOK, me.StatusCode)

	// 4. Replay refused.
	res = h.rawGet(t, "/api/v1/auth/saml/complete", []*http.Cookie{token})
	res.Body.Close()
	require.Equal(t, "/login?error=sso_session_used", res.Header.Get("Location"))
}

// The same sign-in, signed assertion and all, for a user whose role is in
// passkey_required_roles (#616c): a passkey-grade assertion (fido with
// multipleauthn) signs them in owing nothing, and a plain one leaves a pending
// session that owes a passkey and sends the browser to the passkey step.
func TestSAMLSignIn_EndToEndWithASignedAssertion_ListedRole(t *testing.T) {
	cases := []struct {
		name         string
		attrs        []saml.Attribute
		wantLocation string
		wantMe       int
		wantOwed     bool
	}{
		{"passkey-grade assertion", samlAttrs("fido", ssoMultiple), "/", http.StatusOK, false},
		{"plain assertion", nil, "/login?sso_step=passkey_enroll", http.StatusForbidden, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h, cleanup := newHarness(t)
			defer cleanup()
			idp := samlIdPFor(t, h)
			requirePasskeysFor(t, h, "user")

			res := samlComplete(t, h, idp, "sso@test.local", tc.attrs)
			require.Equal(t, http.StatusSeeOther, res.StatusCode)
			require.Equal(t, tc.wantLocation, res.Header.Get("Location"))
			cookies := appCookies(res)
			require.NotEmpty(t, cookies)
			require.Equal(t, tc.wantMe, meStatus(t, h, cookies))
			sd := sessionFrom(t, h, cookies)
			require.Equal(t, tc.wantOwed, sd.PasskeyOwed)
			require.Equal(t, !tc.wantOwed, sd.MFAPassed)
			require.False(t, sd.PasskeyHeld, "the new account holds no key")
		})
	}
}

// Without the tracking cookie the ACS must refuse the assertion.
func TestSAMLSignIn_ACSRefusesWithoutTrackingCookie(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	idp := newFakeIdP(t, h.cfgBaseURL()+"/api/v1/auth/saml/acs")
	require.NoError(t, h.adminSvc.SetSAMLConfig(ctx, idp.srv.URL, validSAMLCert, validSAMLKey))
	h.srv.InitSAML(ctx)

	res := h.rawGet(t, "/api/v1/auth/saml/login", nil)
	res.Body.Close()
	form := idp.sign(t, res.Header.Get("Location"), "sso@test.local")
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/saml/acs", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rr := httptest.NewRecorder()
	h.srv.ServeHTTP(rr, req)
	res = rr.Result()
	res.Body.Close()
	requireACSRefused(t, res)
	for _, c := range res.Cookies() {
		require.NotEqual(t, "token", c.Name)
	}
}

// requireACSRefused is the ACS's answer to every response it will not accept: a
// redirect to the login page with one constant code, never a bare 403.
func requireACSRefused(t *testing.T, res *http.Response) {
	t.Helper()
	require.Equal(t, http.StatusSeeOther, res.StatusCode)
	require.Equal(t, "/login?error=saml_refused", res.Header.Get("Location"))
}

// acsPost plays the browser's POST of a signed response to the ACS.
func acsPost(t *testing.T, h *harness, form url.Values, tracking *http.Cookie) *http.Response {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/saml/acs", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(tracking)
	rr := httptest.NewRecorder()
	h.srv.ServeHTTP(rr, req)
	res := rr.Result()
	res.Body.Close()
	return res
}

// samlLoginStart runs the login redirect and returns the IdP-signed form and
// the tracking cookie a browser would be holding.
func samlLoginStart(t *testing.T, h *harness, idp *fakeIdP) (url.Values, *http.Cookie) {
	t.Helper()
	res := h.rawGet(t, "/api/v1/auth/saml/login", nil)
	res.Body.Close()
	require.Equal(t, http.StatusFound, res.StatusCode)
	var tracking *http.Cookie
	for _, c := range res.Cookies() {
		if strings.HasPrefix(c.Name, "saml_") {
			tracking = c
		}
	}
	require.NotNil(t, tracking)
	return idp.sign(t, res.Header.Get("Location"), "sso@test.local"), tracking
}

// assertionEdit is the library's assertion maker with one change made to the
// assertion before it is signed, for a provider that leaves something out.
type assertionEdit struct{ edit func(*saml.Assertion) }

func (m assertionEdit) MakeAssertion(req *saml.IdpAuthnRequest, session *saml.Session) error {
	if err := (saml.DefaultAssertionMaker{}).MakeAssertion(req, session); err != nil {
		return err
	}
	m.edit(req.Assertion)
	return nil
}

// What an identity provider's assertion must carry, as the upgrade notes tell
// administrators: this help desk's Entity ID as the audience, and a bearer
// SubjectConfirmation. The library decides this, so a library upgrade that
// changes it, or the reason an administrator is told to look for in the log,
// fails here.
func TestSAMLACS_RequiredAssertionParts(t *testing.T) {
	cases := []struct {
		name       string
		edit       func(*saml.Assertion)
		wantReason string // empty: accepted
	}{
		{"both present", func(*saml.Assertion) {}, ""},
		{"no audience", func(a *saml.Assertion) { a.Conditions.AudienceRestrictions = nil },
			"assertion Conditions has no AudienceRestriction for"},
		{"no bearer confirmation", func(a *saml.Assertion) { a.Subject.SubjectConfirmations = nil },
			"assertion has no bearer SubjectConfirmation"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h, cleanup := newHarness(t)
			defer cleanup()
			idp := samlIdPFor(t, h)
			idp.idp.AssertionMaker = assertionEdit{tc.edit}
			form, tracking := samlLoginStart(t, h, idp)
			logs := captureSignInLog(t)

			res := acsPost(t, h, form, tracking)

			if tc.wantReason == "" {
				require.Equal(t, http.StatusFound, res.StatusCode)
				require.Equal(t, "/api/v1/auth/saml/complete", res.Header.Get("Location"))
				return
			}
			requireACSRefused(t, res)
			require.Contains(t, logs.String(), tc.wantReason)
		})
	}
}

// A signed assertion is good for one sign-in. The library validates the
// response and its tracking cookie but remembers nothing, so a captured body
// plus the browser's tracking cookie would otherwise mint a fresh hand-over
// token on every replay until the assertion expired (#618).
func TestSAMLACS_RefusesAReplayedAssertion(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	idp := newFakeIdP(t, h.cfgBaseURL()+"/api/v1/auth/saml/acs")
	require.NoError(t, h.adminSvc.SetSAMLConfig(ctx, idp.srv.URL, validSAMLCert, validSAMLKey))
	h.srv.InitSAML(ctx)

	form, tracking := samlLoginStart(t, h, idp)

	first := acsPost(t, h, form, tracking)
	require.Equal(t, http.StatusFound, first.StatusCode)

	second := acsPost(t, h, form, tracking)
	requireACSRefused(t, second)
	for _, c := range second.Cookies() {
		require.NotEqual(t, "token", c.Name, "a replay must not be handed a session token")
	}
}

// If the ledger cannot be written the assertion is refused: failing open here
// would turn a database outage into a replay window.
func TestSAMLACS_FailsClosedWhenTheLedgerFails(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	idp := newFakeIdP(t, h.cfgBaseURL()+"/api/v1/auth/saml/acs")
	require.NoError(t, h.adminSvc.SetSAMLConfig(ctx, idp.srv.URL, validSAMLCert, validSAMLKey))
	h.srv.InitSAML(ctx)

	form, tracking := samlLoginStart(t, h, idp)
	h.srv.FailSAMLSpendForTest()

	res := acsPost(t, h, form, tracking)
	requireACSRefused(t, res)
	for _, c := range res.Cookies() {
		require.NotEqual(t, "token", c.Name)
	}
}

// The tracking cookie is set host-only; a deletion that names a Domain is a
// different cookie to the browser and leaves the original behind.
func TestSAMLACS_DeletesTheTrackingCookieItSet(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	idp := newFakeIdP(t, h.cfgBaseURL()+"/api/v1/auth/saml/acs")
	require.NoError(t, h.adminSvc.SetSAMLConfig(ctx, idp.srv.URL, validSAMLCert, validSAMLKey))
	h.srv.InitSAML(ctx)

	form, tracking := samlLoginStart(t, h, idp)
	first := acsPost(t, h, form, tracking)
	require.Equal(t, http.StatusFound, first.StatusCode)

	var gone *http.Cookie
	for _, c := range first.Cookies() {
		if c.Name == tracking.Name {
			gone = c
		}
	}
	require.NotNil(t, gone, "the ACS deletes the tracking cookie")
	require.Empty(t, gone.Value)
	require.Less(t, gone.MaxAge, 0)
	require.Equal(t, tracking.Domain, gone.Domain)
	require.Equal(t, tracking.Path, gone.Path)
	require.Equal(t, tracking.Secure, gone.Secure)
	require.Equal(t, tracking.SameSite, gone.SameSite)
}

// A refusal is logged at the boundary with its reason, and never with the
// response: the library's own handler wrote the whole XML, with the person's
// email in it, to the log.
func TestSAMLACS_RefusalLogsTheReasonNotTheResponse(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	idp := newFakeIdP(t, h.cfgBaseURL()+"/api/v1/auth/saml/acs")
	require.NoError(t, h.adminSvc.SetSAMLConfig(ctx, idp.srv.URL, validSAMLCert, validSAMLKey))
	h.srv.InitSAML(ctx)

	res := h.rawGet(t, "/api/v1/auth/saml/login", nil)
	res.Body.Close()
	form := idp.sign(t, res.Header.Get("Location"), "sso@test.local")
	logs := captureSignInLog(t)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/saml/acs", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rr := httptest.NewRecorder()
	h.srv.ServeHTTP(rr, req)
	requireACSRefused(t, rr.Result())

	out := logs.String()
	require.Contains(t, out, "level=WARN")
	require.Equal(t, 1, strings.Count(out, "SAML sign-in refused"), "one line per refusal")
	require.NotContains(t, out, "SAML response refused")
	require.Contains(t, out, "InResponseTo", "the reason")
	require.NotContains(t, out, "sso@test.local")
	require.NotContains(t, out, "<samlp:Response")
	require.NotContains(t, out, "SAMLResponse")
	require.NotContains(t, out, "level=ERROR")
}

// A refused response is logged as one short WARN line. The library's own
// handler logged the whole response, at INFO, and the person's email and name
// are in it when the assertion is not encrypted. The ACS is unauthenticated, so
// the body it reads is capped as well; a 3 MB body is refused like any other
// failure.
func TestSAMLACS_RefusalLogCarriesNoResponse(t *testing.T) {
	const canary = "leak-canary@test.local"
	cases := []struct {
		name string
		// post sends the request under test and returns its response. The
		// capture starts after setup, so the log holds that request alone.
		post func(t *testing.T, h *harness, idp *fakeIdP, start func()) *http.Response
	}{
		{"signed response, no tracking cookie", func(t *testing.T, h *harness, idp *fakeIdP, start func()) *http.Response {
			res := h.rawGet(t, "/api/v1/auth/saml/login", nil)
			res.Body.Close()
			form := idp.sign(t, res.Header.Get("Location"), canary)
			start()
			req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/saml/acs", strings.NewReader(form.Encode()))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			rr := httptest.NewRecorder()
			h.srv.ServeHTTP(rr, req)
			return rr.Result()
		}},
		{"replayed assertion", func(t *testing.T, h *harness, idp *fakeIdP, start func()) *http.Response {
			res := h.rawGet(t, "/api/v1/auth/saml/login", nil)
			res.Body.Close()
			var tracking *http.Cookie
			for _, c := range res.Cookies() {
				if strings.HasPrefix(c.Name, "saml_") {
					tracking = c
				}
			}
			require.NotNil(t, tracking)
			form := idp.sign(t, res.Header.Get("Location"), canary)
			require.Equal(t, http.StatusFound, acsPost(t, h, form, tracking).StatusCode)
			start()
			return acsPost(t, h, form, tracking)
		}},
		{"3 MB body", func(t *testing.T, h *harness, idp *fakeIdP, start func()) *http.Response {
			big := "<samlp:Response>" + canary + strings.Repeat("A", 3<<20) + "</samlp:Response>"
			form := url.Values{"SAMLResponse": {base64.StdEncoding.EncodeToString([]byte(big))}}
			start()
			req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/saml/acs", strings.NewReader(form.Encode()))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			rr := httptest.NewRecorder()
			h.srv.ServeHTTP(rr, req)
			return rr.Result()
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h, cleanup := newHarness(t)
			defer cleanup()
			ctx := context.Background()
			idp := newFakeIdP(t, h.cfgBaseURL()+"/api/v1/auth/saml/acs")
			require.NoError(t, h.adminSvc.SetSAMLConfig(ctx, idp.srv.URL, validSAMLCert, validSAMLKey))
			h.srv.InitSAML(ctx)

			var buf *bytes.Buffer
			res := tc.post(t, h, idp, func() { buf = captureSignInLog(t) })
			res.Body.Close()

			require.Equal(t, http.StatusSeeOther, res.StatusCode)
			require.Equal(t, "/login?error=saml_refused", res.Header.Get("Location"))
			for _, c := range res.Cookies() {
				require.NotEqual(t, "token", c.Name)
			}
			log := buf.String()
			require.NotContains(t, log, canary)
			require.NotContains(t, log, "samlp:Response")
			require.NotContains(t, log, "received invalid saml response")
			for _, l := range strings.Split(log, "\n") {
				require.Less(t, len(l), 1024, "a log line this long carries the response")
			}
			require.Equal(t, 1, strings.Count(log, "SAML sign-in refused"), "one line per refusal")
			require.NotContains(t, log, "SAML response refused")
			require.NotContains(t, log, "level=ERROR")
		})
	}
}

// The other unauthenticated SAML routes write nothing the sender chose to the
// log: the login start, the metadata, the single-logout landing (whose body is
// never read) and the hand-over landing, whose error path is the shared
// refusal logger.
func TestSAMLRoutes_LogNothingTheSenderChose(t *testing.T) {
	const canary = "leak-canary-token"
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	idp := newFakeIdP(t, h.cfgBaseURL()+"/api/v1/auth/saml/acs")
	require.NoError(t, h.adminSvc.SetSAMLConfig(ctx, idp.srv.URL, validSAMLCert, validSAMLKey))
	h.srv.InitSAML(ctx)

	cases := []struct {
		name string
		do   func() *http.Response
	}{
		{"login", func() *http.Response {
			return h.rawGet(t, "/api/v1/auth/saml/login?x="+canary, nil)
		}},
		{"metadata", func() *http.Response {
			return h.rawGet(t, "/api/v1/auth/saml/metadata?x="+canary, nil)
		}},
		{"complete with a cookie that does not parse", func() *http.Response {
			return h.rawGet(t, "/api/v1/auth/saml/complete", []*http.Cookie{{Name: "token", Value: canary + "." + canary + "." + canary}})
		}},
		{"slo with a body", func() *http.Response {
			req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/saml/slo", strings.NewReader("SAMLRequest="+canary))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			rr := httptest.NewRecorder()
			h.srv.ServeHTTP(rr, req)
			return rr.Result()
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			buf := captureSignInLog(t)
			tc.do().Body.Close()
			log := buf.String()
			require.NotContains(t, log, canary)
			require.LessOrEqual(t, strings.Count(log, "SAML sign-in refused"), 1)
			for _, l := range strings.Split(log, "\n") {
				require.Less(t, len(l), 1024)
			}
		})
	}
}
