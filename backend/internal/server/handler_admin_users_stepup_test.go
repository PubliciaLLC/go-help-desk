package server_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// B-01: the administrator's view of an account carries no appearance choice.
// It was added with dark mode and is nobody's business but the person's.
func TestAdminUserView_HasNoTheme(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	require.NoError(t, h.userSvc.SetTheme(context.Background(), h.staffID, user.ThemeDark))
	path := "/api/v1/admin/users/" + h.staffID.String()
	g, err := h.groupSvc.Create(context.Background(), "Desk", "")
	require.NoError(t, err)
	require.NoError(t, h.groupSvc.AddMember(context.Background(), g.ID, h.staffID))

	for name, get := range map[string]func() (*http.Response, []byte){
		"detail": func() (*http.Response, []byte) {
			res := h.doAsAdminSession(t, http.MethodGet, path, nil)
			return res, readAll(t, res)
		},
		"list": func() (*http.Response, []byte) {
			res := h.doAsAdminSession(t, http.MethodGet, "/api/v1/admin/users", nil)
			return res, readAll(t, res)
		},
		"patch answer": func() (*http.Response, []byte) {
			res := h.doAsAdminSession(t, http.MethodPatch, path, map[string]any{"display_name": "Same Person"})
			return res, readAll(t, res)
		},
		"group members": func() (*http.Response, []byte) {
			res := h.doAsAdminSession(t, http.MethodGet, "/api/v1/admin/groups/"+g.ID.String()+"/members", nil)
			return res, readAll(t, res)
		},
	} {
		t.Run(name, func(t *testing.T) {
			res, body := get()
			require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)
			require.NotContains(t, string(body), `"theme"`)
			require.NotContains(t, string(body), `"email_notify_`)
		})
	}

	t.Run("create answer", func(t *testing.T) {
		res := h.doAsAdminSession(t, http.MethodPost, "/api/v1/admin/users",
			map[string]any{"email": "new-" + uuid.NewString() + "@test.local", "display_name": "New", "role": "user"})
		body := readAll(t, res)
		require.Equal(t, http.StatusCreated, res.StatusCode, "body: %s", body)
		require.NotContains(t, string(body), `"theme"`)
		require.NotContains(t, string(body), `"email_notify_`)
	})
}

// PATCH /admin/users/{id} asks for a fresh proof for what is dangerous and
// only for that (C-02): a role or address change, an MFA reset, re-enabling.
// A rename and a disable never ask. The refusal comes before the first write,
// so a body that mixes an ordinary change with one that asks does none of it.

type userFixture struct {
	h *harness
	// the account being edited: an ordinary staff member of this test's own.
	id   string
	path string
}

func mustUUID(t *testing.T, s string) uuid.UUID {
	t.Helper()
	id, err := uuid.Parse(s)
	require.NoError(t, err)
	return id
}

func newTargetUser(t *testing.T, h *harness) userFixture {
	t.Helper()
	u, err := h.userSvc.Create(context.Background(), user.CreateUserInput{
		Email: "target-" + uuid.NewString() + "@test.local", DisplayName: "Target", Role: user.RoleStaff, Password: "password",
	})
	require.NoError(t, err)
	return userFixture{h: h, id: u.ID.String(), path: "/api/v1/admin/users/" + u.ID.String()}
}

func (f userFixture) get(t *testing.T) user.User {
	t.Helper()
	u, err := f.h.userSvc.GetByIDAdmin(context.Background(), mustUUID(t, f.id))
	require.NoError(t, err)
	return u
}

