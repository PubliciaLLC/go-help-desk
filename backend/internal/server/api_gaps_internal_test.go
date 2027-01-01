package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/viewer"
	authmw "github.com/publiciallc/go-help-desk/backend/internal/middleware"
)

// A key matches its field without regard to case, and a key sent twice takes
// the last value. Clients rely on what the decoder has always done, so a
// stricter decoder is a change to the API.
func TestDecodeJSON_KeysIgnoreCaseAndTheLastOfTwoWins(t *testing.T) {
	for name, body := range map[string]string{
		"another case":            `{"SUBJECT":"b"}`,
		"twice":                   `{"subject":"a","subject":"b"}`,
		"twice, in two spellings": `{"subject":"a","Subject":"b"}`,
	} {
		t.Run(name, func(t *testing.T) {
			var dst struct {
				Subject string `json:"subject"`
			}
			r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body))
			r.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()

			require.True(t, decodeJSON(w, r, &dst), w.Body.String())
			require.Equal(t, "b", dst.Subject)
		})
	}
}

// A viewer of an account kind with no id names nobody, so the dashboard has no
// one to count for.
func TestDashboard_AViewerItCannotNameIs401(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/api/v1/dashboard", nil)
	r = r.WithContext(authmw.WithViewer(r.Context(), viewer.Viewer{Kind: viewer.Staff}))
	w := httptest.NewRecorder()

	(&Server{}).handleGetDashboard(w, r)

	require.Equal(t, http.StatusUnauthorized, w.Code, w.Body.String())
}
