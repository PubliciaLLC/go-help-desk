package server_test

import (
	"io"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
)

// The first category's name holding a NUL is a bad request, refused before any
// write. It used to reach the insert and fault (SQLSTATE 22021): a 500 with an
// ERROR line, on an install that is still open.
func TestSetup_ANULInTheCategoryIs400(t *testing.T) {
	h, cleanup := newBareHarness(t)
	defer cleanup()
	logs := captureSignInLog(t)

	res := h.doUnauth(t, http.MethodPost, "/api/v1/setup", map[string]any{
		"email": "admin@example.com", "display_name": "Admin",
		"password": "correct-horse-battery", "category": "Hard\x00ware",
	})
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	require.Equal(t, http.StatusBadRequest, res.StatusCode, string(body))
	require.Contains(t, string(body), `"bad_request"`)
	require.NotContains(t, logs.String(), "level=ERROR")

	res = h.doUnauth(t, http.MethodPost, "/api/v1/setup", map[string]any{
		"email": "admin@example.com", "display_name": "Admin",
		"password": "correct-horse-battery", "category": "Hardware",
	})
	res.Body.Close()
	require.Equal(t, http.StatusCreated, res.StatusCode, "the refusal wrote nothing, so setup is still open")
}
