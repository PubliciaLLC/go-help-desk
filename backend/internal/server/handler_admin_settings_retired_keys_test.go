package server_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
)

// Four reputation keys were added and retired inside the 1.3.0 beta. They
// never shipped, so they are not settings: a PATCH naming one is refused, and
// a row left in the table by an earlier beta build is never shown.
func TestSettings_RetiredBetaKeysAreRefusedAndNeverShown(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	s := adminSession(t, h)

	t.Run("a PATCH naming a retired key is refused", func(t *testing.T) {
		res, body := s.send(t, http.MethodPatch, "/api/v1/admin/settings",
			map[string]any{"attachment_vt_api_key": "x"})
		require.Equal(t, http.StatusBadRequest, res.StatusCode, "%s", body)

		var errBody struct {
			Error struct{ Code, Message string } `json:"error"`
		}
		require.NoError(t, json.Unmarshal(body, &errBody))
		require.Equal(t, "unknown_setting", errBody.Error.Code)
		require.Contains(t, errBody.Error.Message, "attachment_vt_api_key")
	})

	t.Run("a row left behind is never shown", func(t *testing.T) {
		const canary = "vt-canary-0123"
		_, err := h.tx.Exec(`INSERT INTO settings (key, value) VALUES ('attachment_vt_api_key', $1)
			ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value`, `"`+canary+`"`)
		require.NoError(t, err)

		res, body := s.send(t, http.MethodGet, "/api/v1/admin/settings", nil)
		require.Equal(t, http.StatusOK, res.StatusCode, "%s", body)
		require.NotContains(t, string(body), "attachment_vt_api_key")
		require.NotContains(t, string(body), canary)
	})
}
