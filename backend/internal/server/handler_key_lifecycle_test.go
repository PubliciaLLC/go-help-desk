package server_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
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

// keysTo fills an account up to n keys straight in the store, as an account
// that has been issuing keys for a while would be.
func (h *harness) keysTo(t *testing.T, id uuid.UUID, role user.Role, n int) {
	t.Helper()
	for h.keyCount(t, id) < n {
		_, hashed, err := auth.GenerateToken()
		require.NoError(t, err)
		require.NoError(t, h.authStore.CreateAPIKey(context.Background(), auth.APIKey{
			ID: uuid.New(), Name: "filler", HashedToken: hashed, UserID: id,
			Scopes: []string{"tickets:read"}, CreatedAt: time.Now(),
		}, role))
	}
}

// C-13 through both create routes: the 26th key is 409 too_many_keys, said
// plainly, and not the 500 an unmapped store error would be.
func TestCreateAPIKey_26thIs409(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	h.allowStaffKeys(t)
	body := map[string]any{"name": "one too many", "scopes": []string{"tickets:read"}, "expires_at": inYears(1)}

	h.keysTo(t, h.staffID, user.RoleStaff, auth.MaxKeysPerAccount)
	h.keysTo(t, h.adminID, user.RoleAdmin, auth.MaxKeysPerAccount)

	for _, tc := range []struct {
		name, path string
		as         who
		extra      map[string]any
	}{
		{"POST /me/api-keys, staff", meKeys, asStaff, nil},
		{"POST /me/api-keys, administrator", meKeys, asAdmin, nil},
		{"POST /admin/api-keys for oneself", adminKeys, asAdmin, nil},
		{"POST /admin/api-keys on behalf of staff", adminKeys, asAdmin, map[string]any{"user_id": h.staffID.String()}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := map[string]any{}
			for k, v := range body {
				b[k] = v
			}
			for k, v := range tc.extra {
				b[k] = v
			}
			res := h.doSession(t, h.session(t, tc.as), http.MethodPost, tc.path, b)
			raw := readAll(t, res)
			require.Equal(t, http.StatusConflict, res.StatusCode, "body: %s", raw)
			require.Equal(t, "too_many_keys", errCode(t, raw))
			require.Contains(t, string(raw), "Revoke a key before creating another")
		})
	}
	require.Equal(t, auth.MaxKeysPerAccount, h.keyCount(t, h.staffID))
	require.Equal(t, auth.MaxKeysPerAccount, h.keyCount(t, h.adminID))
}

// An administrator demoted to staff through the route keeps the keys staff may
// hold and loses the rest, and what stays still works.
func TestKeyLifecycle_AdminToStaffKeepsOnlyWhatStaffMayHold(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	target, err := h.userSvc.Create(context.Background(), user.CreateUserInput{
		Email: "demote-" + uuid.NewString() + "@test.local", DisplayName: "Demote", Role: user.RoleAdmin, Password: "password",
	})
	require.NoError(t, err)
	mine := h.sessionOf(t, target)
	staffKey := h.mintMine(t, mine, "tickets:read")
	adminKey := h.mintMine(t, mine, "settings:write")
	require.Equal(t, 2, h.keyCount(t, target.ID))

	res := h.doSession(t, h.session(t, asAdmin), http.MethodPatch, "/api/v1/admin/users/"+target.ID.String(), map[string]any{"role": "staff"})
	require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", readAll(t, res))

	require.Equal(t, http.StatusOK, requestWithKey(t, h, staffKey.Token, "/api/v1/tickets").StatusCode, "the staff-scope key survives and works")
	require.Equal(t, http.StatusUnauthorized, requestWithKey(t, h, adminKey.Token, "/api/v1/admin/settings").StatusCode, "the administrator-scope key is gone")
	require.Equal(t, 1, h.keyCount(t, target.ID))
	remaining, err := h.authStore.ListByUser(context.Background(), target.ID)
	require.NoError(t, err)
	require.Equal(t, staffKey.ID, remaining[0].ID)
}

// The revocation entry reaches the administrator's audit view with its reason,
// and a search for the reason finds it. (A bare "reason" would be shown for
// every entry of every type, which is why the key is key_revocation_reason.)
func TestAdminAudit_ShowsAndSearchesKeyRevocationReason(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	admin := h.session(t, asAdmin)
	u, _, _ := h.staffWithKey(t)
	res := h.doSession(t, admin, http.MethodPatch, "/api/v1/admin/users/"+u.ID.String(), map[string]any{"role": "user"})
	require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", readAll(t, res))

	type page struct {
		Entries []struct {
			EntityID uuid.UUID      `json:"entity_id"`
			Action   string         `json:"action"`
			After    map[string]any `json:"after"`
		} `json:"entries"`
	}
	fetch := func(q string) page {
		v := url.Values{"entity_type": {"user"}, "action": {"api_keys_revoked"}, "limit": {"50"}}
		if q != "" {
			v.Set("q", q)
			v.Set("from", time.Now().Add(-time.Hour).Format(time.RFC3339))
			v.Set("to", time.Now().Add(time.Hour).Format(time.RFC3339))
		}
		r := h.doSession(t, admin, http.MethodGet, "/api/v1/admin/audit?"+v.Encode(), nil)
		b := readAll(t, r)
		require.Equal(t, http.StatusOK, r.StatusCode, "body: %s", b)
		var p page
		require.NoError(t, json.Unmarshal(b, &p))
		return p
	}
	hit := func(p page) bool {
		for _, e := range p.Entries {
			if e.EntityID == u.ID {
				return true
			}
		}
		return false
	}

	p := fetch("")
	require.True(t, hit(p), "the entry is in the view")
	for _, e := range p.Entries {
		if e.EntityID == u.ID {
			require.Equal(t, "role_change", e.After["key_revocation_reason"], "shown, not redacted")
			require.EqualValues(t, 1, e.After["keys_revoked"])
		}
	}
	require.True(t, hit(fetch("role_change")), "a search for the reason finds the entry")
	require.False(t, hit(fetch("no-such-reason")))
}