func TestAdminUserPatch_StepUp(t *testing.T) {
	cases := []struct {
		name     string
		prepare  func(t *testing.T, f userFixture)
		body     map[string]any
		wantAsks bool
	}{
		{name: "a role change asks", body: map[string]any{"role": "user"}, wantAsks: true},
		{name: "an address change asks", body: map[string]any{"email": "moved@test.local"}, wantAsks: true},
		{name: "an MFA reset asks", body: map[string]any{"reset_mfa": true}, wantAsks: true},
		{name: "re-enabling asks", prepare: func(t *testing.T, f userFixture) {
			require.NoError(t, f.h.userSvc.Disable(context.Background(), mustUUID(t, f.id), nil))
		}, body: map[string]any{"disabled": false}, wantAsks: true},
		{name: "a mixed body asks, and the rename in it is not done", body: map[string]any{"display_name": "Renamed", "role": "user"}, wantAsks: true},
		{name: "a disable plus a role change asks, and the disable is not done", body: map[string]any{"disabled": true, "role": "user"}, wantAsks: true},
		{name: "a rename does not ask", body: map[string]any{"display_name": "Renamed"}},
		{name: "a disable does not ask", body: map[string]any{"disabled": true}},
		{name: "reset_mfa false asks for nothing", body: map[string]any{"reset_mfa": false, "display_name": "Renamed"}},
		{name: "the role the account already has is no change", body: map[string]any{"role": "staff", "display_name": "Renamed"}},
		{name: "the address the account already has is no change", body: map[string]any{"email": "SAME", "display_name": "Renamed"}},
		{name: "the same address in other letters is no change", body: map[string]any{"email": "UPPER", "display_name": "Renamed"}},
		{name: "disabled false on an account that is enabled re-enables nothing", body: map[string]any{"disabled": false, "display_name": "Renamed"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h, cleanup := newHarness(t)
			defer cleanup()
			f := newTargetUser(t, h)
			if tc.prepare != nil {
				tc.prepare(t, f)
			}
			before := f.get(t)
			if tc.body["email"] == "SAME" {
				tc.body["email"] = before.Email
			}
			if tc.body["email"] == "UPPER" {
				tc.body["email"] = strings.ToUpper(before.Email)
			}
			var n0 int
			require.NoError(t, h.tx.QueryRow(`SELECT count(*) FROM audit_log`).Scan(&n0))

			stale, _ := h.staleSessionFor(t, auth.SessionData{UserID: h.adminID, Role: user.RoleAdmin, MFAPassed: true})
			res, body := stale.send(t, http.MethodPatch, f.path, tc.body)

			if !tc.wantAsks {
				require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)
				return
			}
			require.Equal(t, http.StatusForbidden, res.StatusCode, "body: %s", body)
			require.Equal(t, "reauth_required", errCodeOf(t, body))
			after := f.get(t)
			require.Equal(t, before.DisplayName, after.DisplayName, "nothing was written")
			require.Equal(t, before.Email, after.Email)
			require.Equal(t, before.Role, after.Role)
			require.Equal(t, before.Disabled, after.Disabled)
			var n1 int
			require.NoError(t, h.tx.QueryRow(`SELECT count(*) FROM audit_log`).Scan(&n1))
			require.Equal(t, n0, n1, "a refused request writes no audit entry, and so none twice")

			// The same body with a fresh proof goes through once.
			fresh := &session{h: h, jar: cookiesFrom(h.sessionCookieFor(t, auth.SessionData{UserID: h.adminID, Role: user.RoleAdmin, MFAPassed: true}))}
			res, body = fresh.send(t, http.MethodPatch, f.path, tc.body)
			require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)
		})
	}
}

func TestAdminUserPatch_RefusesAMachine(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	f := newTargetUser(t, h)
	res := withKey(t, h, h.adminKey, http.MethodPatch, f.path, map[string]any{"display_name": "x"})
	body := readAll(t, res)
	require.Equal(t, http.StatusForbidden, res.StatusCode)
	require.Equal(t, "session_required", errCodeOf(t, body))
}

// The writes follow the decision (Opus S1). The step-up check is made on the
// row the handler read; a write the check did not cover must not happen. The
// observable: Enable stamps updated_at, so {"disabled": false} on an account
// that is already enabled must leave it alone. Before the fix Enable ran for
// any disabled:false, so a stale session, which is let through because nothing
// is being re-enabled, could undo a disable that landed between the read and
// the write.
func TestAdminUserPatch_DisabledFalseOnAnEnabledAccountWritesNothing(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	f := newTargetUser(t, h)
	old := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)
	_, err := h.tx.Exec(`UPDATE users SET updated_at = $1 WHERE id = $2`, old, f.id)
	require.NoError(t, err)

	stale, _ := h.staleSessionFor(t, auth.SessionData{UserID: h.adminID, Role: user.RoleAdmin, MFAPassed: true})
	res, body := stale.send(t, http.MethodPatch, f.path, map[string]any{"disabled": false})
	require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)

	var got time.Time
	require.NoError(t, h.tx.QueryRow(`SELECT updated_at FROM users WHERE id = $1`, f.id).Scan(&got))
	require.True(t, got.Equal(old), "Enable ran on an account that was already enabled: updated_at %s, was %s", got, old)
}
