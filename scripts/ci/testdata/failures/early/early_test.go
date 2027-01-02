package early

import "testing"

func TestAAA_FailsEarly(t *testing.T) {
	t.Log("early log line")
	t.Error("EARLYFAIL marker")
}

func TestPasses(t *testing.T) {
	t.Log("PASSMARK early")
}
