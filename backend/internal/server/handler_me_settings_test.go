package server_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
)

// GET /me asks for a dozen settings; it reads them in one statement, whoever
// asks.
func TestGetMe_ReadsSettingsInOneStatement(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	reporter := h.session(t, asReporter)
	rec := useRecordingSettings(h)

	get := func(res *http.Response) {
		t.Helper()
		res.Body.Close()
		require.Equal(t, http.StatusOK, res.StatusCode)
	}
	cases := []struct {
		name string
		do   func() *http.Response
	}{
		{"staff", func() *http.Response { return h.do(t, http.MethodGet, "/api/v1/me", nil) }},
		{"admin", func() *http.Response { return h.doAsAdmin(t, http.MethodGet, "/api/v1/me", nil) }},
		{"requester session", func() *http.Response { return h.doSession(t, reporter, http.MethodGet, "/api/v1/me", nil) }},
	}
	for _, tc := range cases {
		rec.reset()
		get(tc.do())
		require.Equal(t, 1, rec.settingsReads(), tc.name)
	}
}
