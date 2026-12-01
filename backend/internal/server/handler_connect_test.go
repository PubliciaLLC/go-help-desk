package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/connectionstore"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/connection"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// The consent page's three routes (H6, DESIGN "The consent page"): the person
// is sent here by an app, reads what is asked and allows or cancels it. The
// browser holds a binding cookie that only the browser which started the
// request has; the handle is in the body, never in a path.

// consentAddr gives each stored request an origin of its own: ten pending
// requests per (origin, app) is a cap, and these tests are not about it.
var consentAddr atomic.Int32

// startRequest is an app sending a person to the consent page: the authorize
// request, and the handle and binding the browser then holds.
func (h *harness) startRequest(t *testing.T, app connection.Client, kv ...string) (handle, binding string) {
	t.Helper()
	addr := fmt.Sprintf("198.51.%d.%d:4000", consentAddr.Add(1)/250, consentAddr.Load()%250+1)
	return handleAndBinding(t, h.oauthAuthorize(t, authQuery(app, kv...), from(addr)))
}

// bindingName is the binding cookie's name for this harness's BASE_URL. It is
// this file's own statement of the contract (TestAuthorize_CookieAttributes pins
// the server's side): the __Host- prefix on https, a plain name on loopback http.
func (h *harness) bindingName() string {
	if strings.HasPrefix(h.cfg.BaseURL, "https://") {
		return "__Host-ghd_connect"
	}
	return "ghd_connect"
}

// browserCall is one request of the consent page: session is the person's
// Cookie header ("" for no session) and binding the value of the browser's
// binding cookie ("" sends none).
func (h *harness) browserCall(t *testing.T, path string, body any, session, binding string, header ...string) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		require.NoError(t, json.NewEncoder(&buf).Encode(body))
	}
	req := httptest.NewRequest(http.MethodPost, path, &buf)
	req.Header.Set("Content-Type", "application/json")
	cookie := session
	if binding != "" {
		if cookie != "" {
			cookie += "; "
		}
		cookie += h.bindingName() + "=" + binding
	}
	if cookie != "" {
		req.Header.Set("Cookie", cookie)
	}
	for i := 0; i+1 < len(header); i += 2 {
		req.Header.Set(header[i], header[i+1])
	}
	rr := httptest.NewRecorder()
	h.srv.ServeHTTP(rr, req)
	return rr
}

const (
	connectRequestPath = "/api/v1/connect/request"
	connectApprovePath = "/api/v1/connect/approve"
	connectDenyPath    = "/api/v1/connect/deny"
)

// consentView is the answer to a pending request.
type consentView struct {
	ClientName string `json:"client_name"`
	Redirect   struct {
		Kind              string `json:"kind"`
		Host              string `json:"host"`
		RegistrableDomain string `json:"registrable_domain"`
		URI               string `json:"uri"`
	} `json:"redirect"`
	ScopesRequested     []string `json:"scopes_requested"`
	DefaultScopes       []string `json:"default_scopes"`
	FirstSeen           bool     `json:"first_seen"`
	ExistingConnections int      `json:"existing_connections"`
	ExpiresAt           string   `json:"expires_at"`
	You                 struct {
		DisplayName string `json:"display_name"`
		Email       string `json:"email"`
		Role        string `json:"role"`
	} `json:"you"`
	SiteName string `json:"site_name"`
}

func decodeBody[T any](t *testing.T, rr *httptest.ResponseRecorder) T {
	t.Helper()
	var v T
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &v), "body: %s", rr.Body.String())
	return v
}

// requireRefusal is "answered status with this code of the error envelope".
func requireRefusal(t *testing.T, rr *httptest.ResponseRecorder, status int, code string) {
	t.Helper()
	require.Equal(t, status, rr.Code, rr.Body.String())
	require.Equal(t, code, errCode(t, rr.Body.Bytes()), rr.Body.String())
}

func redirectOf(t *testing.T, rr *httptest.ResponseRecorder) *url.URL {
	t.Helper()
	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
	body := decodeBody[struct {
		RedirectTo string `json:"redirect_to"`
	}](t, rr)
	u, err := url.Parse(body.RedirectTo)
	require.NoError(t, err)
	return u
}

func approveBody(handle string, role user.Role, scopes ...string) map[string]any {
	if len(scopes) == 0 {
		scopes = connection.Grantable()
	}
	return map[string]any{"handle": handle, "scopes": scopes, "role": string(role), "disconnect_older": false}
}

func (h *harness) grantCount(t *testing.T, userID uuid.UUID) int {
	t.Helper()
	var n int
	require.NoError(t, h.tx.QueryRow(`SELECT count(*) FROM oauth_grants WHERE user_id = $1`, userID).Scan(&n))
	return n
}

// seedGrant is a person's approved connection to an app, made through the
// Service as the consent page does.
func (h *harness) seedGrant(t *testing.T, app connection.Client, userID uuid.UUID, role user.Role, scopes ...string) {
	t.Helper()
	handle, binding := h.startRequest(t, app)
	if len(scopes) == 0 {
		scopes = connection.Grantable()
	}
	_, err := h.connections.Approve(context.Background(), connection.ApproveInput{
		Handle: handle, Binding: binding, UserID: userID, SessionID: h.liveSession(t, userID), ShownRole: role, Scopes: scopes,
	})
	require.NoError(t, err)
}

