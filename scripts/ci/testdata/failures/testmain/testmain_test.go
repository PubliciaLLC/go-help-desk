package testmain

import (
	"fmt"
	"os"
	"testing"
)

func TestMain(m *testing.M) {
	fmt.Fprintln(os.Stderr, "TESTMAIN REASON fixture cannot start")
	os.Exit(1)
}

func TestPasses(t *testing.T) {
	t.Log("PASSMARK testmain")
}
