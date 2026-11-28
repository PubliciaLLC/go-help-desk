package server

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// C-13: what a credential may be called, and what a scope list may hold. Pure
// functions, so the table is the whole contract; the handlers' tests only prove
// that every route that makes a credential asks.
func TestValidateCredentialName(t *testing.T) {
	cases := []struct {
		name   string
		in     string
		want   string
		wantOK bool
	}{
		{"plain", "nightly export", "nightly export", true},
		{"trimmed", "  nightly export \t", "nightly export", true},
		{"empty", "", "", false},
		{"only spaces", "   ", "", false},
		{"100 runes", strings.Repeat("a", 100), strings.Repeat("a", 100), true},
		{"101 runes", strings.Repeat("a", 101), "", false},
		{"100 multi-byte runes are 100, not 300", strings.Repeat("é", 100), strings.Repeat("é", 100), true},
		{"101 multi-byte runes", strings.Repeat("é", 101), "", false},
		{"a newline inside", "a\nb", "", false},
		{"a tab inside", "a\tb", "", false},
		{"a NUL", "a\x00b", "", false},
		{"an escape", "a\x1b[31mb", "", false},
		{"a DEL", "a\x7fb", "", false},
		{"200,000 characters", strings.Repeat("x", 200000), "", false},
		{"punctuation and spaces are names", "Zapier (prod) - #2", "Zapier (prod) - #2", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := validateCredentialName(tc.in)
			require.Equal(t, tc.wantOK, ok)
			require.Equal(t, tc.want, got)
		})
	}
}

func TestDedupeScopes(t *testing.T) {
	require.Equal(t, []string{"tickets:read", "tickets:write"},
		dedupeScopes([]string{"tickets:read", "tickets:write", "tickets:read", "tickets:write"}),
		"first occurrence wins, order kept")
	require.Equal(t, []string{"tickets:read"}, dedupeScopes([]string{"tickets:read"}))
	require.Empty(t, dedupeScopes(nil))
	require.Empty(t, dedupeScopes([]string{}))
}
