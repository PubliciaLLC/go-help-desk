package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	authmw "github.com/publiciallc/go-help-desk/backend/internal/middleware"
)

// The webhook handlers refuse a machine credential themselves, whatever the
// route table says (C-08). Once the routes carry the same rule, a test through
// the router passes on the route alone, so this one mounts the handlers bare:
// the router's rule is absent, and the handler's own is all that stands between
// a key and the hook. The Server has no stores: a handler that got past its
// check would panic on them, which fails the test too.
func TestWebhookHandlers_RefuseAMachineWithoutTheRouter(t *testing.T) {
	s := &Server{}
	key := auth.APIKey{ID: uuid.New(), Scopes: []string{"webhooks:write", "webhooks:read"}}
	owner := user.User{ID: uuid.New(), Role: user.RoleAdmin}
	lookup := func(context.Context, string) (auth.APIKey, user.User, bool, error) { return key, owner, true, nil }

	mux := chi.NewRouter()
	mux.Use(authmw.APIKeyAuth(lookup, nil))
	mux.Post("/hooks", s.handleCreateWebhook)
	mux.Patch("/hooks/{id}", s.handleUpdateWebhook)
	mux.Post("/hooks/{id}/reapprove", s.handleReapproveWebhook)

	for _, tc := range []struct {
		name, method, path, body string
	}{
		{"create", http.MethodPost, "/hooks", `{"url":"https://8.8.8.8/hook","events":["*"]}`},
		{"update", http.MethodPatch, "/hooks/" + uuid.NewString(), `{"enabled":false}`},
		{"update, re-pointing", http.MethodPatch, "/hooks/" + uuid.NewString(), `{"url":"https://8.8.8.8/other"}`},
		{"reapprove", http.MethodPost, "/hooks/" + uuid.NewString() + "/reapprove", ``},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
			req.Header.Set("Authorization", "ApiKey GHD_anything")
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, req)

			require.Equal(t, http.StatusForbidden, rec.Code, rec.Body.String())
			var out struct{ Error struct{ Code string } }
			require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &out))
			require.Equal(t, "session_required", out.Error.Code)
		})
	}
}
