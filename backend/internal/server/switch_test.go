package server

import (
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestSwitch_SwapsHandlerAtomically: requests during a swap each get one of the
// two handlers in full, never a mix, and requests after Set get the new one.
func TestSwitch_SwapsHandlerAtomically(t *testing.T) {
	old := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "old") })
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "new") })
	sw := NewSwitch(old)

	get := func() string {
		rec := httptest.NewRecorder()
		sw.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
		return rec.Body.String()
	}
	require.Equal(t, "old", get())

	var wg sync.WaitGroup
	seen := make([]string, 50)
	for i := range seen {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			seen[i] = get()
		}(i)
	}
	sw.Set(next)
	wg.Wait()
	for _, got := range seen {
		require.Contains(t, []string{"old", "new"}, got)
	}

	require.Equal(t, "new", get())
	sw.Set(old)
	require.Equal(t, "old", get())
}
