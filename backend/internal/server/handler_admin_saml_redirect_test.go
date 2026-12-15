package server_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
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

// TestInitSAML_AStoredHTTPSURLThatRedirectsToHTTPIsRefused: an https metadata URL
// never follows a redirect to http, at start-up as at a save and the refresh. The
// cleartext leg would let someone on the path swap the signing certificate, so
// SAML stays off until an administrator saves the final https address. The
// failure is logged with the host and what to change, and the administrator sees
// it in the security warnings when SAML is required.
func TestInitSAML_AStoredHTTPSURLThatRedirectsToHTTPIsRefused(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	sess := adminSession(t, h)
	logs := captureLog(t)

	plain, hits := plainIdP(t)
	tlsIdP := redirectingTLSIdP(t, plain.URL+"/metadata")
	h.srv.SetSAMLMetadataClientForTest(tlsIdP.Client())
	require.NoError(t, h.adminSvc.SetSAMLConfig(ctx, tlsIdP.URL, validSAMLCert, validSAMLKey))
	require.NoError(t, h.adminSvc.SetSAMLEnabled(ctx, true))

	h.srv.InitSAML(ctx)

	require.Equal(t, false, adminGet(t, sess, samlPath)["live"], "an https URL that redirects to http must not load at start-up")
	require.Equal(t, int64(0), hits.Load(), "start-up requested the http redirect target")

	u, err := url.Parse(tlsIdP.URL)
	require.NoError(t, err)
	require.Contains(t, logs.String(), u.Host, "the log must name the metadata URL's host")
	require.Contains(t, logs.String(), "redirects to http", "the log must say what went wrong")
	require.Contains(t, logs.String(), "final https address", "the log must say what to change")

	got := samlRequiredNotLoaded(t, sess)
	require.Equal(t, map[string]any{"reason": "not_loaded"}, got, "the security warnings must show SAML is not loaded")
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
	require.Equal(t, http.StatusBadRequest, res.StatusCode, "body: %s", body)
	require.Equal(t, int64(0), hits.Load(), "the http redirect target was requested by a save")
	require.Equal(t, false, adminGet(t, sess, samlPath)["live"], "a redirected save must not go live")
	require.Equal(t, "", adminGet(t, sess, samlPath)["metadata_url"], "and the URL is not stored")
}

// TestRefreshSAML_ARetryWithNothingLoadedRefusesARedirectToHTTP: an IdP that is
// down at boot leaves nothing loaded, and the hourly tick retries the stored
// URL as a save does. It refuses the redirect to http, as every load does.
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
