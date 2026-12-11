package server_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
)

// redirectingTLSIdP serves https and answers every request with a redirect to
// to. Its client trusts it, so the only thing that can refuse the redirect is
// the help desk's own rule.
func redirectingTLSIdP(t *testing.T, to string) *httptest.Server {
	t.Helper()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, to, http.StatusFound)
	}))
	t.Cleanup(srv.Close)
	return srv
}

// TestInitSAML_AStoredHTTPSURLThatRedirectsToHTTPStillLoads: the redirect rule
// is for a save and the hourly refresh. Startup loads the stored URL as it
// always did, so an upgrade does not switch SAML off for an install whose
// proxy redirects to http.
func TestInitSAML_AStoredHTTPSURLThatRedirectsToHTTPStillLoads(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	sess := adminSession(t, h)

	plain, hits := plainIdP(t)
	tlsIdP := redirectingTLSIdP(t, plain.URL+"/metadata")
	h.srv.SetSAMLMetadataClientForTest(tlsIdP.Client())
	require.NoError(t, h.adminSvc.SetSAMLConfig(ctx, tlsIdP.URL, validSAMLCert, validSAMLKey))

	h.srv.InitSAML(ctx)

	require.Equal(t, true, adminGet(t, sess, samlPath)["live"], "a stored https URL that redirects to http loads at startup")
	require.Equal(t, int64(1), hits.Load(), "startup follows the redirect, as before")
}

// TestSaveSAMLConfig_AnHTTPSURLThatRedirectsToHTTPIsNotFollowed: a save never
// sends the administrator's https URL on to an http address.
func TestSaveSAMLConfig_AnHTTPSURLThatRedirectsToHTTPIsNotFollowed(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	sess := adminSession(t, h)

	plain, hits := plainIdP(t)
	tlsIdP := redirectingTLSIdP(t, plain.URL+"/metadata")
	h.srv.SetSAMLMetadataClientForTest(tlsIdP.Client())

	res, body := putSAML(t, sess, map[string]any{"metadata_url": tlsIdP.URL})
	require.Less(t, res.StatusCode, 500, "body: %s", body)
	require.Equal(t, int64(0), hits.Load(), "the http redirect target was requested by a save")
	require.Equal(t, false, adminGet(t, sess, samlPath)["live"], "a redirected save must not go live")
}

// TestRefreshSAML_ARetryWithNothingLoadedRefusesARedirectToHTTP: an IdP that is
// down at boot leaves nothing loaded, and the hourly tick retries the stored
// URL as a save does. It must refuse the redirect to http as a save does. Start-up
// is the only load that follows it.
func TestRefreshSAML_ARetryWithNothingLoadedRefusesARedirectToHTTP(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	sess := adminSession(t, h)

	plain, hits := plainIdP(t)
	tlsIdP := redirectingTLSIdP(t, plain.URL+"/metadata")
	h.srv.SetSAMLMetadataClientForTest(tlsIdP.Client())
	require.NoError(t, h.adminSvc.SetSAMLConfig(ctx, tlsIdP.URL, validSAMLCert, validSAMLKey))

	h.srv.RefreshSAML(ctx)

	require.Equal(t, false, adminGet(t, sess, samlPath)["live"], "the hourly retry loaded a redirect to http")
	require.Equal(t, int64(0), hits.Load(), "the hourly retry requested the http redirect target")
}
