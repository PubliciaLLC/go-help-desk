package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	authmw "github.com/publiciallc/go-help-desk/backend/internal/middleware"
)

// A save that keeps links is refused on the proof before it reads, builds or
// writes anything: the server here has nothing to do any of that with. No database.
func TestKeepLinksFrom_AsksBeforeAnything(t *testing.T) {
	s := &Server{}
	for _, save := range []struct {
		name    string
		handler http.HandlerFunc
	}{
		{"oidc", s.handleSaveOIDCConfig},
		{"saml", s.handleSaveSAMLConfig},
	} {
		for _, tc := range []struct {
			name  string
			actor authmw.Actor
			code  string
		}{
			{"through SSO", authmw.Actor{ProvedAt: time.Now(), ProvedBySSO: true}, "reauth_required"},
			{"five minutes ago", authmw.Actor{ProvedAt: time.Now().Add(-5 * time.Minute)}, "reauth_required"},
			{"a key or OAuth client", authmw.Actor{Machine: true, ProvedAt: time.Now()}, "session_required"},
		} {
			t.Run(save.name+" "+tc.name, func(t *testing.T) {
				actor := tc.actor
				actor.UserID = uuid.New()
				r := httptest.NewRequest(http.MethodPut, "/", strings.NewReader(`{"keep_links_from":"https://old.test"}`))
				r.Header.Set("Content-Type", "application/json")
				w := httptest.NewRecorder()
				save.handler(w, r.WithContext(authmw.WithActor(r.Context(), &actor)))
				require.Equal(t, http.StatusForbidden, w.Code, "body: %s", w.Body)
				require.Contains(t, w.Body.String(), tc.code)
			})
		}
	}
}
