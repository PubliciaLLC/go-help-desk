package middleware

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

func TestRequireResourceUnlessOwnKey(t *testing.T) {
	own := uuid.New()
	cases := []struct {
		name   string
		actor  *Actor
		urlID  string
		scopes []string
		want   int
	}{
		{"own key, no scope", &Actor{Machine: true, APIKeyID: own, Role: user.RoleAdmin}, own.String(), nil, http.StatusNoContent},
		{"another key, no scope", &Actor{Machine: true, APIKeyID: own, Role: user.RoleAdmin}, uuid.NewString(), nil, http.StatusForbidden},
		{"another key, with the scope", &Actor{Machine: true, APIKeyID: own, Role: user.RoleAdmin, Scopes: []string{"credentials:write"}}, uuid.NewString(), []string{"credentials:write"}, http.StatusNoContent},
		{"a client has no key id, so the nil id is no match", &Actor{Machine: true, Role: user.RoleStaff}, uuid.Nil.String(), nil, http.StatusForbidden},
		{"a session needs no scope", &Actor{Role: user.RoleAdmin}, uuid.NewString(), nil, http.StatusNoContent},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tc.actor.Scopes = tc.scopes
			r := chi.NewRouter()
			r.With(RequireResourceUnlessOwnKey(auth.ResourceCredentials, "id")).Delete("/{id}", func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(http.StatusNoContent)
			})
			req := httptest.NewRequest(http.MethodDelete, "/"+tc.urlID, nil)
			req = req.WithContext(WithActor(context.Background(), tc.actor))
			rr := httptest.NewRecorder()
			r.ServeHTTP(rr, req)
			if rr.Code != tc.want {
				t.Fatalf("got %d, want %d: %s", rr.Code, tc.want, rr.Body)
			}
		})
	}
}