func TestConsent_PendingRequestDetails(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	app := h.newApp(t, "Claude", "https://app.example/cb")
	handle, binding := h.startRequest(t, app)

	rr := h.browserCall(t, connectRequestPath, map[string]any{"handle": handle}, h.session(t, asReporter), binding)
	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
	require.Equal(t, "no-store", rr.Header().Get("Cache-Control"))
	v := decodeBody[consentView](t, rr)

	require.Equal(t, "Claude", v.ClientName)
	require.Equal(t, "web", v.Redirect.Kind)
	require.Equal(t, "app.example", v.Redirect.Host)
	require.Equal(t, "app.example", v.Redirect.RegistrableDomain)
	require.Equal(t, "https://app.example/cb", v.Redirect.URI)
	require.Equal(t, connection.Grantable(), v.ScopesRequested)
	require.True(t, v.FirstSeen, "nobody has connected this app yet")
	require.Zero(t, v.ExistingConnections)
	exp, err := time.Parse(time.RFC3339Nano, v.ExpiresAt)
	require.NoError(t, err)
	require.WithinDuration(t, time.Now().Add(connection.RequestTTL), exp, time.Minute)
	me, err := h.userSvc.GetByID(context.Background(), h.userID)
	require.NoError(t, err)
	require.Equal(t, me.DisplayName, v.You.DisplayName)
	require.Equal(t, me.Email, v.You.Email)
	require.Equal(t, "user", v.You.Role)
	require.Equal(t, h.adminSvc.SiteName(context.Background()), v.SiteName)

	// Asking again changes nothing: reading is not approving.
	again := h.browserCall(t, connectRequestPath, map[string]any{"handle": handle}, h.session(t, asReporter), binding)
	require.Equal(t, http.StatusOK, again.Code)
}

func TestConsent_FirstSeenAndExistingConnections(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	app := h.newApp(t, "Claude", "https://app.example/cb")
	h.seedGrant(t, app, h.userID, user.RoleUser)
	h.seedGrant(t, app, h.userID, user.RoleUser)
	h.seedGrant(t, app, h.staffID, user.RoleStaff)

	handle, binding := h.startRequest(t, app)
	v := decodeBody[consentView](t, h.browserCall(t, connectRequestPath, map[string]any{"handle": handle}, h.session(t, asReporter), binding))
	require.False(t, v.FirstSeen, "approved connections make the app known here")
	require.Equal(t, 2, v.ExistingConnections, "the person's own, not the staff member's")
	v = decodeBody[consentView](t, h.browserCall(t, connectRequestPath, map[string]any{"handle": handle}, h.session(t, asAdmin), binding))
	require.Zero(t, v.ExistingConnections)
}

// The registrable domain is what the page bolds, and it needs the public
// suffix list with its private entries: a tenant of a shared host is the
// tenant, not the service.
func TestConsent_RegistrableDomainUsesPrivateSuffixes(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)

	for _, tc := range []struct{ uri, host, domain string }{
		{"https://evil.github.io/cb", "evil.github.io", "evil.github.io"},
		{"https://claude.ai.evil.com/cb", "claude.ai.evil.com", "evil.com"},
		{"https://www.example.co.uk/cb", "www.example.co.uk", "example.co.uk"},
		{"https://app.example/cb", "app.example", "app.example"},
		{"https://APP.Example:8443/cb", "app.example", "app.example"},
		{"https://xn--bcher-kva.example/cb", "xn--bcher-kva.example", "xn--bcher-kva.example"},
		{"https://203.0.113.9/cb", "203.0.113.9", ""},
		{"https://localhost.evil.test/cb", "localhost.evil.test", "evil.test"},
	} {
		t.Run(tc.uri, func(t *testing.T) {
			app := h.newApp(t, "App", tc.uri)
			handle, binding := h.startRequest(t, app)
			v := decodeBody[consentView](t, h.browserCall(t, connectRequestPath, map[string]any{"handle": handle}, h.session(t, asReporter), binding))
			require.Equal(t, tc.host, v.Redirect.Host)
			require.Equal(t, tc.domain, v.Redirect.RegistrableDomain)
			require.Equal(t, "web", v.Redirect.Kind)
		})
	}
}

// For an app on this computer the shown address carries the port it presented,
// and the host and kind are derived from it: the page opens "Details" when they
// disagree with the address.
func TestConsent_LoopbackShowsThePresentedPort(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)

	for _, tc := range []struct{ registered, presented, host string }{
		{"http://127.0.0.1:5000/cb", "http://127.0.0.1:6123/cb", "127.0.0.1"},
		{"http://localhost:5000/cb", "http://localhost:7777/cb", "localhost"},
		{"http://[::1]:5000/cb", "http://[::1]:8123/cb", "[::1]"},
	} {
		t.Run(tc.presented, func(t *testing.T) {
			app := h.newApp(t, "Local", tc.registered)
			handle, binding := h.startRequest(t, app, "redirect_uri", tc.presented)
			session := h.session(t, asReporter)
			v := decodeBody[consentView](t, h.browserCall(t, connectRequestPath, map[string]any{"handle": handle}, session, binding))
			require.Equal(t, tc.presented, v.Redirect.URI)
			require.Equal(t, "loopback", v.Redirect.Kind)
			require.Equal(t, tc.host, v.Redirect.Host)
			require.Empty(t, v.Redirect.RegistrableDomain)

			to := redirectOf(t, h.browserCall(t, connectApprovePath, approveBody(handle, user.RoleUser, "tickets:read"), session, binding))
			shown, _ := url.Parse(v.Redirect.URI)
			require.Equal(t, shown.Scheme+"://"+shown.Host, to.Scheme+"://"+to.Host, "the browser is sent to the origin it was shown")
		})
	}
}

