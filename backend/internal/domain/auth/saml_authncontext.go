package auth

import (
	"slices"
	"strings"

	"github.com/crewjam/saml"
)

// SAMLAuthnContextAttr is the hand-over token attribute that carries the
// AuthnContextClassRef of each AuthnStatement of the signed assertion from the
// ACS to /auth/saml/complete (#538), the way SAMLAuthnInstantAttr carries the
// time. One entry per statement, trimmed, and "" for a statement that has no
// class. The library's session claims keep the assertion's attributes but not
// its authentication statements, so the classes have to be put there.
const SAMLAuthnContextAttr = "ghd:authn_context_class"

// samlReservedPrefix marks the attributes this server writes into the
// hand-over token. HandoverCodec.New drops every attribute the identity
// provider sent under it, so a provider cannot choose what the server read
// from the assertion, and the next carrier added cannot forget to.
const samlReservedPrefix = "ghd:"

// dropReservedSAMLAttrs removes every attribute whose key is under the
// reserved prefix. The library files an attribute under its FriendlyName when
// it has one, so a provider can reach a key by either.
func dropReservedSAMLAttrs(attrs map[string][]string) {
	for k := range attrs {
		if strings.HasPrefix(k, samlReservedPrefix) {
			delete(attrs, k)
		}
	}
}

// setSAMLAuthnContext records the ClassRef of each AuthnStatement, in order.
// Nothing is recorded for an assertion with no statement, and the classes then
// read as absent (no MFA).
func setSAMLAuthnContext(attrs map[string][]string, a *saml.Assertion) {
	if len(a.AuthnStatements) == 0 {
		return
	}
	classes := make([]string, 0, len(a.AuthnStatements))
	for _, st := range a.AuthnStatements {
		class := ""
		if ref := st.AuthnContext.AuthnContextClassRef; ref != nil {
			class = strings.TrimSpace(ref.Value)
		}
		classes = append(classes, class)
	}
	attrs[SAMLAuthnContextAttr] = classes
}

// SAMLAuthnContextClasses is the ClassRef of each AuthnStatement a hand-over
// token carries. For the sign-in log line: the values name a method, not a
// person.
func SAMLAuthnContextClasses(attrs map[string][]string) []string {
	return attrs[SAMLAuthnContextAttr]
}

// SAMLMFAProfile is the administrator's statement of which identity provider
// the SAML sign-in goes through, and so which AuthnContextClassRef values mean
// the person used two factors (#538). Each profile is a fixed list in code; the
// administrator chooses a profile, never a value.
//
// The provider is trusted to send a listed class only when MFA ran. One
// configured to send it unconditionally (a hard-coded mapper, a fixed
// "authentication context" setting) makes every sign-in count; that is why the
// default is none and why the settings page says so.
type SAMLMFAProfile string

const (
	// SAMLMFAProfileNone reads no class reference. Only the Entra attribute
	// (SAMLAssertedMFA) can then say MFA ran. The default.
	SAMLMFAProfileNone SAMLMFAProfile = "none"
	// SAMLMFAProfileStandard reads the four classes whose names say two
	// factors, whoever sends them.
	SAMLMFAProfileStandard SAMLMFAProfile = "standard"
	// SAMLMFAProfileEntra adds the two classes Entra ID sends only for MFA but
	// whose standard definitions do not say so: TimeSyncToken (Authenticator
	// code, OATH token) and SmartcardPKI (FIDO2 key, device-bound passkey,
	// Windows Hello, multi-factor certificate).
	SAMLMFAProfileEntra SAMLMFAProfile = "entra"
	// SAMLMFAProfileEntraPKIOnly adds SmartcardPKI alone: the class that
	// stands for a key and a PIN or a biometric, which is two factors by
	// definition, without trusting a one-time code's class.
	SAMLMFAProfileEntraPKIOnly SAMLMFAProfile = "entra-pki-only"
)

// SAML 2.0 authentication context class URIs (urn:oasis:names:tc:SAML:2.0:ac:classes:...).
const (
	samlACPrefix              = "urn:oasis:names:tc:SAML:2.0:ac:classes:"
	samlACTimeSyncToken       = samlACPrefix + "TimeSyncToken"
	samlACSmartcardPKI        = samlACPrefix + "SmartcardPKI"
	samlACMobileTwoFactorC    = samlACPrefix + "MobileTwoFactorContract"
	samlACMobileTwoFactorUnre = samlACPrefix + "MobileTwoFactorUnregistered"
)

// samlMFAClassesStandard are the values whose definition is two factors.
// Matched exactly, after trimming whitespace; case matters (they are URIs).
//
//   - MobileTwoFactorContract and MobileTwoFactorUnregistered: SAML 2.0 authn
//     contexts. Entra ID sends the first when another factor is also completed.
//   - https://refeds.org/profile/mfa: the REFEDS MFA Profile (Shibboleth,
//     SimpleSAMLphp, research and education federations).
//   - http://schemas.microsoft.com/claims/multipleauthn: the value AD FS acts on
//     as a request for MFA, and Entra expects for inbound federated MFA.
//
// Never here, so never counted: unspecified, Password, PasswordProtectedTransport,
// PreviousSession, InternetProtocol(Password), Kerberos, X509, TLSClient,
// Smartcard, SoftwarePKI, MobileOneFactor*, Telephony and its variants,
// SecureRemotePassword, and https://refeds.org/profile/sfa. A test holds the
// list to that.
var samlMFAClassesStandard = []string{
	samlACMobileTwoFactorC,
	samlACMobileTwoFactorUnre,
	"https://refeds.org/profile/mfa",
	samlMultipleAuthn,
}

// ValidSAMLMFAProfile reports whether v is one of the four profiles, written
// exactly. For the settings endpoint, which refuses anything else.
func ValidSAMLMFAProfile(v string) bool {
	switch SAMLMFAProfile(v) {
	case SAMLMFAProfileNone, SAMLMFAProfileStandard, SAMLMFAProfileEntra, SAMLMFAProfileEntraPKIOnly:
		return true
	}
	return false
}

// classes is the list the profile reads. A value that is not a profile reads
// nothing: the direction that recognises less.
func (p SAMLMFAProfile) classes() []string {
	switch p {
	case SAMLMFAProfileStandard:
		return samlMFAClassesStandard
	case SAMLMFAProfileEntra:
		return slices.Concat(samlMFAClassesStandard, []string{samlACTimeSyncToken, samlACSmartcardPKI})
	case SAMLMFAProfileEntraPKIOnly:
		return slices.Concat(samlMFAClassesStandard, []string{samlACSmartcardPKI})
	}
	return nil
}

// SAMLAuthnContextMFA reports whether the assertion's authentication contexts
// say the user completed two factors, under the profile the administrator
// chose: at least one AuthnStatement, and every one of them carries a class the
// profile lists. "Every" is the cautious reading, as the oldest AuthnInstant is
// for the time: a statement with no class, or one weaker one, fails closed.
//
// This is one of two ways an assertion proves a factor; the other is the Entra
// attribute (SAMLAssertedMFA). A class never makes a sign-in passkey-grade:
// that stays on the attribute (SAMLAssertedPasskey), because a class such as
// SmartcardPKI covers smartcards and certificates as well as passkeys.
func SAMLAuthnContextMFA(attrs map[string][]string, p SAMLMFAProfile) bool {
	classes := attrs[SAMLAuthnContextAttr]
	if len(classes) == 0 {
		return false
	}
	listed := p.classes()
	return slices.IndexFunc(classes, func(c string) bool { return !slices.Contains(listed, c) }) < 0
}
