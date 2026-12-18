package server_test

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// A ticket identifier holding a NUL names no ticket, so it is the ordinary not
// found. It used to reach Postgres as a tracking number and fault (SQLSTATE
// 22021): a 500 with an ERROR line. The lower-case rows go through
// CanonicalIdentifier's ToUpper first, so they reach the store's guard with the
// NUL still in them and fail without it. Bytes that are not UTF-8 never reach
// the store this way: ToUpper turns each into U+FFFD, a valid character, so that
// half of the guard is pinned by database.TestStorableText instead.
func TestTicketByIdentifier_ANULIsNotFound(t *testing.T) {
	cases := []string{
		"/api/v1/tickets/GHD-2026-000001%00",
		"/api/v1/tickets/GHD-2026-000001%00/replies",
		"/api/v1/tickets/ghd-2026-000001%00",
		"/api/v1/tickets/ghd-2026-000001%00/replies",
	}
	for _, path := range cases {
		t.Run(path, func(t *testing.T) {
			h, cleanup := newHarness(t)
			defer cleanup()
			logs := captureSignInLog(t)

			res := h.do(t, http.MethodGet, path, nil)
			body, _ := io.ReadAll(res.Body)
			res.Body.Close()

			require.Equal(t, http.StatusNotFound, res.StatusCode, string(body))
			require.Contains(t, string(body), `"not_found"`)
			require.NotContains(t, logs.String(), "level=ERROR")
		})
	}
}

// The MCP tools answer a ticket identifier with a NUL as the not found they
// give any identifier they cannot find, and log nothing as an error.
func TestMCP_ANULTicketIdentifierIsNotFound(t *testing.T) {
	cases := []struct {
		name, tool string
		args       map[string]any
	}{
		{"get_ticket", "get_ticket", map[string]any{"id": "GHD-2026-000001\u0000"}},
		{"add_reply", "add_reply", map[string]any{"ticket_id": "GHD-2026-\u0000", "body": "b"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h, cleanup := newHarness(t)
			defer cleanup()
			logs := captureSignInLog(t)

			c := openMCP(t, h, h.apiKey)
			defer c.closeBody()
			got := c.call(t, tc.tool, tc.args)

			require.Contains(t, got, `"isError":true`, got)
			require.Contains(t, got, "not found: ticket", got)
			require.False(t, strings.Contains(got, "failed"), "a miss is not a server failure: %s", got)
			require.NotContains(t, logs.String(), "level=ERROR")
		})
	}
}