func TestConsent_ApproveRedirectsToTheShownOrigin(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	app := h.newApp(t, "Claude", "https://app.example:8443/cb?x=1")
	handle, binding := h.startRequest(t, app, "state", "keep me & this")
	session := h.session(t, asReporter)
	v := decodeBody[consentView](t, h.browserCall(t, connectRequestPath, map[string]any{"handle": handle}, session, binding))

	to := redirectOf(t, h.browserCall(t, connectApprovePath, approveBody(handle, user.RoleUser), session, binding))
	shown, err := url.Parse(v.Redirect.URI)
	require.NoError(t, err)
	require.Equal(t, shown.Scheme, to.Scheme)
	require.Equal(t, shown.Host, to.Host)
	require.Equal(t, "/cb", to.Path)
	q := to.Query()
	require.Equal(t, "1", q.Get("x"), "the registered query is kept")
	require.Len(t, q.Get("code"), 43)
	require.Equal(t, "keep me & this", q.Get("state"))
	require.Equal(t, "http://localhost:8080", q.Get("iss"))
	require.Equal(t, 1, h.grantCount(t, h.userID))
}

// E13 reversed: an app's error is never redirected by the help desk; the page
// is given the link and the person clicks it. It needs no sign-in, only the
// browser the request came from, and reading it dismisses nothing.
func TestConsent_ErrorRequestShowsReturnLinkWithoutSession(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	app := h.newApp(t, "Claude", "https://app.example/cb")
	handle, binding := h.startRequest(t, app, "response_type", "token", "state", "keep-me")

	for _, session := range []string{"", h.session(t, asReporter)} {
		rr := h.browserCall(t, connectRequestPath, map[string]any{"handle": handle}, session, binding)
		require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
		got := decodeBody[map[string]any](t, rr)
		require.Equal(t, "unsupported_response_type", got["error"])
		require.Equal(t, "app.example", got["return_host"])
		require.NotContains(t, got, "client_name", "an error request is told apart by having no client_name")
		to, err := url.Parse(got["return_to"].(string))
		require.NoError(t, err)
		require.Equal(t, "https://app.example/cb", to.Scheme+"://"+to.Host+to.Path)
		require.Equal(t, "unsupported_response_type", to.Query().Get("error"))
		require.Equal(t, "keep-me", to.Query().Get("state"))
		require.Equal(t, "http://localhost:8080", to.Query().Get("iss"))
	}

	// A browser that does not hold the binding is not shown the link: one with no
	// cookie is another browser, one with a different cookie had it replaced.
	requireRefusal(t, h.browserCall(t, connectRequestPath, map[string]any{"handle": handle}, "", "someone-elses-binding"), http.StatusForbidden, "request_replaced")
	requireRefusal(t, h.browserCall(t, connectRequestPath, map[string]any{"handle": handle}, "", ""), http.StatusForbidden, "request_other_browser")

	// An error request is never approved, and denying it is not how it ends:
	// deny would answer access_denied, which is not the app's error, so it
	// refuses it as it refuses a request it does not know, and leaves it be.
	requireRefusal(t, h.browserCall(t, connectApprovePath, approveBody(handle, user.RoleUser), h.session(t, asReporter), binding), http.StatusNotFound, "request_not_found")
	requireRefusal(t, h.browserCall(t, connectDenyPath, map[string]any{"handle": handle}, "", binding), http.StatusNotFound, "request_not_found")
	rr := h.browserCall(t, connectRequestPath, map[string]any{"handle": handle}, "", binding)
	require.Equal(t, http.StatusOK, rr.Code, "the error request is still there to be read: %s", rr.Body.String())
}

func TestConsent_PendingNeedsASession(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	app := h.newApp(t, "Claude", "https://app.example/cb")
	handle, binding := h.startRequest(t, app)

	rr := h.browserCall(t, connectRequestPath, map[string]any{"handle": handle}, "", binding)
	requireRefusal(t, rr, http.StatusUnauthorized, "unauthorized")
	require.NotContains(t, rr.Body.String(), "Claude", "nothing of the request is told to a caller with no session")
	require.NotContains(t, rr.Body.String(), "app.example")

	requireRefusal(t, h.browserCall(t, connectApprovePath, approveBody(handle, user.RoleUser), "", binding), http.StatusUnauthorized, "unauthorized")
}

func TestConsent_OtherBrowserRefused(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	app := h.newApp(t, "Claude", "https://app.example/cb")
	handle, binding := h.startRequest(t, app)
	session := h.session(t, asReporter)

	for name, path := range map[string]string{"request": connectRequestPath, "approve": connectApprovePath, "deny": connectDenyPath} {
		t.Run(name+" with no cookie", func(t *testing.T) {
			body := map[string]any{"handle": handle}
			if name == "approve" {
				body = approveBody(handle, user.RoleUser)
			}
			requireRefusal(t, h.browserCall(t, path, body, session, ""), http.StatusForbidden, "request_other_browser")
		})
	}
	require.Zero(t, h.grantCount(t, h.userID))

	// The request is untouched by all of that.
	rr := h.browserCall(t, connectApprovePath, approveBody(handle, user.RoleUser), session, binding)
	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
}

