package server_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
)

// mcp_enabled over the settings API: an administrator's session writes it, a
// boolean and nothing else, and nothing a key or an OAuth client holds can turn
// the assistants off (or on again).
func TestSettingsPatch_MCPEnabled(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	const patch = "/api/v1/admin/settings"
	adminS := adminSession(t, h)

	t.Run("absent in the dump, because it is on by default", func(t *testing.T) {
		_, present := settingsDump(t, adminS)[admin.KeyMCPEnabled]
		require.False(t, present)
		on, err := h.adminSvc.MCPEnabled(ctx)
		require.NoError(t, err)
		require.True(t, on)
	})

	t.Run("a session turns it off, and the dump says so", func(t *testing.T) {
		res, body := adminS.send(t, http.MethodPatch, patch, map[string]any{admin.KeyMCPEnabled: false})
		require.Equal(t, http.StatusNoContent, res.StatusCode, string(body))
		on, err := h.adminSvc.MCPEnabled(ctx)
		require.NoError(t, err)
		require.False(t, on)
		require.JSONEq(t, `false`, string(settingsDump(t, adminS)[admin.KeyMCPEnabled]))
	})

	t.Run("a key cannot turn it on", func(t *testing.T) {
		// An administrator's key is refused for being a key, a staff member's for
		// being staff: neither writes it.
		for key, code := range map[string]string{h.adminKey: "session_required", h.apiKey: "forbidden"} {
			res := h.sendAs(t, key, http.MethodPatch, patch, "application/json", `{"mcp_enabled":true}`)
			var e settingsError
			decodeJSON(t, res, &e)
			require.Equal(t, http.StatusForbidden, res.StatusCode)
			require.Equal(t, code, e.Error.Code)
		}
		on, err := h.adminSvc.MCPEnabled(ctx)
		require.NoError(t, err)
		require.False(t, on, "still off")
	})

	t.Run("staff cannot write it", func(t *testing.T) {
		res := h.doSession(t, h.session(t, asStaff), http.MethodPatch, patch, map[string]any{admin.KeyMCPEnabled: true})
		require.Equal(t, http.StatusForbidden, res.StatusCode)
		on, err := h.adminSvc.MCPEnabled(ctx)
		require.NoError(t, err)
		require.False(t, on, "still off")
	})

	t.Run("only a boolean is stored", func(t *testing.T) {
		// A stored string would make every MCP request a 500: it is refused
		// instead, and the setting stays as it was.
		for _, raw := range []string{`"true"`, `"false"`, `1`, `0`, `null`, `{}`, `[]`} {
			resp, body := adminS.send(t, http.MethodPatch, patch, map[string]any{admin.KeyMCPEnabled: json.RawMessage(raw)})
			require.Equal(t, http.StatusBadRequest, resp.StatusCode, "%s: %s", raw, body)
		}
		on, err := h.adminSvc.MCPEnabled(ctx)
		require.NoError(t, err, "nothing unparseable was stored")
		require.False(t, on)
	})

	t.Run("on again", func(t *testing.T) {
		res, body := adminS.send(t, http.MethodPatch, patch, map[string]any{admin.KeyMCPEnabled: true})
		require.Equal(t, http.StatusNoContent, res.StatusCode, string(body))
		on, err := h.adminSvc.MCPEnabled(ctx)
		require.NoError(t, err)
		require.True(t, on)
	})
}
