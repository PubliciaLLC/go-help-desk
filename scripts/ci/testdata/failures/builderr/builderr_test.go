package builderr

import "testing"

func TestPasses(t *testing.T) {
	t.Log("PASSMARK builderr")
	undefinedSymbolXYZ()
}
