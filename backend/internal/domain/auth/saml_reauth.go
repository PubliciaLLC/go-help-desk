package auth

import (
	"slices"

	"github.com/crewjam/saml"
)

// samlReauthAttr marks, in the signed hand-over token, an assertion that
// answers a request for re-authentication. It is under samlReservedPrefix, so
// an identity provider cannot send it.
const samlReauthAttr = "ghd:reauth"

// setSAMLReauth sets the mark when every subject confirmation answers a request
// in ids. InResponseTo is read because the provider's signature covers it.
func setSAMLReauth(attrs map[string][]string, a *saml.Assertion, ids []string) {
	if a.Subject == nil || len(a.Subject.SubjectConfirmations) == 0 {
		return
	}
	for _, sc := range a.Subject.SubjectConfirmations {
		if sc.SubjectConfirmationData == nil || !slices.Contains(ids, sc.SubjectConfirmationData.InResponseTo) {
			return
		}
	}
	attrs[samlReauthAttr] = []string{"1"}
}

// SAMLReauth reports whether a hand-over token came from an assertion that
// answered a request for re-authentication.
func SAMLReauth(attrs map[string][]string) bool {
	return len(attrs[samlReauthAttr]) == 1
}
