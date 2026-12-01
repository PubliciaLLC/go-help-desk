package server_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// H6: the two settings that decide whether people may connect AI assistants and
// where an assistant may be sent back to. Both are step-up writes (the table
// holds that; this holds the route asking), and both are validated here, before
// anything is written.

func patchConnectionSettings(t *testing.T, h *harness, body map[string]any) (int, []byte) {
	t.Helper()
	res, b := adminSession(t, h).send(t, http.MethodPatch, "/api/v1/admin/settings", body)
	return res.StatusCode, b
}

func TestSettings_ConnectionKeysAreStepUp(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	stale, _ := h.staleSessionFor(t, auth.SessionData{UserID: h.adminID, Role: user.RoleAdmin, MFAPassed: true})

	for key, valid := range map[string]any{
		admin.KeyMCPConnectionsEnabled:      true,
		admin.KeyMCPConnectionRedirectHosts: []string{"claude.ai"},
	} {
		t.Run(key, func(t *testing.T) {
			res, body := stale.send(t, http.MethodPatch, "/api/v1/admin/settings", map[string]any{key: valid})
			require.Equal(t, http.StatusForbidden, res.StatusCode, string(body))
			require.Equal(t, "reauth_required", settingsErrorCode(t, body))

			code, b := patchConnectionSettings(t, h, map[string]any{key: valid})
			require.Equal(t, http.StatusNoContent, code, string(b))
		})
	}
	// A machine credential never writes either.
	res := h.doAsAdmin(t, http.MethodPatch, "/api/v1/admin/settings", map[string]any{admin.KeyMCPConnectionsEnabled: true})
	require.Equal(t, http.StatusForbidden, res.StatusCode)
}

func TestSettings_ConnectionsEnabledIsABoolean(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	for name, v := range map[string]any{"string": "true", "number": 1, "null": nil, "object": map[string]any{}, "array": []bool{true}} {
		t.Run(name, func(t *testing.T) {
			code, b := patchConnectionSettings(t, h, map[string]any{admin.KeyMCPConnectionsEnabled: v})
			require.Equal(t, http.StatusBadRequest, code, string(b))
			require.False(t, h.adminSvc.MCPConnectionsEnabled(context.Background()), "a refused value is not stored")
		})
	}
	for _, on := range []bool{true, false} {
		code, b := patchConnectionSettings(t, h, map[string]any{admin.KeyMCPConnectionsEnabled: on})
		require.Equal(t, http.StatusNoContent, code, string(b))
		require.Equal(t, on, h.adminSvc.MCPConnectionsEnabled(context.Background()))
	}
}

// Turning the switch on needs an address an assistant can be sent to: https, or
// http on the machine itself, and nothing after the host.
func TestSettings_HTTPSRequired(t *testing.T) {
	for _, tc := range []struct {
		name, baseURL, reasonHas string
		ok                       bool
	}{
		{"https", "https://help.example.com", "", true},
		{"loopback http", "http://localhost:8080", "", true},
		{"http on another host", "http://help.example.com", "https", false},
		{"https with a path", "https://help.example.com/desk", "no path", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, cleanup := harnessWithBaseURL(t, tc.baseURL)
			defer cleanup()

			code, b := patchConnectionSettings(t, h, map[string]any{admin.KeyMCPConnectionsEnabled: true})

			if tc.ok {
				require.Equal(t, http.StatusNoContent, code, string(b))
				require.True(t, h.adminSvc.MCPConnectionsEnabled(context.Background()))
				return
			}
			require.Equal(t, http.StatusBadRequest, code, string(b))
			require.Equal(t, "https_required", settingsErrorCode(t, b))
			require.Contains(t, string(b), tc.reasonHas, "the answer names the reason")
			require.False(t, h.adminSvc.MCPConnectionsEnabled(context.Background()))

			// Off is always allowed, and so is a save that leaves it as it is:
			// the settings page sends the whole object back.
			code, b = patchConnectionSettings(t, h, map[string]any{admin.KeyMCPConnectionsEnabled: false})
			require.Equal(t, http.StatusNoContent, code, string(b))
		})
	}

	t.Run("already on and the address became unusable: a save of the same value is not refused", func(t *testing.T) {
		h, cleanup := harnessWithBaseURL(t, "http://help.example.com")
		defer cleanup()
		require.NoError(t, h.adminSvc.SetBool(context.Background(), admin.KeyMCPConnectionsEnabled, true))
		code, b := patchConnectionSettings(t, h, map[string]any{admin.KeyMCPConnectionsEnabled: true, "site_name": "Same page save"})
		require.Equal(t, http.StatusNoContent, code, string(b))
	})
	t.Run("a refused value writes nothing of the rest", func(t *testing.T) {
		h, cleanup := harnessWithBaseURL(t, "http://help.example.com")
		defer cleanup()
		code, _ := patchConnectionSettings(t, h, map[string]any{admin.KeyMCPConnectionsEnabled: true, "site_name": "Half done"})
		require.Equal(t, http.StatusBadRequest, code)
		require.NotEqual(t, "Half done", h.adminSvc.SiteName(context.Background()))
	})
}

