package server_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/config"
)

func (h *harness) revoke(t *testing.T, f url.Values, mutate ...func(*oauthReq)) *httptest.ResponseRecorder {
	t.Helper()
	q := oauthReq{method: http.MethodPost, path: "/oauth/revoke", body: f.Encode(), contentType: formType}
	for _, m := range mutate {
		m(&q)
	}
	return h.oauth(t, q)
}

// requireRevoked200 is RFC 7009's answer: 200, nothing in the body, uncacheable.
func requireRevoked200(t *testing.T, rr *httptest.ResponseRecorder) {
	t.Helper()
	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
	require.Empty(t, rr.Body.String())
	require.Equal(t, "no-store", rr.Header().Get("Cache-Control"))
	require.Equal(t, "no-cache", rr.Header().Get("Pragma"))
	require.Equal(t, "*", rr.Header().Get("Access-Control-Allow-Origin"))
}

func TestRevoke_Always200AndDeletes(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	c := h.newApp(t, "Claude")

	// Unknown tokens, in any shape, and unknown or malformed apps: 200.
	for _, tok := range []string{"nonsense", "ghd_at_" + "A", "ghd_rt_" + "A", " "} {
		requireRevoked200(t, h.revoke(t, url.Values{"token": {tok}, "client_id": {c.ClientID}}))
	}
	requireRevoked200(t, h.revoke(t, url.Values{"token": {"x"}, "client_id": {"garbage"}}))
	requireRevoked200(t, h.revoke(t, url.Values{"token": {"x"}}))

	// A refresh token deletes the whole connection, access token included.
	at, rt := h.issue(t, c)
	require.Len(t, h.grants(t), 1)
	requireRevoked200(t, h.revoke(t, url.Values{"token": {rt}, "client_id": {c.ClientID}, "token_type_hint": {"access_token"}}))
	require.Empty(t, h.grants(t))
	require.False(t, h.accessWorks(t, at))
	// Again: still 200.
	requireRevoked200(t, h.revoke(t, url.Values{"token": {rt}, "client_id": {c.ClientID}}))

	// An access token does too.
	at, _ = h.issue(t, c)
	requireRevoked200(t, h.revoke(t, url.Values{"token": {at}, "client_id": {c.ClientID}}))
	require.Empty(t, h.grants(t))

	// Basic's username is the client_id.
	at, _ = h.issue(t, c)
	requireRevoked200(t, h.revoke(t, url.Values{"token": {at}}, func(q *oauthReq) {
		q.header = map[string]string{"Authorization": "Basic " + basicOf(c.ClientID, "ignored")}
	}))
	require.Empty(t, h.grants(t))

	// Audited as the app's own revocation.
	var n int
	require.NoError(t, h.tx.QueryRow(`SELECT count(*) FROM audit_log WHERE entity_type = 'oauth_grant' AND action = 'connection_revoked' AND before->>'connection_reason' = 'client'`).Scan(&n))
	require.NotZero(t, n)
}

func TestRevoke_BadRequestsAreInvalidRequest(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	c := h.newApp(t, "Claude")

	requireOAuthError(t, h.revoke(t, url.Values{"client_id": {c.ClientID}}), http.StatusBadRequest, "invalid_request")
	requireOAuthError(t, h.revoke(t, url.Values{"token": {"x"}, "client_id": {c.ClientID}}, func(q *oauthReq) { q.contentType = "application/json" }), http.StatusBadRequest, "invalid_request")
	requireOAuthError(t, h.revoke(t, nil, func(q *oauthReq) { q.body = "token=a&token=b" }), http.StatusBadRequest, "invalid_request")
	rr := h.oauth(t, oauthReq{method: http.MethodGet, path: "/oauth/revoke"})
	requireOAuthError(t, rr, http.StatusMethodNotAllowed, "invalid_request")
	require.Equal(t, "POST", rr.Header().Get("Allow"))
}

func TestRevoke_OtherClientNoop(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	c := h.newApp(t, "Claude", "https://app.example/cb")
	other := h.newApp(t, "Other", "https://other.example/cb")
	at, rt := h.issue(t, c)

	for _, tok := range []string{at, rt} {
		requireRevoked200(t, h.revoke(t, url.Values{"token": {tok}, "client_id": {other.ClientID}}))
	}
	require.Len(t, h.grants(t), 1, "a different app cannot revoke it")
	require.True(t, h.accessWorks(t, at))
	require.Equal(t, http.StatusOK, h.refresh(t, c, rt).Code)
}

func TestRevoke_WorksWhileOff(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	c := h.newApp(t, "Claude")
	_, rt := h.issue(t, c)

	require.NoError(t, h.adminSvc.SetBool(context.Background(), "mcp_connections_enabled", false))
	// Everything else is 404 while off...
	require.Equal(t, http.StatusNotFound, h.refresh(t, c, rt).Code)
	// ...but removing access is always allowed.
	requireRevoked200(t, h.revoke(t, url.Values{"token": {rt}, "client_id": {c.ClientID}}))
	require.Empty(t, h.grants(t))
}

func TestRevoke_Limited(t *testing.T) {
	h, cleanup := newHarnessCfg(t, 0, "", func(c *config.Config) {})
	defer cleanup()
	connectionsOn(t, h)
	lim := h.srv.OAuthLimitersForTest()[4]
	for i := 0; i < 600; i++ {
		ok, err := lim.Allow(context.Background(), "192.0.2.1")
		require.NoError(t, err)
		require.True(t, ok)
	}
	rr := h.revoke(t, url.Values{"token": {"x"}, "client_id": {"y"}})
	requireOAuthError(t, rr, http.StatusTooManyRequests, "temporarily_unavailable")
	require.NotEmpty(t, rr.Header().Get("Retry-After"))
}
