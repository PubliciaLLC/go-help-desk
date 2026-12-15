package server_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
)

// A metadata URL a save sets must load. Both doors (PUT /admin/saml and the
// settings PATCH) fetch it before anything is generated or stored, and refuse
// with a fixed message when it does not: the fetch error goes to the log only.
// See DESIGN.md, SAML, "IdP metadata".

const marker = "INTERNAL-ONLY: aws_secret_access_key=PROBE-SECRET-42"

// unloadableIdP is one way a metadata URL can fail to load.
type unloadableIdP struct {
	name string
	url  string
	// leak is text the fetch error would carry and the answer must not.
	leak []string
	// plainHits is non-nil for the redirect case: the http side must stay at 0.
	plainHits *atomic.Int64
}

// unloadableIdPs serves every failure the refusal has to cover. The redirect
// case gives the harness the client that trusts its TLS server.
func unloadableIdPs(t *testing.T, h *harness) []unloadableIdP {
	t.Helper()
	forbidden := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(marker))
	}))
	t.Cleanup(forbidden.Close)
	page := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("<html><body>INTERNAL-PAGE</body></html>"))
	}))
	t.Cleanup(page.Close)
	dead := httptest.NewTLSServer(http.NotFoundHandler())
	deadURL := dead.URL
	dead.Close()
	plain, hits := plainIdP(t)
	redirecting := redirectingTLSIdP(t, plain.URL+"/metadata")
	h.srv.SetSAMLMetadataClientForTest(redirecting.Client())

	return []unloadableIdP{
		{name: "403 with a body", url: forbidden.URL, leak: []string{marker, "PROBE-SECRET", "403"}},
		{name: "closed port", url: deadURL, leak: []string{"connection refused"}},
		{name: "an HTML page", url: page.URL, leak: []string{"INTERNAL-PAGE", "html", "EntityDescriptor"}},
		{name: "no signing certificate", url: certlessIdP(t).URL, leak: []string{"signing certificate"}},
		{name: "https redirecting to http", url: redirecting.URL, leak: []string{"redirects to http"}, plainHits: hits},
	}
}

func (c unloadableIdP) noLeak(t *testing.T, body []byte) {
	t.Helper()
	u, err := url.Parse(c.url)
	require.NoError(t, err)
	for _, l := range append(c.leak, u.Host) {
		require.NotContains(t, string(body), l)
	}
}

func errMessage(t *testing.T, body []byte) string {
	t.Helper()
	var e struct{ Error struct{ Message string } }
	require.NoError(t, json.Unmarshal(body, &e), "body: %s", body)
	return e.Error.Message
}

// seedLiveSAML stores a loadable configuration through PUT and returns its URL.
func seedLiveSAML(t *testing.T, sess *session) string {
	t.Helper()
	good := newFakeSAMLIdP(t).URL
	res, body := putSAML(t, sess, map[string]any{"metadata_url": good})
	require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", body)
	got := adminGet(t, sess, samlPath)
	require.Equal(t, true, got["live"], "precondition")
	return good
}

func TestSaveSAMLConfig_RefusesAMetadataURLThatCannotBeLoaded(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	sess := adminSession(t, h)
	good := seedLiveSAML(t, sess)

	for _, tc := range unloadableIdPs(t, h) {
		t.Run(tc.name, func(t *testing.T) {
			res, body := putSAML(t, sess, map[string]any{
				"metadata_url": tc.url, "cert_pem": validSAMLCert, "key_pem": validSAMLKey,
			})
			require.Equal(t, http.StatusBadRequest, res.StatusCode, "body: %s", body)
			require.Equal(t, "invalid_saml_metadata", errCode(t, body))
			msg := errMessage(t, body)
			require.Contains(t, msg, "metadata_url")
			require.Contains(t, msg, "could not be loaded")
			require.NotContains(t, msg, "SAML config saved")
			tc.noLeak(t, body)
			if tc.plainHits != nil {
				require.Equal(t, int64(0), tc.plainHits.Load(), "the http redirect target was requested")
			}

			got := adminGet(t, sess, samlPath)
			require.Equal(t, good, got["metadata_url"], "nothing was stored")
			require.Equal(t, true, got["live"], "the running configuration is kept")
		})
	}
}

func TestSaveSAMLConfig_ARefusedFirstSaveGeneratesNoPair(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	sess := adminSession(t, h)

	res, body := putSAML(t, sess, map[string]any{"metadata_url": brokenIdP(t)})
	require.Equal(t, http.StatusBadRequest, res.StatusCode, "body: %s", body)

	got := adminGet(t, sess, samlPath)
	require.Equal(t, "", got["cert_pem"], "a refused save generates no pair")
	require.Equal(t, "", got["metadata_url"])
	require.Empty(t, h.entriesFor(t, "setting", samlCertEntity), "no saml_cert_generated entry")
}

// Pins that the refusal stays narrow: a save that does not set the URL is not
// judged by it. Its stored URL being down is the old warning, not a refusal.
func TestSaveSAMLConfig_AStoredURLThatIsDownIsNotJudgedAgain(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	sess := adminSession(t, h)
	idp := newFakeSAMLIdP(t)
	res, body := putSAML(t, sess, map[string]any{"metadata_url": idp.URL})
	require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", body)
	idp.Close()

	res, body = putSAML(t, sess, map[string]any{"regenerate_cert": true})
	require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)
	var out struct {
		Warning string `json:"warning"`
	}
	require.NoError(t, json.Unmarshal(body, &out))
	require.Contains(t, out.Warning, "could not be loaded")

	got := adminGet(t, sess, samlPath)
	require.Equal(t, idp.URL, got["metadata_url"])
	require.Equal(t, true, got["live"])
}

func TestPatchSettings_RefusesASAMLMetadataURLThatCannotBeLoaded(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	sess := adminSession(t, h)
	good := seedLiveSAML(t, sess)

	for _, tc := range unloadableIdPs(t, h) {
		t.Run(tc.name, func(t *testing.T) {
			res, body := sess.send(t, http.MethodPatch, "/api/v1/admin/settings", map[string]any{
				"saml_metadata_url": tc.url, "site_name": "changed-by-refused-patch",
			})
			require.Equal(t, http.StatusBadRequest, res.StatusCode, "body: %s", body)
			require.Equal(t, "bad_request", errCode(t, body))
			msg := errMessage(t, body)
			require.Contains(t, msg, "saml_metadata_url")
			require.Contains(t, msg, "could not be loaded")
			tc.noLeak(t, body)
			if tc.plainHits != nil {
				require.Equal(t, int64(0), tc.plainHits.Load(), "the http redirect target was requested")
			}

			got := adminGet(t, sess, samlPath)
			require.Equal(t, good, got["metadata_url"], "nothing was stored")
			require.Equal(t, true, got["live"])
			name, _ := h.adminSvc.GetString(context.Background(), admin.KeySiteName)
			require.NotEqual(t, "changed-by-refused-patch", name, "the whole body is refused")
		})
	}
}

// The check does not wait for a complete pair: PATCH never generates one, so
// the rule is "a URL you set must load" on both doors.
func TestPatchSettings_ASAMLMetadataURLIsCheckedEvenWithoutAPair(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	sess := adminSession(t, h)

	res, body := sess.send(t, http.MethodPatch, "/api/v1/admin/settings", map[string]any{"saml_metadata_url": brokenIdP(t)})
	require.Equal(t, http.StatusBadRequest, res.StatusCode, "body: %s", body)
	require.Equal(t, "", adminGet(t, sess, samlPath)["metadata_url"], "the URL is not stored")
	require.False(t, strings.Contains(string(body), "SAML config saved"))
}