// A second authorize in the same browser replaces the cookie, so the first
// request can no longer be approved there, and the person is told that, not
// that they are in another browser.
func TestConsent_RequestReplacedInThisBrowser(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	app := h.newApp(t, "Claude", "https://app.example/cb")
	oldHandle, _ := h.startRequest(t, app)
	newHandle, newBinding := h.startRequest(t, app)
	session := h.session(t, asReporter)

	for name, path := range map[string]string{"request": connectRequestPath, "approve": connectApprovePath, "deny": connectDenyPath} {
		t.Run(name, func(t *testing.T) {
			body := map[string]any{"handle": oldHandle}
			if name == "approve" {
				body = approveBody(oldHandle, user.RoleUser)
			}
			requireRefusal(t, h.browserCall(t, path, body, session, newBinding), http.StatusForbidden, "request_replaced")
		})
	}
	redirectOf(t, h.browserCall(t, connectApprovePath, approveBody(newHandle, user.RoleUser), session, newBinding))
}

func TestConsent_UnknownHandleNotFound(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	session := h.session(t, asReporter)

	for _, handle := range []string{"not-a-handle", strings.Repeat("x", 500)} {
		requireRefusal(t, h.browserCall(t, connectRequestPath, map[string]any{"handle": handle}, session, "b"), http.StatusNotFound, "request_not_found")
		requireRefusal(t, h.browserCall(t, connectApprovePath, approveBody(handle, user.RoleUser), session, "b"), http.StatusNotFound, "request_not_found")
		requireRefusal(t, h.browserCall(t, connectDenyPath, map[string]any{"handle": handle}, "", "b"), http.StatusNotFound, "request_not_found")
	}
	// No handle at all is a mistake of the caller, not a request that is gone.
	for _, path := range []string{connectRequestPath, connectApprovePath, connectDenyPath} {
		requireRefusal(t, h.browserCall(t, path, map[string]any{"handle": ""}, session, "b"), http.StatusBadRequest, "bad_request")
		requireRefusal(t, h.browserCall(t, path, map[string]any{}, session, "b"), http.StatusBadRequest, "bad_request")
	}
}

// Approving needs a proof from the last 15 minutes. A stale session is told to
// prove itself (the dialog does, and sends the same call again), and the request
// is still there afterwards.
func TestConsent_StaleProofAsks(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	app := h.newApp(t, "Claude", "https://app.example/cb")
	handle, binding := h.startRequest(t, app)

	stale, _ := h.staleSessionFor(t, auth.SessionData{UserID: h.userID, Role: user.RoleUser, MFAPassed: true})
	rr := h.browserCall(t, connectApprovePath, approveBody(handle, user.RoleUser), cookieHeader(stale.jar), binding)
	requireRefusal(t, rr, http.StatusForbidden, "reauth_required")
	require.Zero(t, h.grantCount(t, h.userID))

	// Reading the request and cancelling it ask for no proof: neither makes a credential.
	require.Equal(t, http.StatusOK, h.browserCall(t, connectRequestPath, map[string]any{"handle": handle}, cookieHeader(stale.jar), binding).Code)

	redirectOf(t, h.browserCall(t, connectApprovePath, approveBody(handle, user.RoleUser), h.session(t, asReporter), binding))
	require.Equal(t, 1, h.grantCount(t, h.userID))
}

func cookieHeader(jar []*http.Cookie) string {
	parts := make([]string, len(jar))
	for i, c := range jar {
		parts[i] = c.Name + "=" + c.Value
	}
	return strings.Join(parts, "; ")
}

func TestConsent_RoleChangedRefused(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	app := h.newApp(t, "Claude", "https://app.example/cb")
	handle, binding := h.startRequest(t, app)
	session := h.session(t, asReporter)

	// The page showed the wording for one role and sends it back.
	requireRefusal(t, h.browserCall(t, connectApprovePath, approveBody(handle, user.RoleStaff), session, binding), http.StatusBadRequest, "role_changed")
	// A role the help desk does not have is not a role that changed.
	requireRefusal(t, h.browserCall(t, connectApprovePath, approveBody(handle, user.Role("root")), session, binding), http.StatusBadRequest, "bad_request")

	// The person's role changed while the page was open.
	_, err := h.tx.Exec(`UPDATE users SET role = 'staff' WHERE id = $1`, h.userID)
	require.NoError(t, err)
	requireRefusal(t, h.browserCall(t, connectApprovePath, approveBody(handle, user.RoleUser), session, binding), http.StatusBadRequest, "role_changed")
	require.Zero(t, h.grantCount(t, h.userID))
	// Reading again shows the new role, and approving that works.
	v := decodeBody[consentView](t, h.browserCall(t, connectRequestPath, map[string]any{"handle": handle}, session, binding))
	require.Equal(t, "staff", v.You.Role)
	redirectOf(t, h.browserCall(t, connectApprovePath, approveBody(handle, user.RoleStaff, "tickets:read"), session, binding))
}

func TestConsent_TwentyFirstRefused(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	app := h.newApp(t, "Claude", "https://app.example/cb")
	for range connection.MaxGrantsPerUser {
		h.seedGrant(t, app, h.userID, user.RoleUser)
	}
	handle, binding := h.startRequest(t, app)
	session := h.session(t, asReporter)

	requireRefusal(t, h.browserCall(t, connectApprovePath, approveBody(handle, user.RoleUser), session, binding), http.StatusBadRequest, "too_many_connections")
	require.Equal(t, connection.MaxGrantsPerUser, h.grantCount(t, h.userID))

	// "Disconnect an app on your Account page first": the request waits for it.
	body := approveBody(handle, user.RoleUser)
	body["disconnect_older"] = true
	redirectOf(t, h.browserCall(t, connectApprovePath, body, session, binding))
	require.Equal(t, 1, h.grantCount(t, h.userID), "the replaced ones went and the new one came")
}

