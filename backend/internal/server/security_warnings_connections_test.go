package server_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/netip"
	"net/url"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/config"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
)

// Two standing warnings for MCP connections (H6), in GET /admin/security-warnings:
//
//	mcp_connections_need_https  the switch is on and BASE_URL is no longer usable
//	trusted_proxies_unset       OAuth requests come from a private or loopback
//	                            address, TRUSTED_PROXIES is empty and BASE_URL is
//	                            a real host: every limit counts the proxy

type connectionWarnings struct {
	NeedHTTPS           *bool `json:"mcp_connections_need_https"`
	TrustedProxiesUnset *bool `json:"trusted_proxies_unset"`
}

func readConnectionWarnings(t *testing.T, h *harness) connectionWarnings {
	t.Helper()
	var w connectionWarnings
	require.NoError(t, json.Unmarshal(securityWarningsBody(t, h), &w))
	require.NotNil(t, w.NeedHTTPS, "mcp_connections_need_https is always present")
	require.NotNil(t, w.TrustedProxiesUnset, "trusted_proxies_unset is always present")
	return w
}

func TestSecurityWarnings_ConnectionsNeedHTTPS(t *testing.T) {
	for _, tc := range []struct {
		name, baseURL string
		on            bool
		want          bool
	}{
		{"on, usable", "https://help.example.com", true, false},
		{"on, loopback http", "http://localhost:8080", true, false},
		{"on, then BASE_URL became http", "http://help.example.com", true, true},
		{"on, then BASE_URL gained a path", "https://help.example.com/desk", true, true},
		{"off, unusable: nothing to warn about", "http://help.example.com", false, false},
		{"off, usable", "https://help.example.com", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, cleanup := harnessWithBaseURL(t, tc.baseURL)
			defer cleanup()
			require.NoError(t, h.adminSvc.SetBool(context.Background(), admin.KeyMCPConnectionsEnabled, tc.on))

			require.Equal(t, tc.want, *readConnectionWarnings(t, h).NeedHTTPS)
		})
	}
}

// An OAuth request is what sets the proxy warning, through the real endpoints:
// the limit key is computed there.
func TestSecurityWarnings_TrustedProxiesUnset(t *testing.T) {
	revoke := func(h *harness, remote string) {
		t.Helper()
		rr := h.oauth(t, oauthReq{
			method: http.MethodPost, path: "/oauth/revoke", remote: remote,
			body: url.Values{"token": {"x"}}.Encode(), contentType: formType,
		})
		require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
	}
	for _, tc := range []struct {
		name    string
		remote  string
		baseURL string
		proxies []string
		want    bool
	}{
		{"from a private address, no proxies listed", "10.0.0.5:4000", "https://help.example.com", nil, true},
		{"from loopback, no proxies listed", "127.0.0.1:4000", "https://help.example.com", nil, true},
		{"from a public address", "203.0.113.9:4000", "https://help.example.com", nil, false},
		{"from a private address, proxies listed", "10.0.0.5:4000", "https://help.example.com", []string{"10.0.0.0/8"}, false},
		{"BASE_URL is loopback", "127.0.0.1:4000", "http://localhost:8080", nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, cleanup := newHarnessCfg(t, 0, "", func(c *config.Config) {
				c.BaseURL = tc.baseURL
				for _, p := range tc.proxies {
					c.TrustedProxies = append(c.TrustedProxies, netip.MustParsePrefix(p))
				}
			})
			defer cleanup()
			require.False(t, *readConnectionWarnings(t, h).TrustedProxiesUnset, "nobody has asked yet")

			revoke(h, tc.remote)

			require.Equal(t, tc.want, *readConnectionWarnings(t, h).TrustedProxiesUnset)
		})
	}
}
