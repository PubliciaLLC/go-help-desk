package server_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// UXP-13: the credential a caller names wins over the cookie the browser
// happens to hold.

func (h *harness) keyWithScopes(t *testing.T, owner uuid.UUID, scopes ...string) string {
	t.Helper()
	raw, hashed, err := auth.GenerateToken()
	require.NoError(t, err)
	require.NoError(t, h.authStore.CreateAPIKey(context.Background(), auth.APIKey{
		ID: uuid.New(), Name: "scoped", HashedToken: hashed, UserID: owner, Scopes: scopes, CreatedAt: time.Now(),
	}, user.RoleStaff))
	return raw
}

// send issues one request carrying the cookie jar and extra headers.
func (h *harness) sendWith(t *testing.T, jar []*http.Cookie, method, path string, body any, headers map[string]string) (*http.Response, []byte) {
	t.Helper()
	s := &session{h: h, jar: jar}
	return s.sendWithHeaders(t, method, path, body, headers)
}

func TestSessionAuth_KeyHeaderWins(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	jar := cookiesFrom(h.sessionCookieFor(t, auth.SessionData{UserID: h.adminID, Role: user.RoleAdmin, MFAPassed: true}))
	ticket := map[string]any{"subject": "s", "description": "d", "category_id": h.catID.String(), "priority": "low"}

	// Control: the session alone is the administrator, who may file.
	res, _ := h.sendWith(t, jar, http.MethodPost, "/api/v1/tickets", ticket, nil)
	require.Equal(t, http.StatusCreated, res.StatusCode, "control: the cookie alone files a ticket")

	t.Run("a read-only key acts as that key, not as the signed-in administrator", func(t *testing.T) {
		key := h.keyWithScopes(t, h.staffID, "tickets:read")
		res, body := h.sendWith(t, jar, http.MethodPost, "/api/v1/tickets", ticket, map[string]string{"Authorization": "ApiKey " + key})
		require.Equal(t, http.StatusForbidden, res.StatusCode, "body: %s", body)
		require.Equal(t, "insufficient_scope", errCodeOf(t, body))
	})

	t.Run("a key that does not exist authenticates nobody", func(t *testing.T) {
		res, _ := h.sendWith(t, jar, http.MethodGet, "/api/v1/tickets", nil, map[string]string{"Authorization": "ApiKey not-a-real-key"})
		require.Equal(t, http.StatusUnauthorized, res.StatusCode, "the cookie is not a fallback")
	})

	t.Run("nor does a bad bearer token", func(t *testing.T) {
		res, _ := h.sendWith(t, jar, http.MethodGet, "/api/v1/tickets", nil, map[string]string{"Authorization": "Bearer not.a.token"})
		require.Equal(t, http.StatusUnauthorized, res.StatusCode)
	})

	t.Run("a good key and a session on a session-only route is the key's answer", func(t *testing.T) {
		res, body := h.sendWith(t, jar, http.MethodGet, "/api/v1/me/api-keys", nil, map[string]string{"Authorization": "ApiKey " + h.apiKey})
		require.Equal(t, http.StatusForbidden, res.StatusCode, "body: %s", body)
		require.Equal(t, "session_required", errCodeOf(t, body),
			"the key is judged as a key (a machine credential on a session-only route), not as the cookie's administrator")
	})
}

// A reverse proxy doing HTTP Basic makes the browser send the header on every
// request; the session must still count.
func TestSessionAuth_BasicHeaderKeepsTheSession(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	jar := cookiesFrom(h.sessionCookieFor(t, auth.SessionData{UserID: h.adminID, Role: user.RoleAdmin, MFAPassed: true}))

	res, _ := h.sendWith(t, jar, http.MethodGet, "/api/v1/me/api-keys", nil, map[string]string{"Authorization": "Basic dXNlcjpwYXNz"})
	res.Body.Close()
	require.Equal(t, http.StatusOK, res.StatusCode, "a session-only route answers the session")

	m := meBody(t, &session{h: h, jar: jar})
	require.Equal(t, "admin", m["role"])
}

func TestSessionAuth_GuestTokenOnGuestRouteIsTheGuest(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	tk, token := seedGuestTicket(t, h)
	jar := cookiesFrom(h.sessionCookieFor(t, auth.SessionData{UserID: h.adminID, Role: user.RoleAdmin, MFAPassed: true}))

	res, body := h.sendWith(t, jar, http.MethodGet, "/api/v1/guest/ticket", nil, map[string]string{"Authorization": "Guest " + token})
	require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)
	// The answer is the guest's own ticket, by its token. This is a pin, not a
	// proof of the control: the guest route never reads the actor, so no change
	// to SessionAuth could make it answer otherwise. It stops a rule that
	// treated "Guest " as a named credential from breaking the guest link.
	require.Contains(t, string(body), tk.TrackingNumber)
	require.Contains(t, string(body), "Printer jammed")
}

// C-03 defence in depth, through the whole server. The harness's requester has
// a key row (a state a database edit, or a row that outlived the cleanup,
// could produce); it opens nothing.
func TestAPIKeyAuth_RequesterKeyIsRefusedByTheServer(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/tickets", nil)
	req.Header.Set("Authorization", "ApiKey "+h.userKeyRow)
	rr := httptest.NewRecorder()
	h.srv.ServeHTTP(rr, req)
	require.Equal(t, http.StatusUnauthorized, rr.Code)

	// Staff and administrator keys are unaffected.
	require.Equal(t, http.StatusOK, h.do(t, http.MethodGet, "/api/v1/tickets", nil).StatusCode)
}

// A requester's machine credential is an OAuth client whose service user has
// role user, and it is scope-limited like any other: before C-03 the requester's
// API key covered this. (The harness's requester tests now run a session, which
// skips scope checks; this is the case that keeps the machine path covered.)
func TestRequesterOAuthClient_IsStillScopeLimited(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	c := h.newServiceClient(t, "requester client", "tickets:read")
	require.NoError(t, h.userSvc.SetRole(context.Background(), c.UserID, user.RoleUser, nil))
	send := h.bearerSend(t, c.Token)

	res := send(http.MethodGet, "/api/v1/tickets", nil)
	res.Body.Close()
	require.Equal(t, http.StatusOK, res.StatusCode, "a requester client is served: BearerAuth does not refuse a role with no scopes")

	res = send(http.MethodPost, "/api/v1/tickets", map[string]any{
		"subject": "s", "description": "d", "category_id": h.catID.String(), "priority": "low",
	})
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	require.Equal(t, http.StatusForbidden, res.StatusCode, "body: %s", body)
	require.Equal(t, "insufficient_scope", errCodeOf(t, body), "the client holds tickets:read only")

	// And what the scope would allow, a requester session may do: the session
	// is the person, the client is the integration.
	res = h.doAsUser(t, http.MethodPost, "/api/v1/tickets", map[string]any{
		"subject": "s", "description": "d", "category_id": h.catID.String(), "priority": "low",
	})
	res.Body.Close()
	require.Equal(t, http.StatusCreated, res.StatusCode)
}
