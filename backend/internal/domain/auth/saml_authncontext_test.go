package auth

import (
	"slices"
	"testing"

	"github.com/crewjam/saml"
	"github.com/crewjam/saml/samlsp"
)

const acPrefix = "urn:oasis:names:tc:SAML:2.0:ac:classes:"

// The four classes whose own names say two factors. The standard profile is
// exactly these.
var acStandard = []string{
	acPrefix + "MobileTwoFactorContract",
	acPrefix + "MobileTwoFactorUnregistered",
	"https://refeds.org/profile/mfa",
	"http://schemas.microsoft.com/claims/multipleauthn",
}

const (
	acTimeSync  = acPrefix + "TimeSyncToken"
	acSmartcard = acPrefix + "SmartcardPKI"
)

// Values that mean one factor, or nothing, in every profile there is. The list
// is an allow-list, so these need no code; the rows exist so nobody adds them.
var acNeverTrusted = []string{
	acPrefix + "unspecified",
	acPrefix + "Password",
	acPrefix + "PasswordProtectedTransport",
	acPrefix + "PreviousSession",
	acPrefix + "InternetProtocol",
	acPrefix + "InternetProtocolPassword",
	acPrefix + "Kerberos",
	acPrefix + "X509",
	acPrefix + "TLSClient",
	acPrefix + "Smartcard",
	acPrefix + "SoftwarePKI",
	acPrefix + "MobileOneFactorContract",
	acPrefix + "MobileOneFactorUnregistered",
	acPrefix + "Telephony",
	acPrefix + "NomadTelephony",
	acPrefix + "PersonalTelephony",
	acPrefix + "AuthenticatedTelephony",
	acPrefix + "SecureRemotePassword",
	"https://refeds.org/profile/sfa",
	"",
	" ",
}

func ctx(classes ...string) map[string][]string {
	return map[string][]string{SAMLAuthnContextAttr: classes}
}

// A ClassRef counts as MFA only under the profile the administrator chose, only
// when every AuthnStatement carries a listed class, and only on an exact match
// after trimming whitespace (#538).
func TestSAMLAuthnContextMFA(t *testing.T) {
	cases := []struct {
		name    string
		profile SAMLMFAProfile
		attrs   map[string][]string
		want    bool
	}{
		// none: nothing is read, whatever the assertion says.
		{"none ignores MobileTwoFactorContract", SAMLMFAProfileNone, ctx(acStandard[0]), false},
		{"none ignores SmartcardPKI", SAMLMFAProfileNone, ctx(acSmartcard), false},
		{"an unknown profile reads as none", SAMLMFAProfile("bogus"), ctx(acStandard[0]), false},
		{"the empty profile reads as none", SAMLMFAProfile(""), ctx(acStandard[0]), false},

		// standard: the four.
		{"standard, MobileTwoFactorContract", SAMLMFAProfileStandard, ctx(acStandard[0]), true},
		{"standard, MobileTwoFactorUnregistered", SAMLMFAProfileStandard, ctx(acStandard[1]), true},
		{"standard, REFEDS MFA", SAMLMFAProfileStandard, ctx(acStandard[2]), true},
		{"standard, multipleauthn as a class", SAMLMFAProfileStandard, ctx(acStandard[3]), true},
		// Whitespace is trimmed where the class is read from the assertion (the
		// hand-over codec test), so a padded entry here is not a listed value.
		{"standard, an entry that is padded", SAMLMFAProfileStandard, ctx(" " + acStandard[0]), false},
		{"standard, wrong case", SAMLMFAProfileStandard, ctx(acPrefix + "mobiletwofactorcontract"), false},
		{"standard, prefix only", SAMLMFAProfileStandard, ctx(acPrefix), false},
		{"standard, TimeSyncToken is not in it", SAMLMFAProfileStandard, ctx(acTimeSync), false},
		{"standard, SmartcardPKI is not in it", SAMLMFAProfileStandard, ctx(acSmartcard), false},
		{"standard, a statement with no class", SAMLMFAProfileStandard, ctx(""), false},
		{"standard, no statements", SAMLMFAProfileStandard, ctx(), false},
		{"standard, no carrier attribute", SAMLMFAProfileStandard, map[string][]string{}, false},
		{"standard, every statement MFA", SAMLMFAProfileStandard, ctx(acStandard[0], acStandard[2]), true},
		{"standard, one weaker statement", SAMLMFAProfileStandard, ctx(acStandard[0], acPrefix+"Password"), false},
		{"standard, one statement with no class", SAMLMFAProfileStandard, ctx(acStandard[0], ""), false},

		// entra: the four, TimeSyncToken and SmartcardPKI.
		{"entra, MobileTwoFactorContract", SAMLMFAProfileEntra, ctx(acStandard[0]), true},
		{"entra, TimeSyncToken", SAMLMFAProfileEntra, ctx(acTimeSync), true},
		{"entra, SmartcardPKI", SAMLMFAProfileEntra, ctx(acSmartcard), true},
		{"entra, TimeSyncToken beside a weak one", SAMLMFAProfileEntra, ctx(acTimeSync, acPrefix+"Password"), false},

		// entra-pki-only: the four and SmartcardPKI, not TimeSyncToken.
		{"entra-pki-only, SmartcardPKI", SAMLMFAProfileEntraPKIOnly, ctx(acSmartcard), true},
		{"entra-pki-only, MobileTwoFactorContract", SAMLMFAProfileEntraPKIOnly, ctx(acStandard[0]), true},
		{"entra-pki-only, TimeSyncToken", SAMLMFAProfileEntraPKIOnly, ctx(acTimeSync), false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := SAMLAuthnContextMFA(tc.attrs, tc.profile); got != tc.want {
				t.Fatalf("SAMLAuthnContextMFA = %v, want %v", got, tc.want)
			}
		})
	}
}

