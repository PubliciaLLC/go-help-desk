package server

import (
	"testing"
)

// refuseUnstorableSetting walks one JSON value's tokens: a NUL in a string, a
// list element or an object key is refused, and the six characters \u0000 that
// an escaped backslash leaves behind are not (J6).
func TestRefuseUnstorableSetting(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want bool
	}{
		{"plain string", `"abc"`, false},
		{"number", `42`, false},
		{"bool", `true`, false},
		{"null", `null`, false},
		{"string with NUL", `"a\u0000b"`, true},
		{"array with NUL element", `["a","b\u0000"]`, true},
		{"object with NUL key", `{"a\u0000":1}`, true},
		{"object with NUL value", `{"k":"v\u0000"}`, true},
		{"escaped backslash then u0000", `"\\u0000"`, false},
		{"nested NUL value", `{"k":[{"x":"\u0000"}]}`, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := refuseUnstorableSetting([]byte(tc.raw), "key") != nil
			if got != tc.want {
				t.Fatalf("refuseUnstorableSetting(%q) refused = %v, want %v", tc.raw, got, tc.want)
			}
		})
	}
}
