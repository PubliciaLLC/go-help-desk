package server

import (
	"testing"

	"github.com/crewjam/saml"
	"github.com/crewjam/saml/samlsp"
	"github.com/stretchr/testify/require"
)

// What an administrator's "the provider requires signed requests" is about: the
// provider, its sign-in addresses and our own name. Not either certificate.
func TestSAMLRequestRoute(t *testing.T) {
	mw := func(change func(*saml.ServiceProvider)) *samlsp.Middleware {
		m := &samlsp.Middleware{ServiceProvider: saml.ServiceProvider{
			EntityID: "https://help.example.com/metadata",
			IDPMetadata: &saml.EntityDescriptor{
				EntityID: "https://idp.example.com",
				IDPSSODescriptors: []saml.IDPSSODescriptor{{SingleSignOnServices: []saml.Endpoint{
					{Binding: saml.HTTPRedirectBinding, Location: "https://idp.example.com/redirect"},
					{Binding: saml.HTTPPostBinding, Location: "https://idp.example.com/post"},
				}}},
			},
		}}
		change(&m.ServiceProvider)
		return m
	}
	before := samlRequestRoute(mw(func(*saml.ServiceProvider) {}))
	sso := func(sp *saml.ServiceProvider) []saml.Endpoint {
		return sp.IDPMetadata.IDPSSODescriptors[0].SingleSignOnServices
	}
	for name, tc := range map[string]struct {
		change func(*saml.ServiceProvider)
		same   bool
	}{
		"the provider renews its certificate": {func(sp *saml.ServiceProvider) {
			sp.IDPMetadata.IDPSSODescriptors[0].KeyDescriptors = []saml.KeyDescriptor{{Use: "signing"}}
		}, true},
		"we renew ours":            {func(sp *saml.ServiceProvider) { sp.SignatureMethod = "another" }, true},
		"another provider":         {func(sp *saml.ServiceProvider) { sp.IDPMetadata.EntityID = "https://other.example.com" }, false},
		"another redirect address": {func(sp *saml.ServiceProvider) { sso(sp)[0].Location += "2" }, false},
		"another post address":     {func(sp *saml.ServiceProvider) { sso(sp)[1].Location += "2" }, false},
		"another name of our own":  {func(sp *saml.ServiceProvider) { sp.EntityID += "2" }, false},
	} {
		t.Run(name, func(t *testing.T) {
			require.Equal(t, tc.same, samlRequestRoute(mw(tc.change)) == before)
		})
	}
}
