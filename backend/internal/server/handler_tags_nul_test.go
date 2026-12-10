package server_test

import (
	"io"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
)

// A tag search with a NUL (or bytes that are not UTF-8) is a bad request. It
// used to reach Postgres (SQLSTATE 22021) and answer a 500 whose body carried
// the raw SQL error, with an ERROR line.
func TestListActiveTags_ANULInQIs400(t *testing.T) {
	for _, path := range []string{"/api/v1/tags?q=ha%00", "/api/v1/tags?q=%FF"} {
		t.Run(path, func(t *testing.T) {
			h, cleanup := newHarness(t)
			defer cleanup()
			logs := captureSignInLog(t)

			res := h.do(t, http.MethodGet, path, nil)
			body, _ := io.ReadAll(res.Body)
			res.Body.Close()

			require.Equal(t, http.StatusBadRequest, res.StatusCode, string(body))
			require.Contains(t, string(body), `"bad_request"`)
			require.NotContains(t, string(body), "SQLSTATE")
			require.NotContains(t, logs.String(), "level=ERROR")
		})
	}
}
