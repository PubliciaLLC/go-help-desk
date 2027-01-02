package server_test

// A credential whose lookup fails (an API key, a session) is a fault: 500
// internal_error, never the 401 a credential that does not exist gets. A 401 would
// send an assistant to re-authorize and a person to sign in, for a database outage.

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCredentials_AnAPIKeyLookupFaultIs500(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	require.Equal(t, http.StatusOK, h.do(t, http.MethodGet, "/api/v1/tickets", nil).StatusCode, "healthy first")

	f := failStatement(h, "name: GetAPIKeyByHash :one")
	res := h.do(t, http.MethodGet, "/api/v1/tickets", nil)
	requireInternal(t, res.StatusCode, readBody(t, res))
	require.Positive(t, f.hits)
}

func TestCredentials_ASessionLookupFaultIs500(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	require.Equal(t, http.StatusOK, h.doAsUser(t, http.MethodGet, "/api/v1/tickets", nil).StatusCode, "healthy first")

	f := failStatement(h, "name: GetSession :one")
	res := h.doAsUser(t, http.MethodGet, "/api/v1/tickets", nil)
	requireInternal(t, res.StatusCode, readBody(t, res))
	require.Positive(t, f.hits)
}

func TestCredentials_AnOAuthClientLookupFaultIs500(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	c := h.newServiceClient(t, "Lookup fault", "tickets:read")
	require.Equal(t, http.StatusOK, h.doBearer(t, c.Token, http.MethodGet, "/api/v1/tickets", nil).StatusCode, "healthy first")

	f := failStatement(h, "name: GetOAuthClientWithUser :one")
	res := h.doBearer(t, c.Token, http.MethodGet, "/api/v1/tickets", nil)
	requireInternal(t, res.StatusCode, readBody(t, res))
	require.Positive(t, f.hits)
}

// A key that is not there is still the 401 it was.
func TestCredentials_AnUnknownKeyIsStill401(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	res := h.doGuest(t, http.MethodGet, "/api/v1/tickets", "", nil)
	require.Equal(t, http.StatusUnauthorized, res.StatusCode, readBody(t, res))
}
