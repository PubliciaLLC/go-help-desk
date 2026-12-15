package attachment_test

import (
	"testing"

	"github.com/publiciallc/go-help-desk/backend/internal/antivirus"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/attachment"
)

func TestValidScanPolicy(t *testing.T) {
	cases := []struct {
		in   string
		want bool
	}{
		{"off", true},
		{"required", true},
		{"permissive", true},
		{"", false},
		{"Required", false},
		{"strict", false},
	}
	for _, tc := range cases {
		t.Run(tc.in, func(t *testing.T) {
			if got := attachment.ValidScanPolicy(tc.in); got != tc.want {
				t.Errorf("ValidScanPolicy(%q) = %v, want %v", tc.in, got, tc.want)
			}
		})
	}
}

// The scanner package keeps its old names as aliases of the domain's, so the
// server and the settings reader are talking about the same values.
func TestScanPolicy_AntivirusAliases(t *testing.T) {
	var p antivirus.Policy = attachment.ScanPolicyRequired
	if p != antivirus.PolicyRequired || antivirus.PolicyOff != attachment.ScanPolicyOff ||
		antivirus.PolicyPermissive != attachment.ScanPolicyPermissive {
		t.Errorf("antivirus policies drifted from the domain's: %q", p)
	}
}
