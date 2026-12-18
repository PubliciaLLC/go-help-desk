package connection

import (
	"testing"
)

// A scope holding a NUL is no help desk scope, so it is ignored exactly as an
// unknown scope is: a refresh that names only it narrows nothing, and the answer
// is the same 200 an unknown scope gets. Postgres never sees the value.
func TestParseScopes_ANULScopeIsIgnoredLikeAnUnknownOne(t *testing.T) {
	cases := []string{"tickets:read\x00", "tickets:write\x00", "bogus", "\x00"}
	for _, raw := range cases {
		t.Run(raw, func(t *testing.T) {
			read, write, seen, err := parseScopes(raw)
			if err != nil || read || write || seen {
				t.Fatalf("parseScopes(%q) = %v %v %v %v; want all false and no error", raw, read, write, seen, err)
			}
		})
	}
}
