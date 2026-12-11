package server_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
)

// plainIdP answers valid metadata over http and counts the requests it gets, so
// a test can show a refused save never fetched it.
func plainIdP(t *testing.T) (*httptest.Server, *atomic.Int64) {
	t.Helper()
	var hits atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		_, _ = w.Write([]byte(samlIDPMetadataXML))
	}))
	t.Cleanup(srv.Close)
	return srv, &hits
}

// TestSaveSAMLConfig_RefusesAMetadataURLThatIsNotHTTPS: a save that sets the
// metadata URL to anything but https is refused before anything is fetched,
// generated or stored.
func TestSaveSAMLConfig_RefusesAMetadataURLThatIsNotHTTPS(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	sess := adminSession(t, h)

	good := newFakeSAMLIdP(t)
	res, body := putSAML(t, sess, map[string]any{"metadata_url": good.URL})
	require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", body)
	before := adminGet(t, sess, samlPath)
	require.Equal(t, good.URL, before["metadata_url"])

	plain, hits := plainIdP(t)
	u, err := url.Parse(plain.URL)
	require.NoError(t, err)
	host := u.Host

	cases := []struct {
		name string
		url  string
	}{
		{"plain http", plain.URL},
		{"upper-case HTTP scheme", "HTTP://" + host + "/m"},
		{"ftp", "ftp://" + host + "/m"},
		{"file", "file:///etc/passwd"},
		{"gopher", "gopher://" + host + "/"},
		{"no scheme", "idp.example.com/metadata"},
		{"scheme-relative", "//" + host + "/m"},
		{"does not parse", "https://idp.test/%zz"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res, body := putSAML(t, sess, map[string]any{"metadata_url": tc.url})
			require.Equal(t, http.StatusBadRequest, res.StatusCode, "body: %s", body)
			require.Contains(t, string(body), `"invalid_url"`)
			require.Contains(t, string(body), "https")
			require.Zero(t, hits.Load(), "nothing may be fetched from a refused URL")

			after := adminGet(t, sess, samlPath)
			require.Equal(t, before["metadata_url"], after["metadata_url"])
			require.Equal(t, before["cert_pem"], after["cert_pem"])
			require.Equal(t, true, after["live"])
		})
	}
}

// TestSaveSAMLConfig_ANonHTTPSURLGeneratesNoCertificate: the scheme is judged
// before the certificate pair is generated, so a refused first save leaves
// nothing behind.
func TestSaveSAMLConfig_ANonHTTPSURLGeneratesNoCertificate(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	sess := adminSession(t, h)

	plain, hits := plainIdP(t)
	res, body := putSAML(t, sess, map[string]any{"metadata_url": plain.URL})
	require.Equal(t, http.StatusBadRequest, res.StatusCode, "body: %s", body)
	require.Zero(t, hits.Load())

	got := adminGet(t, sess, samlPath)
	require.Empty(t, got["cert_pem"], "no certificate may be generated for a refused URL")
	require.Empty(t, h.entriesFor(t, "setting", samlCertEntity), "no certificate audit entry")
}

// TestPatchSettings_RefusesASAMLMetadataURLThatIsNotHTTPS: the settings PATCH
// refuses the same URL with 400 bad_request, and stores nothing.
func TestPatchSettings_RefusesASAMLMetadataURLThatIsNotHTTPS(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	sess := adminSession(t, h)

	good := newFakeSAMLIdP(t)
	res, body := putSAML(t, sess, map[string]any{"metadata_url": good.URL})
	require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", body)

	plain, hits := plainIdP(t)
	u, err := url.Parse(plain.URL)
	require.NoError(t, err)

	for _, raw := range []string{plain.URL, "ftp://" + u.Host + "/m"} {
		res, body := sess.send(t, http.MethodPatch, "/api/v1/admin/settings", map[string]any{"saml_metadata_url": raw})
		require.Equal(t, http.StatusBadRequest, res.StatusCode, "body: %s", body)
		require.Contains(t, string(body), `"bad_request"`)
		require.Contains(t, string(body), "saml_metadata_url")
		require.Contains(t, string(body), "https")
	}
	require.Zero(t, hits.Load(), "nothing may be fetched from a refused URL")
	require.Equal(t, good.URL, adminGet(t, sess, samlPath)["metadata_url"], "the stored URL is unchanged")
}

// TestSAMLSave_AStoredHTTPURLIsNotJudgedAgain: a URL stored before 1.3.0 (an
// http one, from 1.2) still loads at startup, and a save that does not set it
// is not refused over it. The http_url warning keeps asking for https.
func TestSAMLSave_AStoredHTTPURLIsNotJudgedAgain(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	sess := adminSession(t, h)

	plain := newPlainFakeIdP(t, h.cfgBaseURL()+"/api/v1/auth/saml/acs")
	require.NoError(t, h.adminSvc.SetSAMLConfig(ctx, plain.srv.URL, validSAMLCert, validSAMLKey))
	h.srv.InitSAML(ctx)
	require.Equal(t, true, adminGet(t, sess, samlPath)["live"], "a stored legacy URL still loads at startup")

	res, body := sess.send(t, http.MethodPatch, "/api/v1/admin/settings", map[string]any{"oidc_client_id": "x"})
	require.NotEqual(t, http.StatusBadRequest, res.StatusCode, "body: %s", body)

	res, body = sess.send(t, http.MethodPatch, "/api/v1/admin/settings", map[string]any{"saml_cert_pem": validSAMLCert})
	require.NotEqual(t, http.StatusBadRequest, res.StatusCode, "body: %s", body)

	res, body = putSAML(t, sess, map[string]any{"regenerate_cert": true})
	require.NotEqual(t, http.StatusBadRequest, res.StatusCode, "body: %s", body)

	warnings := adminGet(t, sess, "/api/v1/admin/security-warnings")
	refresh, ok := warnings["saml_metadata_refresh"].(map[string]any)
	require.True(t, ok, "the http_url warning is reported: %v", warnings)
	require.Equal(t, "http_url", refresh["problem"])
}
