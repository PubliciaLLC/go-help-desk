package panic

import "testing"

func TestPasses(t *testing.T) {
	t.Log("PASSMARK panic")
}

func TestPanics(t *testing.T) {
	panic("PANICMARK boom")
}
