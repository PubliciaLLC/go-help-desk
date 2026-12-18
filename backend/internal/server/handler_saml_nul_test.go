package server_test

import (
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/crewjam/saml"
	"github.com/stretchr/testify/require"
)

// The SAML library writes a NUL in an assertion as U+FFFD, so the only way a NUL
// reaches the callback is a response that holds a character reference for it.
// The reason the library refuses that response is pinned by
// TestSAMLParser_ACharacterReferenceForANULIsInvalidXML below. This test pins
// the outcome at the callback: the response is refused (a redirect to the login
// page, no account, no ERROR line). The refusal comes from the signature
// check, because the test has to rewrite the signed bytes; it does not show
// the NUL was the reason.
func TestSAMLACS_ANULCharacterIsRefusedBeforeAnyAccount(t *testing.T) {
	for _, repl := range []string{"&#0;", "&#xFFFE;"} {
		t.Run(repl, func(t *testing.T) {
			h, cleanup := newHarness(t)
			defer cleanup()
			ctx := t.Context()
			idp := newFakeIdP(t, h.cfgBaseURL()+"/api/v1/auth/saml/acs")
			require.NoError(t, h.adminSvc.SetSAMLConfig(ctx, idp.srv.URL, validSAMLCert, validSAMLKey))
			h.srv.InitSAML(ctx)

			res := h.rawGet(t, "/api/v1/auth/saml/login", nil)
			res.Body.Close()
			var tracking *http.Cookie
			for _, c := range res.Cookies() {
				if strings.HasPrefix(c.Name, "saml_") {
					tracking = c
				}
			}
			require.NotNil(t, tracking)

			req := httptest.NewRequest(http.MethodGet, res.Header.Get("Location"), nil)
			authn, err := saml.NewIdpAuthnRequest(idp.idp, req)
			require.NoError(t, err)
			require.NoError(t, authn.Validate())
			require.NoError(t, saml.DefaultAssertionMaker{}.MakeAssertion(authn, &saml.Session{
				ID: "s1", NameID: "sso-\x00z", UserEmail: "sso@test.local", UserCommonName: "SSO P",
			}))
			form, err := authn.PostBinding()
			require.NoError(t, err)

			raw, err := base64.StdEncoding.DecodeString(form.SAMLResponse)
			require.NoError(t, err)
			body := strings.ReplaceAll(string(raw), "�", repl)
			values := url.Values{
				"SAMLResponse": {base64.StdEncoding.EncodeToString([]byte(body))},
				"RelayState":   {form.RelayState},
			}

			logs := captureSignInLog(t)
			rr := httptest.NewRecorder()
			post := httptest.NewRequest(http.MethodPost, "/api/v1/auth/saml/acs", strings.NewReader(values.Encode()))
			post.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			post.AddCookie(tracking)
			h.srv.ServeHTTP(rr, post)

			require.Equal(t, http.StatusSeeOther, rr.Code)
			require.Equal(t, "/login?error=saml_refused", rr.Header().Get("Location"))
			for _, c := range rr.Result().Cookies() {
				require.NotEqual(t, "token", c.Name, "a refused assertion must not sign anyone in")
			}
			_, ok := findUser(t, h, "sso@test.local")
			require.False(t, ok, "a refused assertion must not provision an account")
			require.NotContains(t, logs.String(), "level=ERROR")
		})
	}
}

// The library's own parser is what refuses a character reference for a NUL, and
// it does so before any signature or condition is read. The control (a plain
// letter in the same place) is not refused as invalid XML, so the pin is about
// the reference and not about the body.
func TestSAMLParser_ACharacterReferenceForANULIsInvalidXML(t *testing.T) {
	cases := []struct {
		name    string
		ref     string
		wantBad bool
	}{
		{name: "NUL reference", ref: "&#0;", wantBad: true},
		{name: "noncharacter reference", ref: "&#xFFFE;", wantBad: true},
		{name: "control: plain letter", ref: "X", wantBad: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			body := `<?xml version="1.0"?><samlp:Response xmlns:samlp="urn:oasis:names:tc:SAML:2.0:protocol"><a>x` + tc.ref + `</a></samlp:Response>`
			sp := &saml.ServiceProvider{}
			_, err := sp.ParseXMLResponse([]byte(body), nil, url.URL{})
			require.Error(t, err)
			var inv *saml.InvalidResponseError
			require.ErrorAs(t, err, &inv)
			if tc.wantBad {
				require.ErrorContains(t, inv.PrivateErr, "invalid xml")
			} else {
				require.NotContains(t, inv.PrivateErr.Error(), "invalid xml")
			}
		})
	}
}
