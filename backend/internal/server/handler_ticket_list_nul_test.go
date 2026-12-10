package server_test

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// A text filter that holds a NUL (or bytes that are not UTF-8) cannot match a
// stored value, so it is refused as a bad filter, 400, rather than sent to
// Postgres (SQLSTATE 22021): a 500 with an ERROR line.
func TestListTickets_ANULInTextFiltersIs400(t *testing.T) {
	cases := []string{
		"/api/v1/tickets?q=a%00b",
		"/api/v1/tickets?q=a%FFb",
		"/api/v1/tickets?q=a%00b&search_replies=true",
		"/api/v1/tickets?requester=ab%00c",
	}
	for _, path := range cases {
		t.Run(path, func(t *testing.T) {
			h, cleanup := newHarness(t)
			defer cleanup()
			logs := captureSignInLog(t)

			res := h.do(t, http.MethodGet, path, nil)
			body, _ := io.ReadAll(res.Body)
			res.Body.Close()

			require.Equal(t, http.StatusBadRequest, res.StatusCode, string(body))
			require.Contains(t, string(body), `"bad_request"`)
			require.NotContains(t, logs.String(), "level=ERROR")
		})
	}
}

// The same refusal through MCP: a caller's mistake, answered and not logged.
func TestMCP_ANULInListFilterIsAnswered(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	logs := captureSignInLog(t)

	c := openMCP(t, h, h.apiKey)
	defer c.closeBody()
	got := c.call(t, "list_tickets", map[string]any{"q": "a\u0000"})

	require.Contains(t, got, `"isError":true`, got)
	require.Contains(t, got, "must be valid UTF-8 with no NUL character", got)
	require.False(t, strings.Contains(got, "failed"), "a caller's mistake is not a server failure: %s", got)
	require.NotContains(t, logs.String(), "level=ERROR")
}
