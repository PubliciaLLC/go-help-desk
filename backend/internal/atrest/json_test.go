package atrest

import "testing"

// EnvelopeIn reads the envelope a stored JSON value holds: a JSON string whose
// content is a v1 envelope. Anything else holds none.
func TestEnvelopeIn(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want string
		ok   bool
	}{
		{name: "sealed JSON string", raw: `"enc:v1:0123456789abcdef:AAAA"`, want: "enc:v1:0123456789abcdef:AAAA", ok: true},
		{name: "legacy JSON string", raw: `"client-secret"`},
		{name: "empty JSON string", raw: `""`},
		{name: "JSON number", raw: `42`},
		{name: "JSON object", raw: `{"enc":"enc:v1:x"}`},
		{name: "not JSON", raw: `enc:v1:0123456789abcdef:AAAA`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := EnvelopeIn([]byte(tc.raw))
			if ok != tc.ok || got != tc.want {
				t.Fatalf("EnvelopeIn(%s) = %q, %v; want %q, %v", tc.raw, got, ok, tc.want, tc.ok)
			}
		})
	}
}

// IsEmptyJSONString is the unset value: the JSON empty string, and only that.
func TestIsEmptyJSONString(t *testing.T) {
	cases := []struct {
		raw  string
		want bool
	}{
		{raw: `""`, want: true},
		{raw: ` "" `, want: true},
		{raw: `"x"`, want: false},
		{raw: `null`, want: false},
		{raw: `0`, want: false},
		{raw: ``, want: false},
	}
	for _, tc := range cases {
		if got := IsEmptyJSONString([]byte(tc.raw)); got != tc.want {
			t.Fatalf("IsEmptyJSONString(%q) = %v; want %v", tc.raw, got, tc.want)
		}
	}
}
