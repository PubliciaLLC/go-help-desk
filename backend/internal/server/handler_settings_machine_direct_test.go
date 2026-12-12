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

// handleUpdateSettings refuses a machine credential itself, whatever the route
// table says (C-04), and its own comment says not to delete the check as a
// duplicate of the route's DenyMachineCredentials. The route answers first now,
// so a test through the router passes on the route alone; this one mounts the
// handler bare, with a machine as the actor and the body that names the most
// dangerous keys. The Server has no stores: a handler that got past its check
// would panic on them, which fails the test too. The sibling for the webhook
// handlers is TestWebhookHandlers_RefuseAMachineWithoutTheRouter.
func TestSettingsHandler_RefusesAMachineWithoutTheRouter(t *testing.T) {
	s := &Server{}
	key := auth.APIKey{ID: uuid.New(), Scopes: []string{"settings:read", "settings:write"}}
	owner := user.User{ID: uuid.New(), Role: user.RoleAdmin}
	lookup := func(context.Context, string) (auth.APIKey, user.User, bool, error) { return key, owner, true, nil }

	mux := chi.NewRouter()
	mux.Use(authmw.APIKeyAuth(lookup, nil))
	mux.Patch("/settings", s.handleUpdateSettings)

	for name, body := range map[string]string{
		"an ordinary key":       `{"site_name":"Renamed"}`,
		"a step-up key":         `{"saml_required":true}`,
		"a server-kept key":     `{"site_logo_url":"https://x.example/a.png"}`,
		"a key that is nothing": `{"no_such_setting":1}`,
		"no keys at all":        `{}`,
	} {
		t.Run(name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPatch, "/settings", strings.NewReader(body))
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
