package middleware

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gorilla/sessions"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// faultyStore is a session store whose read fails, as a database outage would.
type faultyStore struct{}

func (faultyStore) Get(_ *http.Request, name string) (*sessions.Session, error) {
	return sessions.NewSession(faultyStore{}, name), errors.New("pq: the database is down at 10.0.0.5")
}

func (faultyStore) New(_ *http.Request, name string) (*sessions.Session, error) {
	return sessions.NewSession(faultyStore{}, name), errors.New("pq: the database is down at 10.0.0.5")
}

func (faultyStore) Save(*http.Request, http.ResponseWriter, *sessions.Session) error { return nil }

// A credential whose lookup fails is a fault: 500 internal_error, the handler
// does not run, and the answer is not "no such credential" (a 401 the client
// would act on as a revoked secret).
func TestAPIKeyAuth_ALookupFaultIs500(t *testing.T) {
	boom := errors.New("pq: the database is down at 10.0.0.5")
	ran := false
	h := APIKeyAuth(func(context.Context, string) (auth.APIKey, user.User, bool, error) {
		return auth.APIKey{}, user.User{}, false, boom
	}, nil)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { ran = true }))
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "ApiKey abc123")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	require.Equal(t, http.StatusInternalServerError, rec.Code, rec.Body.String())
	require.Contains(t, rec.Body.String(), "internal_error")
	require.NotContains(t, rec.Body.String(), "unauthorized")
	require.NotContains(t, rec.Body.String(), "database")
	require.False(t, ran)
}

// A key that is not found passes through, as it did: only a fault is refused.
func TestAPIKeyAuth_NotFoundPassesThrough(t *testing.T) {
	ran := false
	h := APIKeyAuth(func(context.Context, string) (auth.APIKey, user.User, bool, error) {
		return auth.APIKey{}, user.User{}, false, nil
	}, nil)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ran = true
		require.Nil(t, GetActor(r))
	}))
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "ApiKey abc123")
	h.ServeHTTP(httptest.NewRecorder(), req)
	require.True(t, ran)
}

func TestBearerAuth_ALookupFaultIs500(t *testing.T) {
	const jwtSecret = "credential-fault-secret-0123456789"
	client := auth.OAuthClient{ID: [16]byte{1}, ClientID: "client-a"}
	token, err := auth.IssueAccessToken(client, []string{"tickets:read"}, jwtSecret)
	require.NoError(t, err)

	ran := false
	h := BearerAuth(jwtSecret, func(context.Context, string) (auth.OAuthClient, user.User, bool, error) {
		return auth.OAuthClient{}, user.User{}, false, errors.New("pq: the database is down")
	})(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { ran = true }))
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	require.Equal(t, http.StatusInternalServerError, rec.Code, rec.Body.String())
	require.Contains(t, rec.Body.String(), "internal_error")
	require.Empty(t, rec.Header().Get("WWW-Authenticate"), "the credentials were not at fault")
	require.False(t, ran)
}

// On a session read fault only POST LogoutPath reaches its handler; every other
// request, including near misses, is answered 500 by SessionAuth.
func TestSessionAuth_ReadFaultPassesOnlyPOSTLogout(t *testing.T) {
	const logout = "/api/v1/auth/local/logout"
	cases := []struct {
		name     string
		method   string
		target   string
		wantPass bool
	}{
		{"POST logout passes", http.MethodPost, logout, true},
		{"GET logout", http.MethodGet, logout, false},
		{"HEAD logout", http.MethodHead, logout, false},
		{"PUT logout", http.MethodPut, logout, false},
		{"DELETE logout", http.MethodDelete, logout, false},
		{"OPTIONS logout", http.MethodOptions, logout, false},
		{"POST logout with a suffix", http.MethodPost, logout + "/x", false},
		{"POST logout with a trailing slash", http.MethodPost, logout + "/", false},
		{"POST login", http.MethodPost, "/api/v1/auth/local/login", false},
		{"GET me", http.MethodGet, "/api/v1/me", false},
		{"POST sessions revoke", http.MethodPost, "/api/v1/me/sessions/revoke", false},
		{"POST logout with an encoded letter", http.MethodPost, "/api/v1/auth/local/%6cogout", false},
		{"POST logout with an encoded slash", http.MethodPost, "/api/v1/auth/local%2Flogout", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ran := false
			h := SessionAuth(faultyStore{})(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				ran = true
				w.WriteHeader(http.StatusNoContent)
			}))
			req := httptest.NewRequest(tc.method, tc.target, nil)
			req.AddCookie(&http.Cookie{Name: auth.SessionName, Value: "x"})
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)

			require.Equal(t, tc.wantPass, ran)
			if tc.wantPass {
				require.Equal(t, http.StatusNoContent, rec.Code)
				return
			}
			require.Equal(t, http.StatusInternalServerError, rec.Code, rec.Body.String())
			require.Contains(t, rec.Body.String(), "internal_error")
		})
	}
}

func TestSessionAuth_AStoreFaultIs500(t *testing.T) {
	ran := false
	h := SessionAuth(faultyStore{})(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { ran = true }))
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.AddCookie(&http.Cookie{Name: auth.SessionName, Value: "x"})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	require.Equal(t, http.StatusInternalServerError, rec.Code, rec.Body.String())
	require.Contains(t, rec.Body.String(), "internal_error")
	require.NotContains(t, rec.Body.String(), "database")
	require.False(t, ran)
}
