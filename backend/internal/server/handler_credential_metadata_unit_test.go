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
		// Invisible and direction-changing characters: a name that reads as
		// something else, or as nothing, in a list.
		{"a right-to-left override", "backup\u202Eyek-nimda", "", false},
		{"a left-to-right embedding", "a\u202Ab", "", false},
		{"a left-to-right isolate", "a\u2066b", "", false},
		{"a pop directional isolate", "a\u2069b", "", false},
		{"a zero-width space inside", "a\u200bb", "", false},
		{"a zero-width non-joiner", "a\u200cb", "", false},
		{"a zero-width joiner", "a\u200db", "", false},
		{"a byte order mark inside", "a\ufeffb", "", false},
		{"only a zero-width space", "\u200b", "", false},
		{"spaces around a zero-width space", "  \u200b\u200b  ", "", false},
		{"a line separator", "a\u2028b", "", false},
		{"a paragraph separator", "a\u2029b", "", false},
		{"non-Latin names are names", "\u30c1\u30b1\u30c3\u30c8 \u0431\u043e\u0442", "\u30c1\u30b1\u30c3\u30c8 \u0431\u043e\u0442", true},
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
