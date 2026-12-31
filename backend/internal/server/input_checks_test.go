package server_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// What the server found at a refused webhook address stays in the log.
func TestWebhookURL_RefusalDoesNotRepeatTheAddress(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	res := h.doAsAdminSession(t, http.MethodPost, hooksPath, map[string]any{"url": "http://localhost/", "events": []string{"*"}})
	b := readAll(t, res)
	require.Equal(t, http.StatusBadRequest, res.StatusCode, "%s", b)
	require.Equal(t, "invalid_url", errCodeOf(t, b))
	require.NotContains(t, string(b), "127.0.0.1")
	require.NotContains(t, string(b), "::1")
}

func TestStatusColor_IsAHexColor(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	const path = "/api/v1/admin/statuses"
	post := func(color string) (int, []byte) {
		res := h.doAsAdminSession(t, http.MethodPost, path, map[string]any{"name": "S-" + uuid.NewString()[:8], "sort_order": 50, "color": color})
		return res.StatusCode, readAll(t, res)
	}
	code, b := post("red;")
	require.Equal(t, http.StatusBadRequest, code, "%s", b)
	for _, ok := range []string{"", "#3b82f6"} {
		code, b = post(ok)
		require.Equal(t, http.StatusCreated, code, "%q: %s", ok, b)
	}
}

func TestSiteName_RefusesInvisibleCharacters(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	for _, name := range []string{"Acme\nDesk", "Acme\u202eDesk", "Acme\u200bDesk"} {
		res := h.doAsAdminSession(t, http.MethodPatch, "/api/v1/admin/settings", map[string]any{"site_name": name})
		b := readAll(t, res)
		require.Equal(t, http.StatusBadRequest, res.StatusCode, "%q: %s", name, b)
		require.Equal(t, "invalid_site_name", errCodeOf(t, b))
	}
}

// A colour saved before the rule does not block a rename that sends it back.
func TestStatusColor_AnOldValueDoesNotBlockARename(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	res := h.doAsAdminSession(t, http.MethodPost, "/api/v1/admin/statuses", map[string]any{"name": "Old", "sort_order": 50})
	b := readAll(t, res)
	require.Equal(t, http.StatusCreated, res.StatusCode, "%s", b)
	var st struct {
		ID string `json:"id"`
	}
	require.NoError(t, json.Unmarshal(b, &st))
	_, err := h.tx.ExecContext(context.Background(), `UPDATE statuses SET color = 'cornflower' WHERE id = $1`, st.ID)
	require.NoError(t, err)

	res = h.doAsAdminSession(t, http.MethodPatch, "/api/v1/admin/statuses/"+st.ID, map[string]any{"name": "Renamed", "color": "cornflower"})
	b = readAll(t, res)
	require.Equal(t, http.StatusOK, res.StatusCode, "%s", b)
}
