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
// XML forbids that character, so the library refuses the response before any
// account is read (J1, SAML pin: no code change, no mutation to kill).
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

			require.Equal(t, http.StatusForbidden, rr.Code)
			for _, c := range rr.Result().Cookies() {
				require.NotEqual(t, "token", c.Name, "a refused assertion must not sign anyone in")
			}
			_, ok := findUser(t, h, "sso@test.local")
			require.False(t, ok, "a refused assertion must not provision an account")
			require.NotContains(t, logs.String(), "level=ERROR")
		})
	}
}
