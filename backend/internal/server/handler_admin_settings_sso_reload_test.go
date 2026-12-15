package server_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// PATCH /admin/settings used to store the SAML and OIDC keys and leave the
// running provider as it was, so a saved change did nothing until a restart
// (#619). PUT /admin/saml and PUT /admin/oidc load what they save; the PATCH
// door does too now.

func adminGet(t *testing.T, s *session, path string) map[string]any {
	t.Helper()
	res, body := s.send(t, http.MethodGet, path, nil)
	require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)
	var out map[string]any
	require.NoError(t, json.Unmarshal(body, &out))
	return out
}

func TestPatchSettings_ReloadsSAML(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	sess := adminSession(t, h)
	idp := newFakeIdP(t, h.cfgBaseURL()+"/api/v1/auth/saml/acs")

	require.Equal(t, false, adminGet(t, sess, "/api/v1/admin/saml")["live"], "precondition")

	res, body := sess.send(t, http.MethodPatch, "/api/v1/admin/settings", map[string]any{
		"saml_metadata_url": idp.srv.URL, "saml_cert_pem": validSAMLCert, "saml_key_pem": validSAMLKey,
	})
	require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", body)

	require.Equal(t, true, adminGet(t, sess, "/api/v1/admin/saml")["live"],
		"the saved configuration is the running one")
	login := h.rawGet(t, "/api/v1/auth/saml/login", nil)
	login.Body.Close()
	require.Equal(t, http.StatusFound, login.StatusCode)
}

// The reload after the write can still fail: a body that does not set the URL
// (here a certificate and key) is saved, the running handler is kept, and the
// caller is told, in words that do not echo what the fetch said about whatever
// the stored URL pointed at.
func TestPatchSettings_SAMLReloadFailureWarnsAndKeepsTheLiveHandler(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	sess := adminSession(t, h)
	idp := newFakeIdP(t, h.cfgBaseURL()+"/api/v1/auth/saml/acs")
	res, body := sess.send(t, http.MethodPatch, "/api/v1/admin/settings", map[string]any{
		"saml_metadata_url": idp.srv.URL, "saml_cert_pem": validSAMLCert, "saml_key_pem": validSAMLKey,
	})
	require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", body)

	// The stored URL stops answering; the reload refetches it and fails.
	idp.srv.Close()

	res, body = sess.send(t, http.MethodPatch, "/api/v1/admin/settings", map[string]any{
		"saml_cert_pem": validSAMLCert, "saml_key_pem": validSAMLKey,
	})
	require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)
	var out struct {
		Warning string `json:"warning"`
	}
	require.NoError(t, json.Unmarshal(body, &out))
	require.Contains(t, out.Warning, "SAML config saved, but the identity provider metadata could not be loaded")
	require.False(t, strings.Contains(string(body), "EntityDescriptor") || strings.Contains(string(body), idp.srv.URL),
		"the failure text is not echoed: %s", body)

	require.Equal(t, true, adminGet(t, sess, "/api/v1/admin/saml")["live"], "the working handler is kept")
}

// Blanking a field is a reload too: a handler that can no longer be built is
// cleared, as PUT does.
func TestPatchSettings_ClearingSAMLUnloadsIt(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	sess := adminSession(t, h)
	idp := newFakeIdP(t, h.cfgBaseURL()+"/api/v1/auth/saml/acs")
	res, body := sess.send(t, http.MethodPatch, "/api/v1/admin/settings", map[string]any{
		"saml_metadata_url": idp.srv.URL, "saml_cert_pem": validSAMLCert, "saml_key_pem": validSAMLKey,
	})
	require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", body)

	require.Equal(t, true, adminGet(t, sess, "/api/v1/admin/saml")["live"], "precondition")

	res, body = sess.send(t, http.MethodPatch, "/api/v1/admin/settings", map[string]any{"saml_key_pem": ""})
	require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", body)
	require.Equal(t, false, adminGet(t, sess, "/api/v1/admin/saml")["live"])
}

func TestPatchSettings_ReloadsOIDC(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	sess := adminSession(t, h)
	idp := tlsIdP(t)

	require.Equal(t, false, adminGet(t, sess, "/api/v1/admin/oidc")["live"], "precondition")

	res, body := sess.send(t, http.MethodPatch, "/api/v1/admin/settings", map[string]any{
		"oidc_enabled": true, "oidc_issuer_url": idp.issuer(),
		"oidc_client_id": idp.clientID, "oidc_client_secret": idp.clientSecret,
	})
	require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", body)
	require.Equal(t, true, adminGet(t, sess, "/api/v1/admin/oidc")["live"])

	res, body = sess.send(t, http.MethodPatch, "/api/v1/admin/settings", map[string]any{"oidc_enabled": false})
	require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", body)
	require.Equal(t, false, adminGet(t, sess, "/api/v1/admin/oidc")["live"], "turning it off unloads it")
}

// A save whose discovery fails is refused (see TestSaveOIDCConfig_RefusesAnIssuerThatCannotBeLoaded),
// so this warning is the rare case of an identity provider that answered the
// check and not the reload that follows the write: the running provider is
// kept, the settings stay saved, and the caller is told, in words that do not
// echo what the fetch said.
func TestPatchSettings_OIDCReloadFailureWarnsAndKeepsTheLiveProvider(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	sess := adminSession(t, h)
	idp := tlsIdP(t)
	res, body := sess.send(t, http.MethodPatch, "/api/v1/admin/settings", map[string]any{
		"oidc_enabled": true, "oidc_issuer_url": idp.issuer(),
		"oidc_client_id": idp.clientID, "oidc_client_secret": idp.clientSecret,
	})
	require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", body)

	// Down from the request after next: the check passes, the reload does not.
	other := tlsIdP(t)
	other.downFrom.Store(other.hits.Load() + 2)

	res, body = sess.send(t, http.MethodPatch, "/api/v1/admin/settings", map[string]any{"oidc_issuer_url": other.issuer()})
	require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)
	var out struct {
		Warning string `json:"warning"`
	}
	require.NoError(t, json.Unmarshal(body, &out))
	require.Contains(t, out.Warning, "OIDC config saved, but the identity provider could not be reached")
	require.NotContains(t, string(body), other.issuer(), "the failure text is not echoed")
	require.Equal(t, true, h.srv.OIDCReachableForTest(), "the working provider is kept")
}
