package auth

import (
	"encoding/json"
	"slices"
)

// OIDCMFAProfile is the administrator's statement of what the provider's amr
// and acr claims mean, the OIDC twin of SAMLMFAProfile (#538). Each profile is
// fixed in code; the administrator chooses a profile, never a value.
//
// The provider is trusted to send a recognised value only when it happened. One
// configured to send it unconditionally (a hard-coded claim mapper) makes every
// sign-in count, and so does a step of its sign-in flow that is given a method
// it does not perform; that is why the default is none and why the settings
// page says so.
//
// Under every profile, today's reading holds: the literal amr value mfa counts
// (Entra, Okta and others send it), and fido or hwk is a passkey-grade sign-in
// (AssertedPasskey, read apart from this), which is also a proved factor. A
// profile only adds.
type OIDCMFAProfile string

const (
	// OIDCMFAProfileNone reads amr as written: mfa, fido, hwk. The default.
	OIDCMFAProfileNone OIDCMFAProfile = "none"
	// OIDCMFAProfileStandard adds the acr value of the REFEDS MFA Profile.
	OIDCMFAProfileStandard OIDCMFAProfile = "standard"
	// OIDCMFAProfileFactors adds amr naming two different factor classes, which
	// is what Keycloak's AMR mapper sends after a one-time code: pwd and otp.
	OIDCMFAProfileFactors OIDCMFAProfile = "factors"
)

// oidcACRRefedsMFA is the acr value the REFEDS MFA Profile defines. Matched
// exactly: it is a URI, and case and padding matter.
const oidcACRRefedsMFA = "https://refeds.org/profile/mfa"

// ValidOIDCMFAProfile reports whether v is one of the three profiles, written
// exactly. For the settings endpoint, which refuses anything else.
func ValidOIDCMFAProfile(v string) bool {
	switch OIDCMFAProfile(v) {
	case OIDCMFAProfileNone, OIDCMFAProfileStandard, OIDCMFAProfileFactors:
		return true
	}
	return false
}

// factorClass is the kind of thing an RFC 8176 method is.
type factorClass int

const (
	knowledge  factorClass = iota + 1 // something the person knows
	possession                        // something the person holds
	inherence                         // something the person is
)

// oidcAMRClasses lists the RFC 8176 values that name one factor, and which. A
// value not here is not a factor and never counts toward two:
//
//   - mfa is read by itself, not as a factor; fido names a passkey, which is
//     read by AssertedPasskey.
//   - sms and tel: a phone network is the weakest possession, and SAML's
//     profiles refuse the Telephony classes for the same reason.
//   - mca (several channels, one factor), geo and rba (risk and place, not a
//     factor), user (presence), wia (a Windows sign-in, whose own factors it
//     does not say), and any value a provider invents (totp, x509, ...).
//
// Matched exactly, lower case, as RFC 8176 writes them.
var oidcAMRClasses = map[string]factorClass{
	"pwd": knowledge, "pin": knowledge, "kba": knowledge,
	"otp": possession, "swk": possession, "hwk": possession, "sc": possession,
	"face": inherence, "fpt": inherence, "iris": inherence, "retina": inherence, "vbm": inherence,
}

// twoFactorClasses reports whether amr names at least two different classes.
// Two values of one class are one factor (a password and a PIN), and a value
// repeated is one value.
func twoFactorClasses(amr []string) bool {
	var seen factorClass
	for _, m := range amr {
		c, ok := oidcAMRClasses[m]
		if !ok {
			continue
		}
		if seen != 0 && seen != c {
			return true
		}
		seen = c
	}
	return false
}

// acrValue is the acr claim: a string (OIDC Core 2). Anything else (a number,
// a list, null) reads as absent and is never an error, as amr and auth_time:
// a provider's odd value must not turn a sign-in into a 500.
type acrValue string

func (a *acrValue) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		*a = ""
		return nil
	}
	*a = acrValue(s)
	return nil
}

// AssertedMFAUnder reports whether the provider says the user completed a
// second factor, under the profile the administrator chose. An unrecognised
// profile reads as none. A class never makes a sign-in passkey-grade: that
// stays with AssertedPasskey, which the caller reads separately (a passkey-grade
// sign-in is also a proved factor, as signInSSO has it).
func (c OIDCClaims) AssertedMFAUnder(p OIDCMFAProfile) bool {
	if slices.Contains(c.AMR, "mfa") {
		return true
	}
	switch p {
	case OIDCMFAProfileStandard:
		return string(c.ACR) == oidcACRRefedsMFA
	case OIDCMFAProfileFactors:
		return string(c.ACR) == oidcACRRefedsMFA || twoFactorClasses(c.AMR)
	}
	return false
}

// MFAValuesForLog is what the sign-in log line names: the provider's acr and
// amr values, each cut, since a provider chooses them. Method names, not a
// person.
func (c OIDCClaims) MFAValuesForLog() (acr string, amr []string) {
	const maxValues, maxLen = 16, 64
	cut := func(s string) string {
		if len(s) > maxLen {
			return s[:maxLen]
		}
		return s
	}
	for i, m := range c.AMR {
		if i == maxValues {
			break
		}
		amr = append(amr, cut(m))
	}
	return cut(string(c.ACR)), amr
}
