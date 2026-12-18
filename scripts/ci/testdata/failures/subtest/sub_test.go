package subtest

import "testing"

func TestPasses(t *testing.T) {
	t.Log("PASSMARK subtest")
}

func TestParent(t *testing.T) {
	t.Run("bad_child", func(t *testing.T) {
		t.Errorf("SUBFAIL marker")
	})
}
