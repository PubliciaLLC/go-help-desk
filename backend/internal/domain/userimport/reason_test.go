package userimport

import (
	"strings"
	"testing"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// A row's reason is a fixed message: it never repeats the address, name or role
// that was submitted.
func TestValidateRow_ReasonsNeverQuoteTheRow(t *testing.T) {
	const mark = "zzmarker"
	long := mark + strings.Repeat("a", MaxCellBytes)
	cases := []struct {
		name, email, display, role string
		domains                    []string
		want                       ReasonCode
	}{
		{"not an address", mark, "N", "", nil, ReasonInvalidEmail},
		{"quoted local part", `"` + mark + ` x"@example.com`, "N", "", nil, ReasonInvalidEmail},
		{"not ASCII", mark + "é@example.com", "N", "", nil, ReasonInvalidEmail},
		{"name and address", mark + " <a@example.com>", "N", "", nil, ReasonInvalidEmail},
		{"too long", long, "N", "", nil, ReasonFieldTooLong},
		{"domain", mark + "@other.test", "N", "", []string{"example.com"}, ReasonDomainNotAllowed},
		{"unknown role", "a@example.com", "N", mark, nil, ReasonRoleUnknown},
		{"name not text", "a@example.com", mark + "\x00", "", nil, ReasonDisplayNameInvalid},
		{"name too long", "a@example.com", mark + strings.Repeat("n", MaxDisplayNameRunes), "", nil, ReasonDisplayNameTooLong},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := ValidateRow(tc.email, tc.display, tc.role, user.RoleUser, tc.domains)
			if r.Code != tc.want {
				t.Fatalf("code = %q, want %q", r.Code, tc.want)
			}
			if r.Reason == "" || strings.Contains(strings.ToLower(r.Reason), mark) || strings.Contains(r.Reason, "@") {
				t.Errorf("reason = %q", r.Reason)
			}
		})
	}
}
