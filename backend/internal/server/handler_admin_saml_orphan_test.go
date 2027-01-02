package server_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// TestSaveSAMLConfig_RefusesWhenItWouldOrphanTheInstance is the SAML twin of
// TestSaveOIDCConfig_RefusesWhenItWouldOrphanTheInstance: the only active
// administrator has no password and signs in through SAML, and the save would
// take SAML away. The first save, with a second administrator who has a password,
// shows that SAML was really on before the refused one.
func TestSaveSAMLConfig_RefusesWhenItWouldOrphanTheInstance(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()

	only, err := h.userSvc.Create(ctx, user.CreateUserInput{
		Email: "sole-saml-admin@test.local", DisplayName: "SAML Admin", Role: user.RoleAdmin, SAMLSubject: "sole-saml-admin-sub", SAMLProvider: samlTestEntityID,
	})
	require.NoError(t, err)
	cookie := h.sessionOf(t, only)
	idp := newFakeSAMLIdP(t)
	res := h.doSession(t, cookie, http.MethodPut, "/api/v1/admin/saml",
		map[string]any{"metadata_url": idp.URL, "cert_pem": validSAMLCert, "key_pem": validSAMLKey})
	body := readBody(t, res)
	require.Equal(t, http.StatusNoContent, res.StatusCode, "turning SAML on; body: %s", body)

	require.NoError(t, h.userSvc.SetRole(ctx, h.adminID, user.RoleStaff, nil))
	res = h.doSession(t, cookie, http.MethodPut, "/api/v1/admin/saml",
		map[string]any{"metadata_url": "", "cert_pem": "", "key_pem": ""})
	body = readBody(t, res)
	require.Equal(t, http.StatusBadRequest, res.StatusCode, "body: %s", body)

	url, cert, key := samlSettings(t, h.adminSvc, ctx)
	require.Equal(t, []string{idp.URL, validSAMLCert, validSAMLKey}, []string{url, cert, key}, "the refused save must not be stored")
	res = h.doSession(t, cookie, http.MethodGet, "/api/v1/admin/saml", nil)
	var now struct {
		Live bool `json:"live"`
	}
	require.NoError(t, json.Unmarshal([]byte(readBody(t, res)), &now))
	require.True(t, now.Live, "the refused save must leave SAML sign-in running")
}
