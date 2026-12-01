package server_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/connection"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// H6: the changes to an account that end its MCP connections, through the
// routes that make them. The statements are tested against Postgres in
// userstore; here is what the routes say and do.

// connectFor connects an app as the given person: authorize, Allow as them,
// exchange. It returns the access token.
func (h *harness) connectFor(t *testing.T, who uuid.UUID, role user.Role) string {
	t.Helper()
	connectionsOn(t, h)
	c := h.newApp(t, "Claude "+uuid.NewString()[:8])
	rr := h.oauthAuthorize(t, authQuery(c))
	handle, binding := handleAndBinding(t, rr)
	to, err := h.connections.Approve(context.Background(), connection.ApproveInput{
		Handle: handle, Binding: binding, UserID: who, SessionID: h.liveSession(t, who), ShownRole: role, Scopes: []string{"tickets:read"},
	})
	require.NoError(t, err)
	code := strings.TrimPrefix(to[strings.Index(to, "code=")+5:], "")
	if i := strings.IndexAny(code, "&#"); i >= 0 {
		code = code[:i]
	}
	res := h.exchange(t, c, code)
	require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	return jsonOf(t, res)["access_token"].(string)
}

func (h *harness) connectionCount(t *testing.T, who uuid.UUID) int {
	t.Helper()
	gs, err := h.connections.ListForUser(context.Background(), who)
	require.NoError(t, err)
	return len(gs)
}

// connectionsRevokedEntries is the account's connections_revoked entries'
// connection_reason, in order.
func (h *harness) connectionsRevokedEntries(t *testing.T, who uuid.UUID) []any {
	t.Helper()
	entries, err := h.auditStore.ListByEntity(context.Background(), "user", who, 50, 0)
	require.NoError(t, err)
	var reasons []any
	for _, e := range entries {
		if e.Action == "connections_revoked" {
			reasons = append(reasons, e.After["connection_reason"])
		}
	}
	return reasons
}

func TestDemote_DeletesConnectionsSameStatement(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	access := h.connectFor(t, h.staffID, user.RoleStaff)
	require.True(t, h.accessWorks(t, access), "precondition")

	res := h.doAsAdminSession(t, http.MethodPatch, "/api/v1/admin/users/"+h.staffID.String(), map[string]any{"role": "user"})
	res.Body.Close()
	require.Equal(t, http.StatusOK, res.StatusCode)

	require.Zero(t, h.connectionCount(t, h.staffID))
	require.False(t, h.accessWorks(t, access), "the token died with the role it was approved at")
	require.Equal(t, []any{"role_change"}, h.connectionsRevokedEntries(t, h.staffID))
}

func TestDisableDeleteAndResets_DeleteConnections(t *testing.T) {
	cases := []struct {
		name   string
		reason string
		do     func(h *harness) *http.Response
	}{
		{"disable", "disabled", func(h *harness) *http.Response {
			return h.doAsAdminSession(t, http.MethodPatch, "/api/v1/admin/users/"+h.staffID.String(), map[string]any{"disabled": true})
		}},
		{"delete", "deleted", func(h *harness) *http.Response {
			return h.doAsAdminSession(t, http.MethodDelete, "/api/v1/admin/users/"+h.staffID.String(), nil)
		}},
		{"password reset", "password_reset", func(h *harness) *http.Response {
			return h.doAsAdminSession(t, http.MethodPost, "/api/v1/admin/users/"+h.staffID.String()+"/password",
				map[string]any{"new_password": "a-brand-new-password"})
		}},
		{"MFA reset", "mfa_reset", func(h *harness) *http.Response {
			return h.doAsAdminSession(t, http.MethodPatch, "/api/v1/admin/users/"+h.staffID.String(), map[string]any{"reset_mfa": true})
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h, cleanup := newHarness(t)
			defer cleanup()
			access := h.connectFor(t, h.staffID, user.RoleStaff)
			bystander := h.connectFor(t, h.adminID, user.RoleAdmin)

			res := tc.do(h)
			res.Body.Close()
			require.Less(t, res.StatusCode, 300)

			require.Zero(t, h.connectionCount(t, h.staffID))
			require.False(t, h.accessWorks(t, access))
			require.True(t, h.accessWorks(t, bystander), "somebody else's connection is nobody's business here")
			require.Equal(t, []any{tc.reason}, h.connectionsRevokedEntries(t, h.staffID))
		})
	}
}

