package server_test

import (
	"context"
	"encoding/xml"
	"io"
	"net/http"
	"testing"

	"github.com/crewjam/saml"
	"github.com/stretchr/testify/require"
)

// The metadata an administrator hands the identity provider names only what
// the app serves: one POST assertion consumer, no single logout and no
// HTTP-Artifact binding.
func TestSAMLMetadata_AdvertisesOnlyWhatIsServed(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	require.NoError(t, h.adminSvc.SetSAMLConfig(ctx, "", validSAMLCert, validSAMLKey))
	require.NoError(t, h.adminSvc.SetSAMLMetadataXML(ctx, samlIDPMetadataXML))
	h.srv.InitSAML(ctx)

	res := h.rawGet(t, "/api/v1/auth/saml/metadata", nil)
	defer res.Body.Close()
	raw, err := io.ReadAll(res.Body)
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, res.StatusCode, string(raw))
	require.Equal(t, "application/samlmetadata+xml", res.Header.Get("Content-Type"))

	var md saml.EntityDescriptor
	require.NoError(t, xml.Unmarshal(raw, &md))
	require.Len(t, md.SPSSODescriptors, 1)
	sp := md.SPSSODescriptors[0]
	require.Empty(t, sp.SingleLogoutServices)
	var bindings []string
	for _, acs := range sp.AssertionConsumerServices {
		bindings = append(bindings, acs.Binding)
	}
	require.Equal(t, []string{saml.HTTPPostBinding}, bindings)
	require.NotContains(t, string(raw), "saml/slo")
	require.NotContains(t, string(raw), "HTTP-Artifact")
}