func TestConsent_TwoConnectionsSameApp(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	app := h.newApp(t, "Claude", "https://app.example/cb")
	session := h.session(t, asReporter)

	for range 2 {
		handle, binding := h.startRequest(t, app)
		redirectOf(t, h.browserCall(t, connectApprovePath, approveBody(handle, user.RoleUser), session, binding))
	}
	require.Equal(t, 2, h.grantCount(t, h.userID), "two devices, one app: both stay")
}

func TestConsent_DisconnectOlder(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	app := h.newApp(t, "Claude", "https://app.example/cb")
	other := h.newApp(t, "Other", "https://other.example/cb")
	h.seedGrant(t, app, h.userID, user.RoleUser)
	h.seedGrant(t, app, h.userID, user.RoleUser)
	h.seedGrant(t, other, h.userID, user.RoleUser)
	h.seedGrant(t, app, h.staffID, user.RoleStaff)
	session := h.session(t, asReporter)

	// Unticked: nothing goes.
	handle, binding := h.startRequest(t, app)
	redirectOf(t, h.browserCall(t, connectApprovePath, approveBody(handle, user.RoleUser), session, binding))
	require.Equal(t, 4, h.grantCount(t, h.userID))

	// Ticked: the person's older connections to this app go, nobody else's and no other app's.
	handle, binding = h.startRequest(t, app)
	body := approveBody(handle, user.RoleUser)
	body["disconnect_older"] = true
	redirectOf(t, h.browserCall(t, connectApprovePath, body, session, binding))
	require.Equal(t, 2, h.grantCount(t, h.userID), "the other app's and the new one")
	require.Equal(t, 1, h.grantCount(t, h.staffID))

	var n int
	require.NoError(t, h.tx.QueryRow(`SELECT count(*) FROM audit_log WHERE action = 'connection_revoked' AND before->>'connection_reason' = 'replaced' AND actor_id = $1`, h.userID).Scan(&n))
	require.Equal(t, 3, n, "each replaced connection is audited as replaced, by the person")
}

func TestConsent_ScopesSubsetOnly(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	session := h.session(t, asReporter)
	readOnly := h.newApp(t, "Reader", "https://read.example/cb")
	both := h.newApp(t, "Writer", "https://write.example/cb")

	handle, binding := h.startRequest(t, readOnly, "scope", "tickets:read")
	v := decodeBody[consentView](t, h.browserCall(t, connectRequestPath, map[string]any{"handle": handle}, session, binding))
	require.Equal(t, []string{"tickets:read"}, v.ScopesRequested)
	requireRefusal(t, h.browserCall(t, connectApprovePath, approveBody(handle, user.RoleUser, "tickets:read", "tickets:write"), session, binding), http.StatusBadRequest, "invalid_scope")
	requireRefusal(t, h.browserCall(t, connectApprovePath, approveBody(handle, user.RoleUser, "tickets:write"), session, binding), http.StatusBadRequest, "invalid_scope")
	requireRefusal(t, h.browserCall(t, connectApprovePath, map[string]any{"handle": handle, "scopes": []string{}, "role": "user"}, session, binding), http.StatusBadRequest, "invalid_scope")
	requireRefusal(t, h.browserCall(t, connectApprovePath, approveBody(handle, user.RoleUser, "tickets:read", "settings:write"), session, binding), http.StatusBadRequest, "invalid_scope")
	require.Zero(t, h.grantCount(t, h.userID))
	redirectOf(t, h.browserCall(t, connectApprovePath, approveBody(handle, user.RoleUser, "tickets:read"), session, binding))

	// Write implies read.
	handle, binding = h.startRequest(t, both)
	redirectOf(t, h.browserCall(t, connectApprovePath, approveBody(handle, user.RoleUser, "tickets:write"), session, binding))
	grants, err := h.connections.ListForUser(context.Background(), h.userID)
	require.NoError(t, err)
	require.Len(t, grants, 2)
	for _, g := range grants {
		if *g.Client.Name == "Writer" {
			require.Equal(t, connection.Grantable(), g.Scopes)
		} else {
			require.Equal(t, []string{"tickets:read"}, g.Scopes)
		}
	}
}

// What the page ticks to begin with is its own decision from the role (the
// server sends no default of its own); the field the server sends says the same
// thing, so a client reading it is not misled: staff and administrators start on
// read only, whatever the app asked for.
func TestConsent_StaffDefaultReadOnly(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	app := h.newApp(t, "Claude", "https://app.example/cb")
	readOnly := h.newApp(t, "Reader", "https://read.example/cb")

	for _, tc := range []struct {
		name    string
		who     who
		role    string
		app     connection.Client
		scope   string
		want    []string
		offered []string
	}{
		{"requester takes what was asked", asReporter, "user", app, "", connection.Grantable(), connection.Grantable()},
		{"requester, read asked", asReporter, "user", readOnly, "tickets:read", []string{"tickets:read"}, []string{"tickets:read"}},
		{"staff starts on read only", asStaff, "staff", app, "", []string{"tickets:read"}, connection.Grantable()},
		{"admin starts on read only", asAdmin, "admin", app, "", []string{"tickets:read"}, connection.Grantable()},
		{"staff, read asked", asStaff, "staff", readOnly, "tickets:read", []string{"tickets:read"}, []string{"tickets:read"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var kv []string
			if tc.scope != "" {
				kv = []string{"scope", tc.scope}
			}
			handle, binding := h.startRequest(t, tc.app, kv...)
			v := decodeBody[consentView](t, h.browserCall(t, connectRequestPath, map[string]any{"handle": handle}, h.session(t, tc.who), binding))
			require.Equal(t, tc.role, v.You.Role)
			require.Equal(t, tc.want, v.DefaultScopes)
			require.Equal(t, tc.offered, v.ScopesRequested, "what the app asked for decides whether write is offered")
		})
	}
}

