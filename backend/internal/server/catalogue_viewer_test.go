package server_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
)

// settingsReads is how many statements since the last reset read the settings
// table, however they ask.
func (r *recorder) settingsReads() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	for _, q := range r.sql {
		if strings.Contains(q, "FROM settings") {
			n++
		}
	}
	return n
}

// The catalogue handlers read what the request's viewer carries and ask the
// settings nothing of their own. A handler that works out the caller's levels
// again (the way levelsFor did) reads the four settings a second time, and, worse,
// could answer from a different policy than the one the viewer was built with:
// swapping the group's builder would then change nothing the tests could see.
// So each signed-in request to each of the three routes costs the viewer's one
// statement and no other read of the settings.
func TestCatalogue_HandlersReadTheViewerNotTheSettings(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	tree := buildChoiceTree(t, h)
	setChoice(t, h, usersItemKey, true)
	require.NoError(t, h.adminSvc.SetBool(t.Context(), admin.KeyGuestSubmissionEnabled, true))
	rec := useRecordingSettings(h)

	paths := []string{
		"/api/v1/categories",
		"/api/v1/categories/" + tree.cat.String() + "/types",
		"/api/v1/categories/" + tree.cat.String() + "/types/" + tree.typ.String() + "/items",
	}
	for _, who := range []struct {
		name   string
		cookie string
	}{
		{"requester", h.session(t, asReporter)},
		{"staff", h.session(t, asStaff)},
		{"admin", h.session(t, asAdmin)},
	} {
		for _, p := range paths {
			rec.reset()
			res := h.doSession(t, who.cookie, http.MethodGet, p, nil)
			require.Equal(t, http.StatusOK, res.StatusCode, "%s %s: %s", who.name, p, readAll(t, res))
			require.Equal(t, 1, rec.settingsReads(), "%s %s: reads of the settings table (the viewer's one statement)", who.name, p)
		}
	}
}
