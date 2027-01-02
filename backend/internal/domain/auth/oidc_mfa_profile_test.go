package auth

import (
	"encoding/json"
	"testing"
)

// #538 for OIDC (stage 4). The profile is the administrator's statement of what
// the provider's amr and acr claims mean. A class never makes a sign-in
// passkey-grade, and nothing the provider sends makes a pwd-only sign-in count.

const refedsMFA = "https://refeds.org/profile/mfa"

func claimsFrom(t *testing.T, raw string) OIDCClaims {
	t.Helper()
	var c OIDCClaims
	if err := json.Unmarshal([]byte(raw), &c); err != nil {
		t.Fatalf("%s: %v", raw, err)
	}
	return c
}

func TestOIDCClaims_AssertedMFAUnder(t *testing.T) {
	const (
		none     = OIDCMFAProfileNone
		standard = OIDCMFAProfileStandard
		factors  = OIDCMFAProfileFactors
	)
	cases := []struct {
		name string
		raw  string
		want map[OIDCMFAProfile]bool
	}{
		// Read as written today, under every profile.
		{"literal mfa", `{"amr":["pwd","mfa"]}`, map[OIDCMFAProfile]bool{none: true, standard: true, factors: true}},
		// fido and hwk are passkey-grade (AssertedPasskey, read apart), not a class.
		{"fido alone", `{"amr":["fido"]}`, map[OIDCMFAProfile]bool{none: false, standard: false, factors: false}},
		{"hwk alone", `{"amr":["hwk"]}`, map[OIDCMFAProfile]bool{none: false, standard: false, factors: false}},
		{"nothing", `{}`, map[OIDCMFAProfile]bool{none: false, standard: false, factors: false}},
		{"pwd only", `{"amr":["pwd"]}`, map[OIDCMFAProfile]bool{none: false, standard: false, factors: false}},
		{"mfa in capitals", `{"amr":["MFA"]}`, map[OIDCMFAProfile]bool{none: false, standard: false, factors: false}},

		// REFEDS MFA in acr: standard and up.
		{"REFEDS MFA acr", `{"acr":"` + refedsMFA + `"}`, map[OIDCMFAProfile]bool{none: false, standard: true, factors: true}},
		{"REFEDS MFA acr with padding is not the value", `{"acr":" ` + refedsMFA + ` "}`, map[OIDCMFAProfile]bool{none: false, standard: false, factors: false}},
		{"REFEDS single-factor profile", `{"acr":"https://refeds.org/profile/sfa"}`, map[OIDCMFAProfile]bool{none: false, standard: false, factors: false}},
		{"Keycloak's numeric-looking acr", `{"acr":"1"}`, map[OIDCMFAProfile]bool{none: false, standard: false, factors: false}},
		{"SAML unspecified as an acr", `{"acr":"urn:oasis:names:tc:SAML:2.0:ac:classes:unspecified"}`, map[OIDCMFAProfile]bool{none: false, standard: false, factors: false}},
		{"acr that is a number is absent, never an error", `{"acr":1}`, map[OIDCMFAProfile]bool{none: false, standard: false, factors: false}},
		{"acr that is a list is absent", `{"acr":["` + refedsMFA + `"]}`, map[OIDCMFAProfile]bool{none: false, standard: false, factors: false}},

		// Two distinct RFC 8176 classes: factors only.
		{"Keycloak after an OTP", `{"amr":["pwd","otp"]}`, map[OIDCMFAProfile]bool{none: false, standard: false, factors: true}},
		{"order does not matter", `{"amr":["otp","pwd"]}`, map[OIDCMFAProfile]bool{none: false, standard: false, factors: true}},
		{"a single string amr is one value", `{"amr":"pwd"}`, map[OIDCMFAProfile]bool{none: false, standard: false, factors: false}},
		{"knowledge and inherence", `{"amr":["pin","fpt"]}`, map[OIDCMFAProfile]bool{none: false, standard: false, factors: true}},
		{"possession and inherence", `{"amr":["swk","face"]}`, map[OIDCMFAProfile]bool{none: false, standard: false, factors: true}},
		{"a repeated value is one factor", `{"amr":["pwd","pwd"]}`, map[OIDCMFAProfile]bool{none: false, standard: false, factors: false}},
		{"two of one class is one factor", `{"amr":["pwd","pin"]}`, map[OIDCMFAProfile]bool{none: false, standard: false, factors: false}},
		{"two possession values are one factor", `{"amr":["otp","sc"]}`, map[OIDCMFAProfile]bool{none: false, standard: false, factors: false}},
		{"a phone network is not counted", `{"amr":["pwd","sms"]}`, map[OIDCMFAProfile]bool{none: false, standard: false, factors: false}},
		{"a call is not counted", `{"amr":["pwd","tel"]}`, map[OIDCMFAProfile]bool{none: false, standard: false, factors: false}},
		{"risk and location are not factors", `{"amr":["pwd","rba","geo"]}`, map[OIDCMFAProfile]bool{none: false, standard: false, factors: false}},
		{"windows integrated is not a factor", `{"amr":["pwd","wia"]}`, map[OIDCMFAProfile]bool{none: false, standard: false, factors: false}},
		{"unknown values are not factors", `{"amr":["pwd","totp"]}`, map[OIDCMFAProfile]bool{none: false, standard: false, factors: false}},
		{"upper case is not the value", `{"amr":["PWD","OTP"]}`, map[OIDCMFAProfile]bool{none: false, standard: false, factors: false}},
		{"pwd beside hwk: a key and a password", `{"amr":["pwd","hwk"]}`, map[OIDCMFAProfile]bool{none: false, standard: false, factors: true}},
	}
	for _, tc := range cases {
		for _, p := range []OIDCMFAProfile{none, standard, factors} {
			t.Run(tc.name+"/"+string(p), func(t *testing.T) {
				if got := claimsFrom(t, tc.raw).AssertedMFAUnder(p); got != tc.want[p] {
					t.Fatalf("AssertedMFAUnder(%s) = %v, want %v", p, got, tc.want[p])
				}
			})
		}
	}
}

