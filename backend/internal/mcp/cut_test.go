package mcp

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// cut is applied to what a caller sent, up to the request's 1 MiB, on every call
// including the refused ones (logCall always runs). It must cost nothing in
// proportion to the string: []rune of a 1 MiB string is 4 MiB per call.
func TestCut(t *testing.T) {
	cases := []struct {
		name string
		in   string
		n    int
		want string
	}{
		{"shorter than n", "abc", 5, "abc"},
		{"exactly n", "abcde", 5, "abcde"},
		{"longer than n", "abcdefg", 5, "abcde"},
		{"empty", "", 5, ""},
		{"counts characters, not bytes", "ééééé", 3, "ééé"},
		{"never splits a character", "日本語日本語", 4, "日本語日"},
		{"fewer bytes than n but multi-byte characters", "日本", 3, "日本"},
		{"a stray byte is a character", "a\xffb\xffc", 3, "a\xffb"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, cut(tc.in, tc.n))
		})
	}
}

func TestCut_CostDoesNotFollowTheLengthOfTheArgument(t *testing.T) {
	for _, unit := range []string{"A", "é", "日"} {
		long := strings.Repeat(unit, (1<<20)/len(unit))
		var got string
		allocs := testing.AllocsPerRun(10, func() { got = cut(long, maxIdentifier) })
		require.Zero(t, allocs, "cutting a megabyte of %q must not copy it", unit)
		require.Equal(t, strings.Repeat(unit, maxIdentifier), got)
	}
}