func TestConsent_DenyRedirectsAccessDenied(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	app := h.newApp(t, "Claude", "https://app.example/cb")
	handle, binding := h.startRequest(t, app, "state", "st-deny")

	rr := h.browserCall(t, connectDenyPath, map[string]any{"handle": handle}, h.session(t, asReporter), binding)
	to := redirectOf(t, rr)
	require.Equal(t, "https://app.example/cb", to.Scheme+"://"+to.Host+to.Path)
	require.Equal(t, "access_denied", to.Query().Get("error"))
	require.Equal(t, "st-deny", to.Query().Get("state"))
	require.Equal(t, "http://localhost:8080", to.Query().Get("iss"))

	// It ended the request: it cannot be denied again or approved.
	requireRefusal(t, h.browserCall(t, connectDenyPath, map[string]any{"handle": handle}, "", binding), http.StatusNotFound, "request_not_found")
	requireRefusal(t, h.browserCall(t, connectApprovePath, approveBody(handle, user.RoleUser), h.session(t, asReporter), binding), http.StatusNotFound, "request_not_found")
	require.Zero(t, h.grantCount(t, h.userID))
}

// Cancelling needs no sign-in: the app learns access_denied and nothing else.
func TestConsent_DenyWithoutSession(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	app := h.newApp(t, "Claude", "https://app.example/cb")
	handle, binding := h.startRequest(t, app)

	to := redirectOf(t, h.browserCall(t, connectDenyPath, map[string]any{"handle": handle}, "", binding))
	require.Equal(t, "access_denied", to.Query().Get("error"))
}

// Every address the browser is sent to names the issuer (RFC 9207): the code, the
// refusal and the app's own error alike.
func TestConsent_IssOnEveryResponse(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	app := h.newApp(t, "Claude", "https://app.example/cb")
	session := h.session(t, asReporter)
	const iss = "http://localhost:8080"

	handle, binding := h.startRequest(t, app)
	require.Equal(t, iss, redirectOf(t, h.browserCall(t, connectApprovePath, approveBody(handle, user.RoleUser), session, binding)).Query().Get("iss"))
	handle, binding = h.startRequest(t, app)
	require.Equal(t, iss, redirectOf(t, h.browserCall(t, connectDenyPath, map[string]any{"handle": handle}, session, binding)).Query().Get("iss"))
	handle, binding = h.startRequest(t, app, "scope", "settings:write")
	got := decodeBody[map[string]any](t, h.browserCall(t, connectRequestPath, map[string]any{"handle": handle}, session, binding))
	to, err := url.Parse(got["return_to"].(string))
	require.NoError(t, err)
	require.Equal(t, iss, to.Query().Get("iss"))
	require.Equal(t, "invalid_scope", to.Query().Get("error"))
}

// A key or an OAuth client is not the person at the browser: every one of the
// three routes refuses it, with the answer a session route gives.
func TestConsent_MachineCredentialRefused(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	app := h.newApp(t, "Claude", "https://app.example/cb")
	handle, binding := h.startRequest(t, app)
	client := h.newOverScopedServiceClient(t, "assistant", allScopes()...)

	for name, credential := range map[string]string{
		"an API key":         "ApiKey " + h.apiKey,
		"an administrator's": "ApiKey " + h.adminKey,
		"an OAuth client":    "Bearer " + client.Token,
	} {
		t.Run(name, func(t *testing.T) {
			for path, body := range map[string]any{
				connectRequestPath: map[string]any{"handle": handle},
				connectDenyPath:    map[string]any{"handle": handle},
				connectApprovePath: approveBody(handle, user.RoleUser),
			} {
				rr := h.browserCall(t, path, body, "", binding, "Authorization", credential)
				requireRefusal(t, rr, http.StatusForbidden, "session_required")
			}
		})
	}
	// None of it touched the request.
	redirectOf(t, h.browserCall(t, connectApprovePath, approveBody(handle, user.RoleUser), h.session(t, asReporter), binding))
}

// A session that has not finished signing in is let see nothing of a request.
func TestConsent_HalfSignedInRefused(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	app := h.newApp(t, "Claude", "https://app.example/cb")
	handle, binding := h.startRequest(t, app)

	for name, sd := range map[string]auth.SessionData{
		"owes the second factor": {UserID: h.userID, Role: user.RoleUser, MFAPassed: false, PendingUntil: time.Now().Add(time.Hour)},
		"owes a password change": {UserID: h.userID, Role: user.RoleUser, MFAPassed: true, MustChangePassword: true},
	} {
		t.Run(name, func(t *testing.T) {
			cookie := h.sessionCookieFor(t, sd)
			rr := h.browserCall(t, connectRequestPath, map[string]any{"handle": handle}, cookie, binding)
			require.Equal(t, http.StatusForbidden, rr.Code, rr.Body.String())
			require.Contains(t, []string{"mfa_required", "password_change_required"}, errCode(t, rr.Body.Bytes()))
			require.NotContains(t, rr.Body.String(), "Claude")
			rr = h.browserCall(t, connectApprovePath, approveBody(handle, user.RoleUser), cookie, binding)
			require.Equal(t, http.StatusForbidden, rr.Code, rr.Body.String())
			require.Zero(t, h.grantCount(t, h.userID))
		})
	}
}

