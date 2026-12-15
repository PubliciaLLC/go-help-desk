package server_test

import (
	"context"
	"encoding/xml"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/crewjam/saml"
	"github.com/stretchr/testify/require"
)

// artifactIdP is a SAML identity provider whose metadata advertises an artifact
// resolution endpoint, as Keycloak's does, and counts what reaches it.
func artifactIdP(t *testing.T, h *harness) (*fakeIdP, *atomic.Int32) {
	t.Helper()
	var hits atomic.Int32
	resolver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		http.Error(w, "no", http.StatusInternalServerError)
	}))
	t.Cleanup(resolver.Close)

	idp := newFakeIdP(t, h.cfgBaseURL()+"/api/v1/auth/saml/acs")
	md := idp.idp.Metadata()
	md.IDPSSODescriptors[0].ArtifactResolutionServices = []saml.Endpoint{
		{Binding: saml.SOAPBinding, Location: resolver.URL},
	}
	body, err := xml.Marshal(md)
	require.NoError(t, err)
	metadata := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/samlmetadata+xml")
		_, _ = w.Write(body)
	}))
	t.Cleanup(metadata.Close)

	ctx := context.Background()
	require.NoError(t, h.adminSvc.SetSAMLConfig(ctx, metadata.URL, validSAMLCert, validSAMLKey))
	h.srv.InitSAML(ctx)
	return idp, &hits
}

// The SAML library resolves an artifact (SAMLart) by calling the identity
// provider's resolution endpoint with http.DefaultClient, which has no timeout,
// for whoever posts one. The help desk does not support the artifact binding
// and does not advertise it, so the ACS refuses the request before the library
// sees it: the identity provider is never called, and the person lands on the
// same readable page as for any other refusal.
func TestSAMLACS_RefusesAnArtifactBeforeTheLibraryCanResolveIt(t *testing.T) {
	cases := []struct {
		name  string
		path  string
		form  url.Values
		valid bool // a real SAMLResponse rides along with the artifact
	}{
		{"in the body", "/api/v1/auth/saml/acs", url.Values{"SAMLart": {"AAQAAMh48"}}, false},
		{"in the query", "/api/v1/auth/saml/acs?SAMLart=AAQAAMh48", url.Values{}, false},
		{"beside a real response", "/api/v1/auth/saml/acs", url.Values{"SAMLart": {"AAQAAMh48"}}, true},
		{"with an empty value", "/api/v1/auth/saml/acs", url.Values{"SAMLart": {""}}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h, cleanup := newHarness(t)
			defer cleanup()
			idp, hits := artifactIdP(t, h)

			res := h.rawGet(t, "/api/v1/auth/saml/login", nil)
			res.Body.Close()
			var tracking *http.Cookie
			for _, c := range res.Cookies() {
				if strings.HasPrefix(c.Name, "saml_") {
					tracking = c
				}
			}
			require.NotNil(t, tracking)
			form := tc.form
			if tc.valid {
				signed := idp.sign(t, res.Header.Get("Location"), "sso@test.local")
				form.Set("SAMLResponse", signed.Get("SAMLResponse"))
				form.Set("RelayState", signed.Get("RelayState"))
			}

			logs := captureLogs(t)
			req := httptest.NewRequest(http.MethodPost, tc.path, strings.NewReader(form.Encode()))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			req.AddCookie(tracking)
			rr := httptest.NewRecorder()
			h.srv.ServeHTTP(rr, req)

			require.Equal(t, http.StatusSeeOther, rr.Code)
			require.Equal(t, "/login?error=saml_refused", rr.Header().Get("Location"))
			require.Zero(t, hits.Load(), "the identity provider's artifact endpoint was called")
			for _, c := range rr.Result().Cookies() {
				require.NotEqual(t, "token", c.Name, "no hand-over cookie for a refused request")
			}
			require.Equal(t, 1, strings.Count(logs.String(), "SAML sign-in refused"), "one line: %s", logs.String())
			require.Contains(t, logs.String(), "artifact")
		})
	}
}
