package server_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
)

// GET /me asks for a dozen settings; it reads them in one statement, whoever
// asks. The dashboard and a ticket add one to the statement their viewer costs.
func TestSettingsReads_PerPage(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ticketID := createTicketAsAdmin(t, h, "settings reads")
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
		most int
	}{
		{"me, staff", func() *http.Response { return h.do(t, http.MethodGet, "/api/v1/me", nil) }, 1},
		{"me, admin", func() *http.Response { return h.doAsAdmin(t, http.MethodGet, "/api/v1/me", nil) }, 1},
		{"me, requester session", func() *http.Response { return h.doSession(t, reporter, http.MethodGet, "/api/v1/me", nil) }, 1},
		{"dashboard", func() *http.Response { return h.do(t, http.MethodGet, "/api/v1/dashboard", nil) }, 2},
		{"ticket", func() *http.Response { return h.doAsAdmin(t, http.MethodGet, "/api/v1/tickets/"+ticketID, nil) }, 2},
	}
	for _, tc := range cases {
		rec.reset()
		get(tc.do())
		require.LessOrEqual(t, rec.settingsReads(), tc.most, tc.name)
		require.Positive(t, rec.settingsReads(), "%s: the reads are not being counted", tc.name)
	}
}
