package middleware

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/ratelimit"
)

// Every refusal the authentication middleware writes is the API's one JSON
// envelope, served as application/json. http.Error served it as text/plain.
func TestErrorShape_MiddlewareRefusalsAreJSON(t *testing.T) {
	cases := []struct {
		name       string
		mw         func(http.Handler) http.Handler
		actor      *Actor
		wantStatus int
		wantCode   string
		wantMsg    string
	}{
		{"RequireScope without an actor", RequireScope(ticketsRead), nil, 401, "unauthorized", "authentication required"},
		{"RequireScope insufficient", RequireScope(ticketsWrite), &Actor{Machine: true, Scopes: nil}, 403, "insufficient_scope", "this credential does not carry the tickets:write scope"},
		{"DenyMachineCredentials without an actor", DenyMachineCredentials, nil, 401, "unauthorized", "authentication required"},
		{"DenyMachineCredentials machine", DenyMachineCredentials, &Actor{Machine: true}, 403, "session_required", "this action requires a signed-in session, not an API key or OAuth client"},
		{"RequireRole without an actor", RequireRole(user.RoleAdmin), nil, 401, "unauthorized", "authentication required"},
		{"RequireRole wrong role", RequireRole(user.RoleAdmin), &Actor{Role: user.RoleUser}, 403, "forbidden", "insufficient permissions"},
		{"RequirePasswordCurrent", RequirePasswordCurrent, &Actor{MustChangePassword: true}, 403, "password_change_required", "the password must be changed before anything else"},
		{"RequireMFAOrPasswordChange", RequireMFAOrPasswordChange, &Actor{}, 403, "mfa_required", "MFA verification required"},
		{"RequireMFA no MFA", RequireMFA, &Actor{}, 403, "mfa_required", "MFA verification required"},
		{"RequireMFA without an actor", RequireMFA, nil, 403, "mfa_required", "MFA verification required"},
		{"RequireMFA password owed", RequireMFA, &Actor{MustChangePassword: true}, 403, "password_change_required", "the password must be changed before anything else"},
		{"RequireRecentAuth stale", RequireRecentAuth(func() time.Time { return time.Unix(10_000, 0) }),
			&Actor{ProvedAt: time.Unix(1, 0)}, 403, "reauth_required", "Confirm it's you to continue."},
		{"RequireRecentAuth without an actor", RequireRecentAuth(time.Now), nil, 401, "unauthorized", "authentication required"},
		{"RequireRecentAuth machine", RequireRecentAuth(time.Now), &Actor{Machine: true, ProvedAt: time.Now()}, 403, "session_required", "this action requires a signed-in session, not an API key or OAuth client"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			next := http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
				t.Fatal("the refusal must not reach the handler")
			})
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			if tc.actor != nil {
				req = setActor(req, tc.actor)
			}
			rr := httptest.NewRecorder()
			tc.mw(next).ServeHTTP(rr, req)

			require.Equal(t, tc.wantStatus, rr.Code)
			require.Equal(t, "application/json", rr.Header().Get("Content-Type"))
			var got struct {
				Error struct {
					Code    string `json:"code"`
					Message string `json:"message"`
				} `json:"error"`
			}
			require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &got), rr.Body.String())
			require.Equal(t, tc.wantCode, got.Error.Code)
			require.Equal(t, tc.wantMsg, got.Error.Message)
		})
	}
}

// ActorLimit's two refusals are written here, not by the server package's
// helper, which a middleware cannot import: the same envelope, and the 429
// names when to come back.
func TestErrorShape_ActorLimitRefusalsAreJSON(t *testing.T) {
	cases := []struct {
		name       string
		store      *memStore
		wantStatus int
		wantCode   string
		wantMsg    string
		retryAfter bool
	}{
		{"over budget", spentStore(), 429, "rate_limited", "too many attempts; please wait and try again", true},
		{"counter fault", failingMemStore(), 500, "internal_error", "an internal error occurred", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			next := http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
				t.Fatal("the refusal must not reach the handler")
			})
			mw := ActorLimit(ratelimit.New(tc.store, "actor", 1, time.Minute))
			req := setActor(httptest.NewRequest(http.MethodPost, "/", nil), &Actor{MFAPassed: true})
			rr := httptest.NewRecorder()
			mw(next).ServeHTTP(rr, req)

			require.Equal(t, tc.wantStatus, rr.Code)
			require.Equal(t, "application/json", rr.Header().Get("Content-Type"))
			require.Equal(t, tc.retryAfter, rr.Header().Get("Retry-After") != "")
			var got struct {
				Error struct {
					Code    string `json:"code"`
					Message string `json:"message"`
				} `json:"error"`
			}
			require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &got), rr.Body.String())
			require.Equal(t, tc.wantCode, got.Error.Code)
			require.Equal(t, tc.wantMsg, got.Error.Message)
		})
	}
}