// The switch is off, or the allow-list cannot be read: nothing of the request is
// told to anybody, whatever the caller holds.
func TestConsent_UnavailableWhenOffOrUnreadable(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	app := h.newApp(t, "Claude", "https://app.example/cb")
	// A request stored before an administrator switched connections off.
	connectionsOn(t, h)
	handle, binding := h.startRequest(t, app)
	session := h.session(t, asReporter)
	body := map[string]any{"handle": handle}

	check := func(t *testing.T) {
		t.Helper()
		for path, b := range map[string]any{connectRequestPath: body, connectDenyPath: body, connectApprovePath: approveBody(handle, user.RoleUser)} {
			requireRefusal(t, h.browserCall(t, path, b, session, binding), http.StatusNotFound, "unavailable")
		}
	}
	t.Run("switched off", func(t *testing.T) {
		require.NoError(t, h.adminSvc.SetBool(context.Background(), admin.KeyMCPConnectionsEnabled, false))
		check(t)
	})
	t.Run("MCP off", func(t *testing.T) {
		connectionsOn(t, h)
		require.NoError(t, h.adminSvc.SetBool(context.Background(), admin.KeyMCPEnabled, false))
		check(t)
		require.NoError(t, h.adminSvc.SetBool(context.Background(), admin.KeyMCPEnabled, true))
	})
	t.Run("the allow-list cannot be read", func(t *testing.T) {
		connectionsOn(t, h)
		_, err := h.tx.Exec(`INSERT INTO settings (key, value) VALUES ($1, '"not a list"') ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value`, admin.KeyMCPConnectionRedirectHosts)
		require.NoError(t, err)
		check(t)
	})
	t.Run("the request survived all of it", func(t *testing.T) {
		_, err := h.tx.Exec(`DELETE FROM settings WHERE key = $1`, admin.KeyMCPConnectionRedirectHosts)
		require.NoError(t, err)
		connectionsOn(t, h)
		redirectOf(t, h.browserCall(t, connectApprovePath, approveBody(handle, user.RoleUser), session, binding))
	})
}

// The allow-list is read again when the person allows: an app an administrator
// has since shut out does not get its code.
func TestConsent_AllowListReadAgainAtApproval(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	app := h.newApp(t, "Claude", "https://app.example/cb")
	handle, binding := h.startRequest(t, app)
	session := h.session(t, asReporter)

	_, err := h.tx.Exec(`INSERT INTO settings (key, value) VALUES ($1, '["other.example"]') ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value`, admin.KeyMCPConnectionRedirectHosts)
	require.NoError(t, err)
	requireRefusal(t, h.browserCall(t, connectApprovePath, approveBody(handle, user.RoleUser), session, binding), http.StatusForbidden, "redirect_not_allowed")
	require.Zero(t, h.grantCount(t, h.userID))
}

// A request made before an administrator narrowed the allow-list sends no click
// to the address the list now refuses: not the error request's return link and
// not a cancel. Each answers 403 redirect_not_allowed, with no address in it.
func TestConsent_AllowListReadAgainAtDenyAndAtTheReturnLink(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	app := h.newApp(t, "Claude", "https://app.example/cb")
	pending, pendingBinding := h.startRequest(t, app)
	failed, failedBinding := h.startRequest(t, app, "response_type", "token")

	_, err := h.tx.Exec(`INSERT INTO settings (key, value) VALUES ($1, '["other.example"]') ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value`, admin.KeyMCPConnectionRedirectHosts)
	require.NoError(t, err)

	rr := h.browserCall(t, connectRequestPath, map[string]any{"handle": failed}, "", failedBinding)
	requireRefusal(t, rr, http.StatusForbidden, "redirect_not_allowed")
	require.NotContains(t, rr.Body.String(), "app.example")
	rr = h.browserCall(t, connectDenyPath, map[string]any{"handle": pending}, "", pendingBinding)
	requireRefusal(t, rr, http.StatusForbidden, "redirect_not_allowed")
	require.NotContains(t, rr.Body.String(), "app.example")
}

// The binding cookie has done its work once the person has answered: both
// answers expire it (the same name, Path and Secure, Max-Age=0).
func TestConsent_AnswersExpireTheBindingCookie(t *testing.T) {
	for name, base := range map[string]struct {
		baseURL, cookie string
		secure          bool
	}{
		"loopback http": {"http://localhost:8080", "ghd_connect", false},
		"https":         {"https://help.example.com", "__Host-ghd_connect", true},
	} {
		t.Run(name, func(t *testing.T) {
			h, cleanup := harnessWithBaseURL(t, base.baseURL)
			defer cleanup()
			connectionsOn(t, h)
			app := h.newApp(t, "Claude", "https://app.example/cb")
			session := h.session(t, asReporter)

			for _, path := range []string{connectApprovePath, connectDenyPath} {
				handle, binding := h.startRequest(t, app)
				body := map[string]any{"handle": handle}
				if path == connectApprovePath {
					body = approveBody(handle, user.RoleUser)
				}
				require.Equal(t, base.cookie, h.bindingName())
				rr := h.browserCall(t, path, body, session, binding)
				require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
				var set *http.Cookie
				for _, c := range rr.Result().Cookies() {
					if c.Name == base.cookie {
						set = c
					}
				}
				require.NotNil(t, set, "%s sets the binding cookie to expire", path)
				require.Equal(t, -1, set.MaxAge, "Max-Age=0 is MaxAge -1 in net/http")
				require.Contains(t, rr.Header().Get("Set-Cookie"), "Max-Age=0")
				require.Equal(t, "/", set.Path)
				require.Equal(t, base.secure, set.Secure)
				require.True(t, set.HttpOnly)
				require.Empty(t, set.Value)
			}
		})
	}
}

