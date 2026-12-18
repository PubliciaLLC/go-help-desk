package race

import (
	"sync"
	"testing"
)

func TestPasses(t *testing.T) {
	t.Log("PASSMARK race")
}

func TestRace(t *testing.T) {
	var n int
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			n++
		}()
	}
	wg.Wait()
	_ = n
}
