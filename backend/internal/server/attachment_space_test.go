package server

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSpaceLow(t *testing.T) {
	const gib = 1 << 30
	for _, tc := range []struct {
		name        string
		free, total uint64
		want        bool
	}{
		{"room to spare", 50 * gib, 100 * gib, false},
		{"exactly the floor", gib, 100 * gib, false},
		{"under the floor", gib - 1, 100 * gib, true},
		{"full", 0, 100 * gib, true},
		{"a small volume keeps a tenth, not all of it", gib / 4, gib, false},
		{"a small volume under its tenth", gib / 20, gib, true},
		{"unknown is not a refusal", 0, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) { require.Equal(t, tc.want, spaceLow(tc.free, tc.total)) })
	}

	free, total := diskSpace(t.TempDir())
	require.NotZero(t, total, "the real filesystem answers")
	require.LessOrEqual(t, free, total)
}

// Uploads in progress are promised different bytes, not the same ones.
func TestDiskHold(t *testing.T) {
	dir := t.TempDir()
	free, total := diskSpace(dir)
	spare := int64(free) - int64(min(spaceFloor, total/10))
	if spare < 1<<30 {
		t.Skip("this disk is too full to test on")
	}
	var h diskHold
	most := spare - 512<<20 // room for whatever else writes to this disk meanwhile

	release, ok := h.take(diskSpace, dir, most)
	require.True(t, ok)
	_, ok = h.take(diskSpace, dir, 1<<30)
	require.False(t, ok, "the first upload's bytes are spoken for")
	release()
	release, ok = h.take(diskSpace, dir, 1<<20)
	require.True(t, ok)
	release()
	require.Zero(t, h.held)
}

func TestDeceptiveRune(t *testing.T) {
	for _, r := range "\t\n\x7f\u0085\u202e\u2066\u200b\u200e\u200f\u061c" {
		require.True(t, deceptiveRune(r), "%U", r)
	}
	// The joiners are part of how Persian and many emoji are spelt.
	for _, r := range "aé 請م\u200c\u200d" {
		require.False(t, deceptiveRune(r), "%U", r)
	}
}