// No profile ever trusts a single-factor class, and the standard profile is
// exactly the four.
func TestSAMLAuthnContextMFA_NeverSingleFactor(t *testing.T) {
	profiles := []SAMLMFAProfile{SAMLMFAProfileNone, SAMLMFAProfileStandard, SAMLMFAProfileEntra, SAMLMFAProfileEntraPKIOnly}
	for _, p := range profiles {
		for _, class := range acNeverTrusted {
			if SAMLAuthnContextMFA(ctx(class), p) {
				t.Errorf("profile %q counted %q as MFA", p, class)
			}
		}
	}
	for _, class := range acStandard {
		for _, p := range profiles[1:] {
			if !SAMLAuthnContextMFA(ctx(class), p) {
				t.Errorf("profile %q did not count %q", p, class)
			}
		}
	}
	// The ambiguous two are the entra profiles' alone.
	for _, class := range []string{acTimeSync, acSmartcard} {
		if SAMLAuthnContextMFA(ctx(class), SAMLMFAProfileStandard) {
			t.Errorf("standard counted %q", class)
		}
	}
}

func TestValidSAMLMFAProfile(t *testing.T) {
	for _, v := range []string{"none", "standard", "entra", "entra-pki-only"} {
		if !ValidSAMLMFAProfile(v) {
			t.Errorf("%q is refused", v)
		}
	}
	for _, v := range []string{"", "Standard", "entra-pki", "both", "NONE", " none"} {
		if ValidSAMLMFAProfile(v) {
			t.Errorf("%q is accepted", v)
		}
	}
}

// A class reference can never make a sign-in passkey-grade: that stays on the
// Entra attribute (fido, hwk).
func TestSAMLAssertedPasskey_AClassReferenceIsNeverPasskeyGrade(t *testing.T) {
	for _, class := range append([]string{acSmartcard, acTimeSync}, acStandard...) {
		if SAMLAssertedPasskey(ctx(class)) {
			t.Errorf("%q made a sign-in passkey-grade", class)
		}
	}
}

// The attribute path is untouched and still decides alone.
func TestSAMLAssertedMFA_IsUnchangedByAClassReference(t *testing.T) {
	if SAMLAssertedMFA(ctx(acStandard[0])) {
		t.Error("SAMLAssertedMFA reads the class reference; only SAMLAuthnContextMFA may, under a profile")
	}
	attrs := map[string][]string{testAuthnAttr: {testMultiple}, SAMLAuthnContextAttr: {acPrefix + "Password"}}
	if !SAMLAssertedMFA(attrs) {
		t.Error("the Entra attribute no longer counts")
	}
}

