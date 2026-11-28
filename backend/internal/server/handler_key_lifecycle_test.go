package server_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/mcp"
)

// C-03 / F5 regression probes, end to end: a key outlives nothing its owner
// lost. A staff member with a tickets:read+write key is demoted, disabled and
// deleted by an administrator through the real routes; the key must stop with
// the change and must not come back.

// staffWithKey makes a staff member of this test's own (the shared harness
// accounts are left alone) and an administrator-issued key for them.
func (h *harness) staffWithKey(t *testing.T) (user.User, string, uuid.UUID) {
	t.Helper()
	u, err := h.userSvc.Create(context.Background(), user.CreateUserInput{
		Email: "lifecycle-" + uuid.NewString() + "@test.local", DisplayName: "Lifecycle", Role: user.RoleStaff, Password: "password",
	})
	require.NoError(t, err)
	res, b := h.issueFor(t, h.session(t, asAdmin), u.ID, "tickets:read", "tickets:write")
	require.Equal(t, http.StatusCreated, res.StatusCode, "body: %s", b)
	var k issuedKey
	require.NoError(t, json.Unmarshal(b, &k))
	require.Equal(t, http.StatusOK, requestWithKey(t, h, k.Token, "/api/v1/tickets").StatusCode, "precondition: the key works")
	return u, k.Token, k.ID
}

func (h *harness) mcpStatus(t *testing.T, token string) int {
	t.Helper()
	ts := httptest.NewServer(h.srv.ProtectMCP(mcp.New(h.ticketSvc, func(context.Context) string { return "GHD" }, h.srv, h.categorySvc, h.srv, h.srv).Handler()))
	t.Cleanup(ts.Close)
	req, err := http.NewRequest(http.MethodGet, ts.URL+"/mcp/sse", nil)
	require.NoError(t, err)
	req.Header.Set("Authorization", "ApiKey "+token)
	res, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	_ = res.Body.Close()
	return res.StatusCode
}

func (h *harness) keyStops(t *testing.T, token, why string) {
	t.Helper()
	require.Equal(t, http.StatusUnauthorized, requestWithKey(t, h, token, "/api/v1/tickets").StatusCode, "GET /tickets: "+why)
	res := withKey(t, h, token, http.MethodPost, "/api/v1/tickets", map[string]any{"subject": "s", "description": "d"})
	_ = res.Body.Close()
	require.Equal(t, http.StatusUnauthorized, res.StatusCode, "POST /tickets: "+why)
	require.Equal(t, http.StatusUnauthorized, h.mcpStatus(t, token), "MCP: "+why)
}

func TestKeyLifecycle_Demotion(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	admin := h.session(t, asAdmin)
	u, token, keyID := h.staffWithKey(t)

	res := h.doSession(t, admin, http.MethodPatch, "/api/v1/admin/users/"+u.ID.String(), map[string]any{"role": "user"})
	require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", readAll(t, res))

	h.keyStops(t, token, "demoted to a requester")
	require.Zero(t, h.keyCount(t, u.ID))

	list := readAll(t, h.doSession(t, admin, http.MethodGet, adminKeys, nil))
	require.NotContains(t, string(list), keyID.String(), "the administrator's key list no longer shows it")

	entries := h.entriesFor(t, "user", u.ID)
	var found bool
	for _, e := range entries {
		if e.Action == "api_keys_revoked" {
			found = true
			require.Equal(t, h.adminID, *e.ActorID)
			require.EqualValues(t, 1, e.After["keys_revoked"])
			require.Equal(t, "role_change", e.After["key_revocation_reason"])
		}
	}
	require.True(t, found, "the revocation is on the account's audit entries")
}

func TestKeyLifecycle_DisableThenEnable(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	admin := h.session(t, asAdmin)
	u, token, _ := h.staffWithKey(t)

	for _, disabled := range []bool{true, false} {
		res := h.doSession(t, admin, http.MethodPatch, "/api/v1/admin/users/"+u.ID.String(), map[string]any{"disabled": disabled})
		require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", readAll(t, res))
		h.keyStops(t, token, "after disabled="+map[bool]string{true: "true", false: "false"}[disabled])
	}
	require.Zero(t, h.keyCount(t, u.ID), "re-enabling restored no key")
}

func TestKeyLifecycle_SoftDelete(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	u, token, _ := h.staffWithKey(t)

	res := h.doSession(t, h.session(t, asAdmin), http.MethodDelete, "/api/v1/admin/users/"+u.ID.String(), nil)
	require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", readAll(t, res))

	h.keyStops(t, token, "owner deleted")
	require.Zero(t, h.keyCount(t, u.ID), "the key row is gone, not merely refused")
}

// Promotion takes nothing.
func TestKeyLifecycle_PromotionKeepsKeys(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	u, token, _ := h.staffWithKey(t)
	res := h.doSession(t, h.session(t, asAdmin), http.MethodPatch, "/api/v1/admin/users/"+u.ID.String(), map[string]any{"role": "admin"})
	require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", readAll(t, res))
	require.Equal(t, http.StatusOK, requestWithKey(t, h, token, "/api/v1/tickets").StatusCode)
	require.Equal(t, 1, h.keyCount(t, u.ID))
}
