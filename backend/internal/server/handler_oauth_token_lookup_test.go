package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/config"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// failingClients is an OAuthClientLookup that answers every lookup with err.
type failingClients struct{ err error }

func (f failingClients) GetWithUser(context.Context, string) (auth.OAuthClient, user.User, error) {
	return auth.OAuthClient{}, user.User{}, f.err
}

// A client that is not there is bad credentials; a lookup that failed is the
// server's fault. Answering the second with 401 and a Basic challenge makes a
// database outage look to every integration like a revoked secret, and sends
// somebody to rotate a secret that was fine.
func TestOAuthToken_LookupFailureIsNotBadCredentials(t *testing.T) {
	serve := func(lookup OAuthClientLookup, basic bool) *httptest.ResponseRecorder {
		s := New(&config.Config{JWTSecret: probeJWTSecret}, probeSessionStore{}, nil, &ticket.Service{},
			nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, lookup, nil, nil, nil, nil)
		v := url.Values{"grant_type": {"client_credentials"}}
		if !basic {
			v.Set("client_id", "c")
			v.Set("client_secret", "s")
		}
		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/oauth/token", strings.NewReader(v.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if basic {
			req.SetBasicAuth("c", "s")
		}
		rr := httptest.NewRecorder()
		s.ServeHTTP(rr, req)
		return rr
	}

	for _, basic := range []bool{false, true} {
		t.Run(fmt.Sprintf("a missing client, Basic %v, is 401", basic), func(t *testing.T) {
			rr := serve(failingClients{fmt.Errorf("getting client: %w", auth.ErrNotFound)}, basic)
			require.Equal(t, http.StatusUnauthorized, rr.Code, rr.Body.String())
			require.Contains(t, rr.Body.String(), "invalid_client")
		})
		t.Run(fmt.Sprintf("a failed lookup, Basic %v, is 500", basic), func(t *testing.T) {
			rr := serve(failingClients{errors.New("connection refused")}, basic)
			require.Equal(t, http.StatusInternalServerError, rr.Code, rr.Body.String())
			require.NotContains(t, rr.Body.String(), "invalid_client")
			require.Empty(t, rr.Header().Get("WWW-Authenticate"), "the credentials were not at fault, so nothing is challenged")
			require.NotContains(t, rr.Body.String(), "connection refused", "the cause stays in the log")
		})
	}
}
