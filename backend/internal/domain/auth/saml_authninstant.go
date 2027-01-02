package auth

import (
	"strconv"
	"strings"
	"time"

	"github.com/crewjam/saml"
)

// SAMLAuthnInstantAttr is the session attribute that carries the assertion's
// AuthnInstant from the ACS to /auth/saml/complete in the signed hand-over
// token. The library's session claims keep the assertion's attributes but not
// its authentication statements, so the time has to be put there.
//
// Set from the assertion's AuthnStatement by setSAMLAuthnInstant, which first
// removes any attribute of the same name: an identity provider's attribute
// must not be able to choose the time a sign-in is judged by.
const SAMLAuthnInstantAttr = "ghd:authn_instant"

// setSAMLAuthnInstant records when the identity provider says it authenticated
// the person: the oldest AuthnInstant among the assertion's statements (the
// cautious reading when there are several), in RFC 3339. Nothing is recorded
// for an assertion with none, and SAMLAuthnInstant then reads as absent.
func setSAMLAuthnInstant(attrs map[string][]string, a *saml.Assertion) {
	delete(attrs, SAMLAuthnInstantAttr)
	var oldest time.Time
	for _, st := range a.AuthnStatements {
		if st.AuthnInstant.IsZero() {
			continue
		}
		if oldest.IsZero() || st.AuthnInstant.Before(oldest) {
			oldest = st.AuthnInstant
		}
	}
	if !oldest.IsZero() {
		attrs[SAMLAuthnInstantAttr] = []string{oldest.UTC().Format(time.RFC3339)}
	}
}

// SAMLAuthnInstant is the AuthnInstant a hand-over token carries, zero when
// the assertion had none.
func SAMLAuthnInstant(attrs map[string][]string) time.Time {
	v := attrs[SAMLAuthnInstantAttr]
	if len(v) != 1 {
		return time.Time{}
	}
	t, err := time.Parse(time.RFC3339, v[0])
	if err != nil {
		return time.Time{}
	}
	return t
}

// SAMLAuthTime is the sign-in time in the attribute an administrator named, in
// whole seconds since 1970, as Keycloak writes it. Zero unless there is exactly
// one value and it is such a number: with two, which one is right is a guess.
func SAMLAuthTime(attrs map[string][]string, name string) time.Time {
	v := attrs[name]
	if len(v) != 1 {
		return time.Time{}
	}
	sec, err := strconv.ParseInt(strings.TrimSpace(v[0]), 10, 64)
	if err != nil {
		return time.Time{}
	}
	return time.Unix(sec, 0)
}
