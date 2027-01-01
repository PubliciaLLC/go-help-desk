package auth

import "github.com/crewjam/saml"

// samlProviderAttr carries, in the signed hand-over token, the entity ID of the
// identity provider that signed the assertion: the token itself is signed by us
// and names nobody else, and the provider can be changed between the assertion
// and the sign-in. Under samlReservedPrefix, so a provider cannot send it.
const samlProviderAttr = "ghd:provider"

// setSAMLProvider records the assertion's issuer, which the library has already
// held to the metadata's entity ID.
func setSAMLProvider(attrs map[string][]string, a *saml.Assertion) {
	attrs[samlProviderAttr] = []string{a.Issuer.Value}
}

// SAMLProvider is the entity ID a hand-over token's assertion came from, "" for a
// token that does not say.
func SAMLProvider(attrs map[string][]string) string {
	if v := attrs[samlProviderAttr]; len(v) == 1 {
		return v[0]
	}
	return ""
}
