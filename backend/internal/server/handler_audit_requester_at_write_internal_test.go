package server

import "testing"

// requesterAtWrite is the one rule the views apply to a role read for an entry:
// a requester is a user, and no role (no stamp and no snapshot) is a requester
// too, so the mask fails closed (#888).
func TestRequesterAtWrite(t *testing.T) {
	cases := []struct {
		role string
		want bool
	}{
		{"", true},
		{"user", true},
		{"staff", false},
		{"admin", false},
	}
	for _, tc := range cases {
		t.Run("role="+tc.role, func(t *testing.T) {
			if got := requesterAtWrite(tc.role); got != tc.want {
				t.Fatalf("requesterAtWrite(%q) = %v, want %v", tc.role, got, tc.want)
			}
		})
	}
}