// A profile that is not one of the three reads as none: the direction that
// recognises less. AssertedMFA() is the none reading, as it was.
func TestOIDCClaims_AssertedMFAUnder_UnknownProfileRecognisesLeast(t *testing.T) {
	c := claimsFrom(t, `{"amr":["pwd","otp"],"acr":"`+refedsMFA+`"}`)
	for _, p := range []OIDCMFAProfile{"", "Standard", "all", "entra"} {
		if c.AssertedMFAUnder(p) {
			t.Fatalf("profile %q must read as none", p)
		}
	}
	if c.AssertedMFA() {
		t.Fatal("AssertedMFA() is the none reading")
	}
}

// A class never makes a sign-in passkey-grade: only fido or hwk in amr does.
func TestOIDCClaims_AClassNeverMakesAPasskey(t *testing.T) {
	for _, raw := range []string{
		`{"amr":["pwd","otp"]}`,
		`{"amr":["pin","fpt"]}`,
		`{"amr":["swk","face"]}`,
		`{"acr":"` + refedsMFA + `"}`,
		`{"amr":["pwd","mfa"],"acr":"` + refedsMFA + `"}`,
	} {
		if claimsFrom(t, raw).AssertedPasskey() {
			t.Fatalf("%s must not be passkey-grade", raw)
		}
	}
}

func TestValidOIDCMFAProfile(t *testing.T) {
	for v, want := range map[string]bool{
		"none": true, "standard": true, "factors": true,
		"": false, "None": false, " standard": false, "entra": false, "all": false,
	} {
		if got := ValidOIDCMFAProfile(v); got != want {
			t.Errorf("ValidOIDCMFAProfile(%q) = %v, want %v", v, got, want)
		}
	}
}
