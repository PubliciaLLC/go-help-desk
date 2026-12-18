package apierr_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/apierr"
)

func TestWrite_IsTheEnvelopeAsJSON(t *testing.T) {
	cases := []struct {
		name    string
		status  int
		code    string
		message string
	}{
		{"unauthorized", http.StatusUnauthorized, "unauthorized", "authentication required"},
		{"quotes and markup survive", http.StatusBadRequest, "bad_request", `say "hi" <b>\</b>`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rr := httptest.NewRecorder()
			apierr.Write(rr, tc.status, tc.code, tc.message)

			require.Equal(t, tc.status, rr.Code)
			require.Equal(t, "application/json", rr.Header().Get("Content-Type"))
			var got struct {
				Error struct {
					Code    string `json:"code"`
					Message string `json:"message"`
				} `json:"error"`
			}
			require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &got))
			require.Equal(t, tc.code, got.Error.Code)
			require.Equal(t, tc.message, got.Error.Message)
		})
	}
}

// The guest 404 is meant to be byte-identical to every other 404 of the same
// envelope (the trailing newline included), so the bytes are pinned.
func TestWrite_ExactBytes(t *testing.T) {
	rr := httptest.NewRecorder()
	apierr.Write(rr, http.StatusNotFound, "not_found", "not found")
	require.Equal(t, "{\"error\":{\"code\":\"not_found\",\"message\":\"not found\"}}\n", rr.Body.String())
}
