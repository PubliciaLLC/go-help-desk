package server

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/authstore"
)

// The mask is the part of an address a key may read (C-08, DE-7): scheme, host
// and port, and "/…" when something follows. For Slack, Teams and Discord the
// path IS the credential.
func TestMaskWebhookURL(t *testing.T) {
	cases := []struct{ name, in, want string }{
		{"path and query", "https://example.com:22/hook?token=SECRET", "https://example.com:22/…"},
		{"path only", "https://hooks.slack.com/services/T000/B000/XXXX", "https://hooks.slack.com/…"},
		{"bare host", "https://example.com", "https://example.com"},
		{"root path", "https://example.com/", "https://example.com"},
		{"query on the root", "https://example.com/?k=SECRET", "https://example.com/…"},
		{"query without a path", "https://example.com?k=SECRET", "https://example.com/…"},
		{"userinfo is dropped", "https://user:SECRET@example.com/hook", "https://example.com/…"},
		{"userinfo on a bare host", "https://user:SECRET@example.com", "https://example.com"},
		{"a fragment may carry a token too", "https://example.com/#SECRET", "https://example.com/…"},
		{"http and a port", "http://example.com:8080/a", "http://example.com:8080/…"},
		{"not a URL says nothing", "://SECRET", ""},
		{"no host says nothing", "mailto:SECRET", ""},
		{"empty", "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := maskWebhookURL(tc.in)
			require.Equal(t, tc.want, got)
			require.NotContains(t, got, "SECRET")
		})
	}
}

// The view carries the address only to a person; a machine credential gets the
// mask and no "url" key at all (not an empty one).
func TestWebhookView_URLOnlyForASession(t *testing.T) {
	wh := authstore.WebhookConfig{URL: "https://example.com/hook?token=SECRET", Events: []string{"*"}, Secret: "0123456789abcdef"}

	b, err := json.Marshal(newWebhookView(wh, true))
	require.NoError(t, err)
	var full map[string]any
	require.NoError(t, json.Unmarshal(b, &full))
	require.Equal(t, "https://example.com/hook?token=SECRET", full["url"])
	require.Equal(t, "https://example.com/…", full["url_masked"])
	require.NotContains(t, full, "secret", "the signing secret is never in a response")

	b, err = json.Marshal(newWebhookView(wh, false))
	require.NoError(t, err)
	require.NotContains(t, string(b), "SECRET")
	var masked map[string]any
	require.NoError(t, json.Unmarshal(b, &masked))
	require.NotContains(t, masked, "url")
	require.Equal(t, "https://example.com/…", masked["url_masked"])
	// Everything else a client relied on is still there.
	for _, k := range []string{"id", "events", "enabled", "created_at", "payload_format", "last_delivery", "paused", "filter"} {
		require.Contains(t, masked, k)
	}
}
