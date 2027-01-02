package server_test

import (
	"context"
	"encoding/json"
	"net/http"
	"sort"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// The route rulings of the 1.3.0 hardening (WP-R), end to end through the real
// router. route_policy_test.go proves the table and the router agree; these
// prove what a caller is answered.

// The harness's administrator key, which holds every scope there is: the
// strongest machine credential, so a refusal is the route's rule and not a missing scope.
func (h *harness) fullAdminKey(t *testing.T) string {
	t.Helper()
	return h.adminKey
}

// C-04, C-07, C-08, C-18 and the rulings that went with them: a key or OAuth
// client with every scope is refused 403 session_required on each of these.
func TestRoutes_SessionOnlyRefuseAKeyHoldingEveryScope(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	key := h.fullAdminKey(t)
	ticket := createTicketID(t, h, "reputation")
	hook := h.seedHookWithURL(t, publicHookURL, nil)

	cases := []struct{ method, path string }{
		{http.MethodPatch, "/api/v1/admin/settings"},
		{http.MethodPost, "/api/v1/admin/settings/logo"},
		{http.MethodDelete, "/api/v1/admin/settings/logo"},
		{http.MethodPost, "/api/v1/admin/settings/icon"},
		{http.MethodPatch, "/api/v1/admin/settings/icon"},
		{http.MethodDelete, "/api/v1/admin/settings/icon"},
		{http.MethodPost, "/api/v1/admin/statuses"},
		{http.MethodPatch, "/api/v1/admin/statuses/" + uuid.NewString()},
		{http.MethodDelete, "/api/v1/admin/statuses/" + uuid.NewString()},
		{http.MethodPost, "/api/v1/admin/plugins"},
		{http.MethodGet, "/api/v1/admin/users/" + h.staffID.String() + "/passkeys"},
		{http.MethodDelete, "/api/v1/admin/oauth-clients/" + uuid.NewString()},
		{http.MethodPost, "/api/v1/tickets/" + ticket.String() + "/attachments/" + uuid.NewString() + "/reputation"},
		{http.MethodPost, hooksPath},
		{http.MethodPatch, hooksPath + "/" + hook.String()},
		{http.MethodPost, hooksPath + "/" + hook.String() + "/reapprove"},
		{http.MethodPost, "/api/v1/me/sessions/revoke"},
		{http.MethodPost, "/api/v1/me/sessions/end-unverified"},
	}
	for _, tc := range cases {
		t.Run(tc.method+" "+tc.path, func(t *testing.T) {
			res := withKey(t, h, key, tc.method, tc.path, nil)
			b := readAll(t, res)
			require.Equal(t, http.StatusForbidden, res.StatusCode, "body: %s", b)
			require.Equal(t, "session_required", errCodeOf(t, b))
		})
	}
}

// What stays machine-readable: the three settings reads (the dump, the policy
// and the icon), the status list, and the OAuth client and key lists.
func TestRoutes_ReadsStayOpenToAKey(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	key := h.fullAdminKey(t)
	for _, p := range []string{
		"/api/v1/admin/settings", "/api/v1/admin/settings/policy", "/api/v1/admin/settings/icon",
		"/api/v1/admin/statuses", "/api/v1/admin/plugins", "/api/v1/admin/oauth-clients",
	} {
		res := requestWithKey(t, h, key, p)
		b := readAll(t, res)
		require.Equal(t, http.StatusOK, res.StatusCode, "%s: %s", p, b)
	}
}

// TestIconRoutes_RefuseKeys: the contract's name for the icon half of the
// above, kept apart so a failure names the surface.
func TestIconRoutes_RefuseKeys(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	// A key that holds settings:write (stored before it stopped being offered).
	key := h.mintLegacySettingsWriteKey(t)
	for _, method := range []string{http.MethodPost, http.MethodPatch, http.MethodDelete} {
		req := iconRequest(t, method, "/api/v1/admin/settings/icon", newIconUpload(nil))
		req.Header.Set("Authorization", "ApiKey "+key)
		res := h.serve(req)
		b := readAll(t, res)
		require.Equal(t, http.StatusForbidden, res.StatusCode, "%s: %s", method, b)
		require.Equal(t, "session_required", errCodeOf(t, b), method)
	}
	// And the logo: its upload writes site_logo_url, which the server keeps.
	for _, method := range []string{http.MethodPost, http.MethodDelete} {
		res := withKey(t, h, key, method, "/api/v1/admin/settings/logo", nil)
		b := readAll(t, res)
		require.Equal(t, http.StatusForbidden, res.StatusCode, "logo %s: %s", method, b)
		require.Equal(t, "session_required", errCodeOf(t, b), "logo "+method)
	}
}

func TestSettingsPolicyRoute(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	t.Run("a session reads it and the two lists are sorted", func(t *testing.T) {
		res := h.doAsAdminSession(t, http.MethodGet, "/api/v1/admin/settings/policy", nil)
		b := readAll(t, res)
		require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", b)
		var out struct {
			StepUp     []string `json:"step_up"`
			ServerKept []string `json:"server_kept"`
		}
		require.NoError(t, json.Unmarshal(b, &out))
		require.NotEmpty(t, out.StepUp)
		require.Contains(t, out.ServerKept, "site_logo_url")
		require.True(t, sort.StringsAreSorted(out.StepUp))
		require.True(t, sort.StringsAreSorted(out.ServerKept))
	})
	t.Run("a key needs settings:read", func(t *testing.T) {
		reader, _ := h.mintAdminKey(t, "settings:read")
		res := requestWithKey(t, h, reader, "/api/v1/admin/settings/policy")
		require.Equal(t, http.StatusOK, res.StatusCode)
		other, _ := h.mintAdminKey(t, "tickets:read")
		res = requestWithKey(t, h, other, "/api/v1/admin/settings/policy")
		b := readAll(t, res)
		require.Equal(t, http.StatusForbidden, res.StatusCode, "body: %s", b)
		require.Equal(t, "insufficient_scope", errCodeOf(t, b))
	})
	t.Run("staff and nobody", func(t *testing.T) {
		res := h.doSession(t, h.session(t, asStaff), http.MethodGet, "/api/v1/admin/settings/policy", nil)
		require.Equal(t, http.StatusForbidden, res.StatusCode)
		res = h.doUnauth(t, http.MethodGet, "/api/v1/admin/settings/policy", nil)
		require.Equal(t, http.StatusUnauthorized, res.StatusCode)
	})
}

// B2 / C-08: a redelivery sends a ticket's content to the hook again, so a key
// needs tickets:read as well as webhooks:write.
func TestWebhook_KeyRedeliverNeedsTicketsRead(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	hook := historyHook(t, h, true)
	id := recordDelivery(t, h, hook, time.Now().UTC(), 503, "http_status")
	path := hooksPath + "/" + hook.ID.String() + "/deliveries/" + id.String() + "/redeliver"
	before := queuedWebhookRows(t, h)

	writeOnly, _ := h.mintAdminKey(t, "webhooks:write")
	res := withKey(t, h, writeOnly, http.MethodPost, path, nil)
	b := readAll(t, res)
	require.Equal(t, http.StatusForbidden, res.StatusCode, "body: %s", b)
	require.Equal(t, "insufficient_scope", errCodeOf(t, b))
	require.Contains(t, string(b), "tickets:read", "the refusal names the scope that is missing")
	require.Equal(t, before, queuedWebhookRows(t, h), "nothing was queued")

	both, _ := h.mintAdminKey(t, "webhooks:write", "tickets:read")
	res = withKey(t, h, both, http.MethodPost, path, nil)
	b = readAll(t, res)
	require.Equal(t, http.StatusAccepted, res.StatusCode, "body: %s", b)
	require.Equal(t, before+1, queuedWebhookRows(t, h))
}

// C-02: the routes Appendix B marks "always" ask a session whose proof is stale
// for a new one before anything else happens, and ask a session saved before
// the proof existed (the upgrade) exactly once. A fresh session is not asked.
func TestRoutes_AlwaysAskForAFreshProof(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	hook := h.seedHookWithURL(t, publicHookURL, nil)
	someone := uuid.NewString()

	type route struct {
		method, path string
		body         any
		self         bool // an account's own routes: asked as staff, not as the administrator
	}
	routes := []route{
		{http.MethodPost, "/api/v1/admin/api-keys", map[string]any{"name": "k", "scopes": []string{"tickets:read"}}, false},
		{http.MethodPost, "/api/v1/admin/oauth-clients", map[string]any{"name": "c", "scopes": []string{"tickets:read"}}, false},
		{http.MethodPost, "/api/v1/admin/oauth-clients/" + someone + "/rotate-secret", nil, false},
		{http.MethodPut, "/api/v1/admin/saml", map[string]any{}, false},
		{http.MethodPut, "/api/v1/admin/oidc", map[string]any{}, false},
		{http.MethodDelete, "/api/v1/admin/saml/links?provider=x", nil, false},
		{http.MethodDelete, "/api/v1/admin/oidc/links?provider=x", nil, false},
		{http.MethodPost, "/api/v1/admin/users", map[string]any{"email": "x@test.local", "display_name": "X", "role": "user"}, false},
		{http.MethodPost, "/api/v1/admin/users/import/preview", nil, false},
		{http.MethodPost, "/api/v1/admin/users/import", map[string]any{}, false},
		{http.MethodPost, "/api/v1/admin/users/" + h.staffID.String() + "/password", map[string]any{"new_password": "a-new-password-1"}, false},
		{http.MethodDelete, "/api/v1/admin/users/" + h.staffID.String() + "/passkeys/abc", nil, false},
		{http.MethodDelete, "/api/v1/admin/users/" + h.staffID.String() + "/sso-binding", nil, false},
		{http.MethodPut, "/api/v1/admin/users/" + h.staffID.String() + "/domain-exemption", map[string]any{"exempt": true}, false},
		{http.MethodPost, hooksPath, map[string]any{"url": publicHookURL, "events": []string{"*"}}, false},
		{http.MethodPost, hooksPath + "/" + hook.String() + "/reapprove", nil, false},
		{http.MethodPut, "/api/v1/admin/email-templates/password_reset", map[string]any{"subject": "s", "body": "b"}, false},
		{http.MethodPut, "/api/v1/admin/email/smtp", map[string]any{"host": "mail.example.test", "port": 587, "from": "help@example.test", "security": "auto"}, false},
		{http.MethodDelete, "/api/v1/admin/email/smtp", nil, false},
		{http.MethodPut, "/api/v1/admin/email/sending", map[string]any{"enabled": true}, false},
		{http.MethodPost, "/api/v1/admin/email/smtp/test", map[string]any{"to": "someone@example.test"}, false},
		{http.MethodPost, "/api/v1/me/api-keys", map[string]any{"name": "k", "scopes": []string{"tickets:read"}}, true},
		{http.MethodPost, "/api/v1/me/mfa/enroll", nil, true},
		{http.MethodPost, "/api/v1/me/mfa/enroll/confirm", map[string]any{"code": "123456"}, true},
		{http.MethodPost, "/api/v1/me/passkeys/register/start", nil, true},
		{http.MethodPost, "/api/v1/me/passkeys/register/finish", nil, true},
		{http.MethodDelete, "/api/v1/me/passkeys/abc", nil, true},
	}
	sd := func(rt route) auth.SessionData {
		if rt.self {
			return auth.SessionData{UserID: h.staffID, Role: user.RoleStaff, MFAPassed: true, FactorVerified: true}
		}
		return auth.SessionData{UserID: h.adminID, Role: user.RoleAdmin, MFAPassed: true}
	}
	asks := func(res *http.Response, b []byte) bool {
		return res.StatusCode == http.StatusForbidden && errCodeOf(t, b) == "reauth_required"
	}
	for _, rt := range routes {
		t.Run(rt.method+" "+rt.path, func(t *testing.T) {
			stale, _ := h.staleSessionFor(t, sd(rt))
			res, b := stale.send(t, rt.method, rt.path, rt.body)
			require.True(t, asks(res, b), "a stale session: %d %s", res.StatusCode, b)

			legacy := &session{h: h, jar: cookiesFrom(h.legacySessionCookieFor(t, sd(rt)))}
			res, b = legacy.send(t, rt.method, rt.path, rt.body)
			require.True(t, asks(res, b), "a session saved before ProvedAt existed is asked once: %d %s", res.StatusCode, b)

			fresh := &session{h: h, jar: cookiesFrom(h.sessionCookieFor(t, sd(rt)))}
			res, b = fresh.send(t, rt.method, rt.path, rt.body)
			require.False(t, asks(res, b), "a fresh session is not asked: %d %s", res.StatusCode, b)
		})
	}
}

// The always-ask rows sit after the machine refusal: a key is told it needs a
// session, never that it needs to confirm who it is.
func TestRoutes_AlwaysAskRoutesTellAKeyItNeedsASession(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	key := h.fullAdminKey(t)
	for _, p := range []struct{ method, path string }{
		{http.MethodPost, "/api/v1/admin/api-keys"},
		{http.MethodPost, "/api/v1/admin/oauth-clients"},
		{http.MethodPost, "/api/v1/admin/users"},
		{http.MethodPut, "/api/v1/admin/saml"},
		{http.MethodPut, "/api/v1/admin/oidc"},
		{http.MethodPut, "/api/v1/admin/email-templates/password_reset"},
		{http.MethodPut, "/api/v1/admin/email/smtp"},
		{http.MethodDelete, "/api/v1/admin/email/smtp"},
		{http.MethodPut, "/api/v1/admin/email/sending"},
		{http.MethodPost, "/api/v1/admin/email/smtp/test"},
		{http.MethodPost, "/api/v1/me/api-keys"},
		{http.MethodPost, "/api/v1/me/mfa/enroll"},
	} {
		res := withKey(t, h, key, p.method, p.path, nil)
		b := readAll(t, res)
		require.Equal(t, http.StatusForbidden, res.StatusCode, "%s %s: %s", p.method, p.path, b)
		require.Equal(t, "session_required", errCodeOf(t, b), p.method+" "+p.path)
	}
}

// A requester can list and revoke the keys left to
// them (made before their role changed, or by an administrator for them) and
// cannot make one.
func TestMeAPIKeys_RequesterMayListAndRevokeButNotCreate(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	mine, err := h.authStore.ListByUser(context.Background(), h.userID)
	require.NoError(t, err)
	require.NotEmpty(t, mine, "precondition: the harness leaves the requester a key row")
	cookie := h.session(t, asReporter)

	res := h.doSession(t, cookie, http.MethodGet, "/api/v1/me/api-keys", nil)
	b := readAll(t, res)
	require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", b)
	require.Contains(t, string(b), mine[0].ID.String())

	res = h.doSession(t, cookie, http.MethodPost, "/api/v1/me/api-keys", map[string]any{"name": "k", "scopes": []string{"tickets:read"}})
	b = readAll(t, res)
	require.Equal(t, http.StatusForbidden, res.StatusCode, "a requester creates nothing: %s", b)
	res = h.doSession(t, cookie, http.MethodGet, "/api/v1/me/api-keys/scopes", nil)
	require.Equal(t, http.StatusForbidden, res.StatusCode)

	res = h.doSession(t, cookie, http.MethodDelete, "/api/v1/me/api-keys/"+mine[0].ID.String(), nil)
	require.Equal(t, http.StatusNoContent, res.StatusCode)
	left, err := h.authStore.ListByUser(context.Background(), h.userID)
	require.NoError(t, err)
	require.Empty(t, left)
}

// A requester cannot revoke somebody else's key through the same door.
func TestMeAPIKeys_RequesterCannotRevokeAnothersKey(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	_, _, keyID := h.staffWithKey(t)
	res := h.doSession(t, h.session(t, asReporter), http.MethodDelete, "/api/v1/me/api-keys/"+keyID.String(), nil)
	require.Equal(t, http.StatusNotFound, res.StatusCode)
}
