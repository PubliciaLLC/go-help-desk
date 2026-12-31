package server_test

import (
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// The parity harness stops itself in two places, both by failing the test that
// drives it, so each is run in a child process and the failure read from there.
// Neither needs a database: both stop before touching one.
const parityChildEnv = "GHD_PARITY_HARNESS_CHILD"

func TestParityHarness_StopsItself(t *testing.T) {
	switch os.Getenv(parityChildEnv) {
	case "too_slow":
		e := &parityEnv{t: t, minted: time.Now().Add(-parityProofLife - time.Second)}
		e.savepointed(func() { t.Log("row ran") })
		return
	case "unknown_caller":
		e := &parityEnv{t: t, h: &harness{}, owner: map[string]uuid.UUID{}}
		e.mint(parityCaller{ID: "nobody", Kind: "no_such_kind"})
		t.Log("mint returned")
		return
	}

	for child, want := range map[string]string{
		"too_slow":       "since its sessions were minted",
		"unknown_caller": "caller nobody has a kind the harness cannot mint: no_such_kind",
	} {
		t.Run(child, func(t *testing.T) {
			cmd := exec.Command(os.Args[0], "-test.run=^TestParityHarness_StopsItself$", "-test.v")
			cmd.Env = append(os.Environ(), parityChildEnv+"="+child)
			out, err := cmd.CombinedOutput()
			require.Error(t, err, "the harness carried on: %s", out)
			require.Contains(t, string(out), want)
		})
	}
}
