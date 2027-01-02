package hang

import (
	"testing"
	"time"
)

func TestPasses(t *testing.T) {
	t.Log("PASSMARK hang")
}

func TestHangs(t *testing.T) {
	time.Sleep(time.Hour)
}
