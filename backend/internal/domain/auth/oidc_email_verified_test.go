package auth

import (
	"encoding/json"
	"testing"
)

// AWS Cognito sends email_verified as the string "true". Decoding it into a
// bool failed the whole claims read, and so every sign-in from that provider.
// Anything that is not the boolean true or the string "true" is false, and
// nothing is an error: the claim only ever decides whether an address counts.
func TestOIDCClaims_EmailVerifiedDecodes(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want bool
	}{
		{"the boolean true", `{"sub":"x","email_verified":true}`, true},
		{"the boolean false", `{"sub":"x","email_verified":false}`, false},
		{"the string true", `{"sub":"x","email_verified":"true"}`, true},
		{"the string false", `{"sub":"x","email_verified":"false"}`, false},
		{"the string True is not true", `{"sub":"x","email_verified":"True"}`, false},
		{"another string", `{"sub":"x","email_verified":"yes"}`, false},
		{"an empty string", `{"sub":"x","email_verified":""}`, false},
		{"a number", `{"sub":"x","email_verified":1}`, false},
		{"null", `{"sub":"x","email_verified":null}`, false},
		{"an array", `{"sub":"x","email_verified":["true"]}`, false},
		{"an object", `{"sub":"x","email_verified":{"a":true}}`, false},
		{"absent", `{"sub":"x"}`, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var c OIDCClaims
			if err := json.Unmarshal([]byte(tc.raw), &c); err != nil {
				t.Fatalf("a claim that is not a boolean is not an error: %v", err)
			}
			if bool(c.EmailVerified) != tc.want {
				t.Fatalf("EmailVerified = %v, want %v", c.EmailVerified, tc.want)
			}
			if c.Subject != "x" {
				t.Fatalf("the other claims are still read: sub = %q", c.Subject)
			}
		})
	}
}