// The handle and the binding are secrets of the browser: with debug logging on
// they reach no log line from the three routes, the body's handle least of all.
func TestConsent_NeverLogsAHandleOrABindingValue(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	app := h.newApp(t, "Claude", "https://app.example/cb")
	logs := captureLogs(t)
	session := h.session(t, asReporter)

	first, firstBinding := h.startRequest(t, app, "state", "secret-state-value")
	h.browserCall(t, connectRequestPath, map[string]any{"handle": first}, session, firstBinding)
	approved := h.browserCall(t, connectApprovePath, approveBody(first, user.RoleUser), session, firstBinding)
	code := redirectOf(t, approved).Query().Get("code")
	second, secondBinding := h.startRequest(t, app)
	h.browserCall(t, connectRequestPath, map[string]any{"handle": second}, session, "wrong-binding-value")
	h.browserCall(t, connectDenyPath, map[string]any{"handle": second}, "", secondBinding)

	for _, s := range []string{first, firstBinding, second, secondBinding, "wrong-binding-value", code, "secret-state-value"} {
		require.NotContains(t, logs.String(), s)
	}
	require.Contains(t, logs.String(), connectApprovePath, "the request itself is still logged")
}

// The consent handle is never in an API path: it would land in the request log.
// The pending answer always carries client_name, empty for an app that gave no
// name: it is how the page tells a pending answer from an error request's.
func TestConsent_AnAppWithNoNameStillSendsClientName(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	app, _, err := h.connections.Register(context.Background(), connection.RegistrationInput{RedirectURIs: []string{"https://app.example/cb"}})
	require.NoError(t, err)
	handle, binding := h.startRequest(t, app)

	rr := h.browserCall(t, connectRequestPath, map[string]any{"handle": handle}, h.session(t, asReporter), binding)
	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
	got := decodeBody[map[string]any](t, rr)
	name, present := got["client_name"]
	require.True(t, present, "client_name is always sent for a pending request")
	require.Equal(t, "", name)
	require.NotContains(t, got, "error")
}

func TestConsent_HandleNeverInAPath(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	var seen []string
	require.NoError(t, chi.Walk(h.srv.RouterForTest(), func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		// No route anywhere takes a handle in its path: a forgotten /{handle}
		// elsewhere would log it too.
		require.NotContains(t, route, "{handle}", "%s %s", method, route)
		if strings.HasPrefix(route, "/api/v1/connect/") {
			seen = append(seen, method+" "+route)
			require.NotContains(t, route, "{", "%s %s: the consent routes take no path parameter at all", method, route)
			require.NotContains(t, strings.ToLower(route), "handle")
		}
		return nil
	}))
	require.ElementsMatch(t, []string{
		"POST /api/v1/connect/approve", "POST /api/v1/connect/deny", "POST /api/v1/connect/request",
	}, seen)
}

// failingAudit is an audit store whose writes fail, as one that lost its database would.
type failingAudit struct{ audit.Store }

func (failingAudit) Create(context.Context, audit.Entry) error { return errors.New("audit store down") }

// failingAuditAtomic runs the service's changes in the real transaction with an
// audit store that cannot write: the seam connectionstore's own tests use.
type failingAuditAtomic struct{ connection.Atomic }

func (a failingAuditAtomic) InTx(ctx context.Context, fn func(connection.Store, audit.Store) error) error {
	return a.Atomic.InTx(ctx, func(st connection.Store, au audit.Store) error { return fn(st, failingAudit{au}) })
}

// An audit entry committed apart from the change it describes is not an audit
// trail: when the entry cannot be written the approval is not made, the person
// is told it failed, and the request is still there to try again.
func TestConsent_AuditRolledBackWithTheChange(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	app := h.newApp(t, "Claude", "https://app.example/cb")
	handle, binding := h.startRequest(t, app)
	session := h.session(t, asReporter)

	real := h.connections
	h.srv.SetConnectionsForTest(connection.NewService(connectionstore.New(h.q), failingAuditAtomic{h.connAtomic},
		connection.Config{Issuer: real.Issuer()}, time.Now))
	rr := h.browserCall(t, connectApprovePath, approveBody(handle, user.RoleUser), session, binding)
	requireRefusal(t, rr, http.StatusInternalServerError, "internal_error")
	require.NotContains(t, rr.Body.String(), "audit store down", "the cause is for the log, not the caller")
	require.Zero(t, h.grantCount(t, h.userID), "no connection without its entry")
	got, err := real.Client(context.Background(), app.ClientID)
	require.NoError(t, err)
	require.Nil(t, got.LastUsedAt, "the app was not marked used either")

	h.srv.SetConnectionsForTest(real)
	redirectOf(t, h.browserCall(t, connectApprovePath, approveBody(handle, user.RoleUser), session, binding))
	require.Equal(t, 1, h.grantCount(t, h.userID))
}
