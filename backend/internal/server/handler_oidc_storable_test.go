package server

import (
	"testing"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
)

// Each claim the callback reads into a lookup or a write must be checked, so
// one row per field: a NUL in that field alone refuses the token (J1).
func TestStorableClaims(t *testing.T) {
	cases := []struct {
		name  string
		claim auth.OIDCClaims
		want  bool
	}{
		{"ordinary claims", auth.OIDCClaims{Subject: "s", Name: "n", PreferredUsername: "p", GivenName: "g", FamilyName: "f"}, true},
		{"NUL in subject", auth.OIDCClaims{Subject: "s\x00"}, false},
		{"NUL in name", auth.OIDCClaims{Name: "n\x00"}, false},
		{"NUL in preferred username", auth.OIDCClaims{PreferredUsername: "p\x00"}, false},
		{"NUL in given name", auth.OIDCClaims{GivenName: "g\x00"}, false},
		{"NUL in family name", auth.OIDCClaims{FamilyName: "f\x00"}, false},
		{"NUL in email alone is not refused here", auth.OIDCClaims{Email: "a\x00@x"}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := storableClaims(tc.claim); got != tc.want {
				t.Fatalf("storableClaims() = %v, want %v", got, tc.want)
			}
		})
	}
}