// PATCH /me/password: the box ticked deletes, unticked or absent keeps.
func TestOwnPasswordChange_DisconnectAppsBox(t *testing.T) {
	for name, tc := range map[string]struct {
		body map[string]any
		keep bool
	}{
		"ticked":   {map[string]any{"disconnect_apps": true}, false},
		"unticked": {map[string]any{"disconnect_apps": false}, true},
		"absent":   {map[string]any{}, true},
	} {
		t.Run(name, func(t *testing.T) {
			h, cleanup := newHarness(t)
			defer cleanup()
			access := h.connectFor(t, h.staffID, user.RoleStaff)
			s := loggedIn(t, h)
			body := map[string]any{"current_password": "password", "new_password": "a-brand-new-password"}
			for k, v := range tc.body {
				body[k] = v
			}

			res, b := s.send(t, http.MethodPatch, "/api/v1/me/password", body)
			require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", b)

			require.Equal(t, tc.keep, h.accessWorks(t, access))
			if tc.keep {
				require.Empty(t, h.connectionsRevokedEntries(t, h.staffID))
			} else {
				require.Equal(t, []any{"owner_password"}, h.connectionsRevokedEntries(t, h.staffID))
			}
		})
	}
}

// A refused password (wrong current one) must not take the connections.
func TestOwnPasswordChange_RefusedChangeKeepsTheConnections(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	access := h.connectFor(t, h.staffID, user.RoleStaff)
	s := loggedIn(t, h)
	res, _ := s.send(t, http.MethodPatch, "/api/v1/me/password", map[string]any{
		"current_password": "not-my-password", "new_password": "a-brand-new-password", "disconnect_apps": true,
	})
	require.GreaterOrEqual(t, res.StatusCode, 400)
	require.True(t, h.accessWorks(t, access))
}

// Sign out everywhere: with the box, the connections go first and the sessions
// after.
func TestSignOutEverywhere_DisconnectAppsBox(t *testing.T) {
	sd := func(h *harness) auth.SessionData {
		return auth.SessionData{UserID: h.staffID, Role: user.RoleStaff, MFAPassed: true}
	}
	post := func(t *testing.T, h *harness, body string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, revokePath, strings.NewReader(body))
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		req.Header.Set("Cookie", h.sessionCookieFor(t, sd(h)))
		rr := httptest.NewRecorder()
		h.srv.ServeHTTP(rr, req)
		return rr
	}

	t.Run("ticked: the connections and the sessions go", func(t *testing.T) {
		h, cleanup := newHarness(t)
		defer cleanup()
		access := h.connectFor(t, h.staffID, user.RoleStaff)
		elsewhere := cookiesFrom(h.sessionCookieFor(t, sd(h)))

		rr := post(t, h, `{"disconnect_apps": true}`)
		require.Equal(t, http.StatusNoContent, rr.Code, rr.Body.String())

		require.False(t, h.accessWorks(t, access))
		require.Equal(t, http.StatusUnauthorized, meStatus(t, h, elsewhere))
		require.Equal(t, []any{"owner_sign_out"}, h.connectionsRevokedEntries(t, h.staffID))
	})
	for name, body := range map[string]string{
		"unticked":   `{"disconnect_apps": false}`,
		"empty body": ``,
	} {
		t.Run(name+": the connections stay", func(t *testing.T) {
			h, cleanup := newHarness(t)
			defer cleanup()
			access := h.connectFor(t, h.staffID, user.RoleStaff)

			rr := post(t, h, body)
			require.Equal(t, http.StatusNoContent, rr.Code, rr.Body.String())

			require.True(t, h.accessWorks(t, access), "signing out of browsers is not disconnecting apps")
			require.Empty(t, h.connectionsRevokedEntries(t, h.staffID))
		})
	}
	t.Run("a Server without a connection service fails closed", func(t *testing.T) {
		h, cleanup := newHarness(t)
		defer cleanup()
		elsewhere := cookiesFrom(h.sessionCookieFor(t, sd(h)))
		h.srv.WithoutConnectionsForTest()

		rr := post(t, h, `{"disconnect_apps": true}`)

		require.Equal(t, http.StatusInternalServerError, rr.Code, "an answer, not a panic")
		require.Equal(t, "apps_not_disconnected", errCodeOf(t, rr.Body.Bytes()))
		require.Equal(t, http.StatusOK, meStatus(t, h, elsewhere), "nothing was signed out")

		// And without the box it still signs out: nothing needs the service.
		rr = post(t, h, ``)
		require.Equal(t, http.StatusNoContent, rr.Code, rr.Body.String())
	})
	t.Run("a connection that cannot be deleted ends no session", func(t *testing.T) {
		h, cleanup := newHarness(t)
		defer cleanup()
		access := h.connectFor(t, h.staffID, user.RoleStaff)
		elsewhere := cookiesFrom(h.sessionCookieFor(t, sd(h)))
		h.connAtomic.(*joiningConnectionTx).fail = errors.New("the database is down")

		rr := post(t, h, `{"disconnect_apps": true}`)

		require.Equal(t, http.StatusInternalServerError, rr.Code)
		require.Equal(t, "apps_not_disconnected", errCodeOf(t, rr.Body.Bytes()))
		require.Equal(t, http.StatusOK, meStatus(t, h, elsewhere), "nobody is told they are signed out while an app still works")
		h.connAtomic.(*joiningConnectionTx).fail = nil
		require.True(t, h.accessWorks(t, access))
	})
}

