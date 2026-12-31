package server_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
)

// The list is saved and audited by name, and the policy says where the server
// sees the caller.
func TestTrustedNetworks_SaveIsAudited(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	res := h.doAsAdminSession(t, http.MethodPatch, "/api/v1/admin/settings", map[string]any{admin.KeyTrustedNetworks: []string{"192.0.2.0/24"}})
	require.Equal(t, http.StatusNoContent, res.StatusCode, "%s", readAll(t, res))
	es := securityEntries(t, h)
	require.Len(t, es, 1)
	require.Equal(t, h.adminID, *es[0].ActorID)
	require.Equal(t, map[string]any{"changed_settings": "trusted_networks"}, es[0].After)

	res = h.doAsAdminSession(t, http.MethodGet, "/api/v1/admin/settings/policy", nil)
	var policy struct {
		YourAddress struct {
			Address        string `json:"address"`
			LooksLikeProxy bool   `json:"looks_like_proxy"`
		} `json:"your_address"`
	}
	require.NoError(t, json.Unmarshal(readAll(t, res), &policy))
	require.Equal(t, "192.0.2.1", policy.YourAddress.Address, "httptest's client")
	require.False(t, policy.YourAddress.LooksLikeProxy)
}

// Behind a proxy the server was not told about, everybody has the proxy's
// address, so a list that holds it is refused. Another network is not.
func TestTrustedNetworks_RefusesAnUnlistedProxy(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	cookie := h.session(t, asAdmin)
	save := func(list string) (int, []byte) {
		req := httptest.NewRequest(http.MethodPatch, "/api/v1/admin/settings", strings.NewReader(`{"trusted_networks":[`+list+`]}`))
		req.Header.Set("Cookie", cookie)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Forwarded-For", "198.51.100.7")
		rr := httptest.NewRecorder()
		h.srv.ServeHTTP(rr, req)
		return rr.Code, rr.Body.Bytes()
	}
	code, b := save(`"192.0.2.0/24"`)
	require.Equal(t, http.StatusBadRequest, code, "%s", b)
	require.Equal(t, "trusted_network_is_proxy", errCodeOf(t, b))
	code, b = save(`"198.51.100.0/24"`)
	require.Equal(t, http.StatusNoContent, code, "%s", b)
}
