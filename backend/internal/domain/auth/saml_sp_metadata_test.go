package auth_test

import (
	"context"
	"testing"

	"github.com/crewjam/saml"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
)

// The SP metadata is what an administrator hands the identity provider. The
// library's advertises a single logout service and an HTTP-Artifact assertion
// consumer; this app serves neither, so a provider registered from it was
// pointed at routes that do not work.
func TestSPMetadata_AdvertisesOnlyWhatIsServed(t *testing.T) {
	for _, base := range []string{"https://helpdesk.example.com", "http://localhost:8080"} {
		t.Run(base, func(t *testing.T) {
			certPEM, keyPEM := selfSignedSP(t)
			mw, err := auth.NewSAMLMiddleware(context.Background(), auth.SAMLConfig{
				BaseURL: base, MetadataXML: []byte(samlIDPMetadataXML), CertPEM: certPEM, KeyPEM: keyPEM,
			})
			require.NoError(t, err)

			md := auth.SPMetadata(&mw.ServiceProvider)
			require.Len(t, md.SPSSODescriptors, 1)
			sp := md.SPSSODescriptors[0]
			require.Empty(t, sp.SingleLogoutServices, "single logout is not supported")
			require.Len(t, sp.AssertionConsumerServices, 1)
			acs := sp.AssertionConsumerServices[0]
			require.Equal(t, saml.HTTPPostBinding, acs.Binding)
			require.Equal(t, base+"/api/v1/auth/saml/acs", acs.Location)
			require.Equal(t, 1, acs.Index)

			lib := mw.ServiceProvider.Metadata().SPSSODescriptors[0]
			require.Equal(t, []saml.NameIDFormat{saml.PersistentNameIDFormat}, sp.NameIDFormats)
			require.Equal(t, lib.KeyDescriptors, sp.KeyDescriptors, "nothing else is touched")
		})
	}
}