// The emailed "forgot password" link is a recovery too: whoever held the account
// must not keep an assistant connected through the owner getting back in.
func TestForgotPasswordReset_DeletesConnections(t *testing.T) {
	h, cleanup := harnessWithEmail(t)
	defer cleanup()
	access := h.connectFor(t, h.staffID, user.RoleStaff)
	bystander := h.connectFor(t, h.adminID, user.RoleAdmin)

	status, body := forgot(t, h, "staff@test.local")
	require.Equal(t, http.StatusAccepted, status, body)
	res, body := resetPassword(t, h, h.resetMail.latest(t).token, "a-brand-new-password")
	require.Equal(t, http.StatusNoContent, res.StatusCode, body)

	require.Zero(t, h.connectionCount(t, h.staffID))
	require.False(t, h.accessWorks(t, access))
	require.True(t, h.accessWorks(t, bystander), "somebody else's connection is nobody's business here")
	require.Equal(t, []any{"password_reset"}, h.connectionsRevokedEntries(t, h.staffID))
}

// A link that does not work (used already) changes nothing and takes nothing.
func TestForgotPasswordReset_ARefusedLinkKeepsTheConnections(t *testing.T) {
	h, cleanup := harnessWithEmail(t)
	defer cleanup()
	access := h.connectFor(t, h.staffID, user.RoleStaff)

	res, _ := resetPassword(t, h, "not-a-real-link", "a-brand-new-password")
	require.GreaterOrEqual(t, res.StatusCode, 400)

	require.True(t, h.accessWorks(t, access))
	require.Empty(t, h.connectionsRevokedEntries(t, h.staffID))
}

// An administrator removing another person's passkey is a recovery: their
// connections go with it. The owner removing their own key is not.
func TestAdminRemovePasskey_DeletesConnections(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	first, _ := seedPasskeys(t, h, h.staffID)
	access := h.connectFor(t, h.staffID, user.RoleStaff)
	bystander := h.connectFor(t, h.adminID, user.RoleAdmin)

	res, body := loggedInAdmin(t, h).send(t, http.MethodDelete, adminPasskeysPath(h.staffID)+"/"+first.String(), nil)
	require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", body)

	require.Zero(t, h.connectionCount(t, h.staffID))
	require.False(t, h.accessWorks(t, access))
	require.True(t, h.accessWorks(t, bystander), "somebody else's connection is nobody's business here")
	require.Equal(t, []any{"passkey_removed_by_admin"}, h.connectionsRevokedEntries(t, h.staffID))
}

func TestOwnPasskeyRemoval_KeepsTheConnections(t *testing.T) {
	h, owner, second := signedInWithKey(t)
	access := h.connectFor(t, h.staffID, user.RoleStaff)

	res, body := owner.send(t, http.MethodDelete, "/api/v1/me/passkeys/"+second.String(), nil)
	require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", body)

	require.True(t, h.accessWorks(t, access), "removing your own key is not a recovery")
	require.Empty(t, h.connectionsRevokedEntries(t, h.staffID))
}