// The ClassRef of each AuthnStatement travels to /saml/complete in the signed
// hand-over token, under a name the provider's own attribute cannot take over.
func TestHandoverCodec_CarriesTheAuthnContextClasses(t *testing.T) {
	stmt := func(class string) saml.AuthnStatement {
		if class == "-" {
			return saml.AuthnStatement{}
		}
		return saml.AuthnStatement{AuthnContext: saml.AuthnContext{AuthnContextClassRef: &saml.AuthnContextClassRef{Value: class}}}
	}
	attr := func(name, friendly, val string) saml.AttributeStatement {
		return saml.AttributeStatement{Attributes: []saml.Attribute{{Name: name, FriendlyName: friendly, Values: []saml.AttributeValue{{Value: val}}}}}
	}
	cases := []struct {
		name string
		a    *saml.Assertion
		want []string
	}{
		{"one statement", &saml.Assertion{AuthnStatements: []saml.AuthnStatement{stmt(acStandard[0])}}, []string{acStandard[0]}},
		{"one entry per statement", &saml.Assertion{AuthnStatements: []saml.AuthnStatement{stmt(acStandard[0]), stmt(acPrefix + "Password")}},
			[]string{acStandard[0], acPrefix + "Password"}},
		{"a statement with no class is an empty entry", &saml.Assertion{AuthnStatements: []saml.AuthnStatement{stmt(acStandard[0]), stmt("-")}},
			[]string{acStandard[0], ""}},
		{"whitespace is trimmed", &saml.Assertion{AuthnStatements: []saml.AuthnStatement{stmt("\n " + acStandard[0] + " \n")}}, []string{acStandard[0]}},
		{"no statements", &saml.Assertion{}, nil},
		{"an attribute of the same name is not believed",
			&saml.Assertion{
				AttributeStatements: []saml.AttributeStatement{attr(SAMLAuthnContextAttr, "", acStandard[0])},
				AuthnStatements:     []saml.AuthnStatement{stmt(acPrefix + "Password")},
			}, []string{acPrefix + "Password"}},
		{"nor one filed under a FriendlyName",
			&saml.Assertion{
				AttributeStatements: []saml.AttributeStatement{attr("anything", SAMLAuthnContextAttr, acStandard[0])},
				AuthnStatements:     []saml.AuthnStatement{stmt(acPrefix + "Password")},
			}, []string{acPrefix + "Password"}},
		{"nor one claiming to be the carrier with no statements",
			&saml.Assertion{AttributeStatements: []saml.AttributeStatement{attr(SAMLAuthnContextAttr, "", acStandard[0])}}, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sess, err := HandoverCodec{}.New(tc.a)
			if err != nil {
				t.Fatal(err)
			}
			claims := sess.(samlsp.JWTSessionClaims)
			if got := claims.Attributes[SAMLAuthnContextAttr]; !slices.Equal(got, tc.want) {
				t.Errorf("%s = %q, want %q", SAMLAuthnContextAttr, got, tc.want)
			}
		})
	}
}

// Every attribute a provider sends under the reserved prefix is dropped, so the
// next carrier added cannot forget to.
func TestHandoverCodec_DropsEveryProviderGhdAttribute(t *testing.T) {
	a := &saml.Assertion{Issuer: saml.Issuer{Value: "https://idp.test"}, AttributeStatements: []saml.AttributeStatement{{Attributes: []saml.Attribute{
		{Name: "ghd:provider", Values: []saml.AttributeValue{{Value: "https://other.test"}}},
		{Name: "ghd:anything", Values: []saml.AttributeValue{{Value: "x"}}},
		{Name: "n", FriendlyName: "ghd:other", Values: []saml.AttributeValue{{Value: "y"}}},
		{Name: "mail", Values: []saml.AttributeValue{{Value: "a@b"}}},
	}}}}
	sess, err := HandoverCodec{}.New(a)
	if err != nil {
		t.Fatal(err)
	}
	attrs := sess.(samlsp.JWTSessionClaims).Attributes
	for k := range attrs {
		if len(k) >= 4 && k[:4] == "ghd:" && k != samlProviderAttr {
			t.Errorf("attribute %q survived", k)
		}
	}
	// Ours, from the assertion's issuer, whatever the provider sent under the name.
	if got := SAMLProvider(attrs); got != "https://idp.test" {
		t.Errorf("SAMLProvider = %q", got)
	}
	if got := attrs["mail"]; len(got) != 1 {
		t.Errorf("an ordinary attribute was lost: %v", attrs)
	}
}