func TestSettings_RedirectHostsValidation(t *testing.T) {
	many := make([]string, 51)
	for i := range many {
		many[i] = fmt.Sprintf("host%d.example", i)
	}
	fifty := many[:50]

	valid := map[string]any{
		"empty list is no restriction": []string{},
		"a bare host":                  []string{"claude.ai"},
		"a bare host in capitals":      []string{"Claude.AI"},
		"an exact callback":            []string{"https://claude.ai/api/mcp/auth_callback"},
		"a prefix":                     []string{"https://claude.ai/api/mcp/"},
		"localhost":                    []string{"localhost"},
		"every form":                   []string{"claude.ai", "https://claude.com/api/mcp/auth_callback", "https://chatgpt.com/connector/", "localhost"},
		"fifty entries":                fifty,
	}
	for name, v := range valid {
		t.Run("valid: "+name, func(t *testing.T) {
			h, cleanup := newHarness(t)
			defer cleanup()
			code, b := patchConnectionSettings(t, h, map[string]any{admin.KeyMCPConnectionRedirectHosts: v})
			require.Equal(t, http.StatusNoContent, code, string(b))
			raw, present, err := h.adminSvc.MCPConnectionRedirectHosts(context.Background())
			require.NoError(t, err)
			require.True(t, present)
			want, _ := json.Marshal(v)
			require.JSONEq(t, string(want), string(raw))
		})
	}

	invalid := []struct {
		name  string
		value any
		names string // a sentence fragment the answer must carry, "" for none
	}{
		{"not a list", "claude.ai", ""},
		{"null", nil, ""},
		{"an object", map[string]any{"host": "claude.ai"}, ""},
		{"a number in the list", []any{"claude.ai", 5}, ""},
		{"a null in the list", []any{nil}, ""},
		{"fifty-one entries", many, "50"},
		{"an empty entry", []string{""}, "is not a place an app may return to"},
		{"a host with a port", []string{"claude.ai:8443"}, "claude.ai:8443"},
		{"a host with a path", []string{"claude.ai/callback"}, "claude.ai/callback"},
		{"a host with a space", []string{"claude ai"}, "claude ai"},
		{"plain http to another host", []string{"http://claude.ai/cb"}, "http://claude.ai/cb"},
		{"a private-use scheme", []string{"cursor://anysphere.cursor-retrieval/oauth"}, "cursor://anysphere.cursor-retrieval/oauth"},
		{"a wildcard", []string{"*.claude.ai"}, "*.claude.ai"},
		{"the second entry is the bad one", []string{"claude.ai", "bad host"}, "bad host"},
	}
	for _, tc := range invalid {
		t.Run("invalid: "+tc.name, func(t *testing.T) {
			h, cleanup := newHarness(t)
			defer cleanup()
			code, b := patchConnectionSettings(t, h, map[string]any{admin.KeyMCPConnectionRedirectHosts: tc.value, "site_name": "Not written"})
			require.Equal(t, http.StatusBadRequest, code, string(b))
			if tc.names != "" {
				require.Equal(t, "bad_request", settingsErrorCode(t, b))
				require.Contains(t, string(b), tc.names, "the answer names what it refused")
			}
			_, present, err := h.adminSvc.MCPConnectionRedirectHosts(context.Background())
			require.NoError(t, err)
			require.False(t, present, "a refused list is not stored")
			require.NotEqual(t, "Not written", h.adminSvc.SiteName(context.Background()), "and nothing else of the body is")
		})
	}
}

// What the settings page needs to know before it offers the switch.
func TestSettingsPolicy_ConnectionsBaseURL(t *testing.T) {
	for _, tc := range []struct {
		name, baseURL string
		usable        bool
		reasonHas     string
	}{
		{"usable", "https://help.example.com", true, ""},
		{"http on another host", "http://help.example.com", false, "https"},
		{"a path", "https://help.example.com/desk", false, "no path"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, cleanup := harnessWithBaseURL(t, tc.baseURL)
			defer cleanup()
			res, b := adminSession(t, h).send(t, http.MethodGet, "/api/v1/admin/settings/policy", nil)
			require.Equal(t, http.StatusOK, res.StatusCode, string(b))
			var got struct {
				StepUp  []string `json:"step_up"`
				BaseURL *struct {
					Usable bool   `json:"usable"`
					Reason string `json:"reason"`
				} `json:"connections_base_url"`
			}
			require.NoError(t, json.Unmarshal(b, &got), string(b))
			require.NotNil(t, got.BaseURL, "the policy carries connections_base_url: %s", b)
			require.Equal(t, tc.usable, got.BaseURL.Usable)
			if tc.usable {
				require.Empty(t, got.BaseURL.Reason)
			} else {
				require.Contains(t, got.BaseURL.Reason, tc.reasonHas)
			}
			require.Contains(t, got.StepUp, admin.KeyMCPConnectionsEnabled, "what was there is still there")
		})
	}
}
