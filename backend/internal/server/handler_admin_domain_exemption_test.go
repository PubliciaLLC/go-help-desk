package server_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

func domainExemptionURL(id uuid.UUID) string {
	return strings.Replace("/api/v1/admin/users/%s/domain-exemption", "%s", id.String(), 1)
}

func setExempt(t *testing.T, h *harness, id uuid.UUID, v bool) {
	t.Helper()
	_, err := h.tx.ExecContext(context.Background(), `UPDATE users SET domain_exempt = $2 WHERE id = $1`, id, v)
	require.NoError(t, err)
}

func exemptOf(t *testing.T, h *harness, id uuid.UUID) bool {
	t.Helper()
	u, err := h.userSvc.GetByIDAdmin(context.Background(), id)
	require.NoError(t, err)
	return u.DomainExempt
}

func exemptionEntries(h *harness, t *testing.T, id uuid.UUID) int {
	t.Helper()
	return len(auditActionsOf(h.entriesFor(t, "user", id), "user.domain_exemption_changed"))
}

// PUT /admin/users/{id}/domain-exemption {"exempt": bool}: administrators only,
// session only, a fresh proof, never on your own account, audited in the change's
// transaction. Setting needs no guard; clearing runs the stranding guard.
func TestAdminSetsDomainExemption(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()

	target, err := h.userSvc.Create(ctx, user.CreateUserInput{
		Email: "break-glass@test.local", DisplayName: "Break Glass", Role: user.RoleAdmin, Password: "password",
	})
	require.NoError(t, err)
	path := domainExemptionURL(target.ID)
	on, off := map[string]any{"exempt": true}, map[string]any{"exempt": false}

	t.Run("staff cannot", func(t *testing.T) {
		staff, _ := loginAs(t, h, "staff@test.local")
		res, body := staff.send(t, http.MethodPut, path, on)
		require.Equal(t, http.StatusForbidden, res.StatusCode, "body: %s", body)
		require.False(t, exemptOf(t, h, target.ID))
	})

	t.Run("an API key cannot", func(t *testing.T) {
		res := h.doAsAdmin(t, http.MethodPut, path, on)
		res.Body.Close()
		require.Equal(t, http.StatusForbidden, res.StatusCode, "session only")
		require.False(t, exemptOf(t, h, target.ID))
	})

	t.Run("a stale session is asked for a fresh proof", func(t *testing.T) {
		stale, _ := h.staleSessionFor(t, auth.SessionData{UserID: h.adminID, Role: user.RoleAdmin, MFAPassed: true})
		res, body := stale.send(t, http.MethodPut, path, on)
		require.Equal(t, http.StatusForbidden, res.StatusCode, "body: %s", body)
		require.Equal(t, "reauth_required", errorCodeOf(t, body))
		require.False(t, exemptOf(t, h, target.ID))
	})

	t.Run("not on your own account", func(t *testing.T) {
		res, body := adminSession(t, h).send(t, http.MethodPut, domainExemptionURL(h.adminID), on)
		require.Equal(t, http.StatusConflict, res.StatusCode, "body: %s", body)
		require.Equal(t, "own_account", errorCodeOf(t, body))
		require.Contains(t, string(body), "Another administrator must change this on your account.")
		require.False(t, exemptOf(t, h, h.adminID))
	})

	t.Run("malformed bodies are 400", func(t *testing.T) {
		sess := adminSession(t, h)
		for name, b := range map[string]any{
			"a string": map[string]any{"exempt": "yes"},
			"empty":    map[string]any{},
			"extra":    map[string]any{"exempt": true, "role": "admin"},
			"null":     map[string]any{"exempt": nil},
		} {
			res, body := sess.send(t, http.MethodPut, path, b)
			require.Equal(t, http.StatusBadRequest, res.StatusCode, "%s; body: %s", name, body)
		}
		require.False(t, exemptOf(t, h, target.ID))
	})

	t.Run("an administrator sets it, and it is audited", func(t *testing.T) {
		epoch := target.SessionEpoch
		res, body := adminSession(t, h).send(t, http.MethodPut, path, on)
		require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", body)
		require.True(t, exemptOf(t, h, target.ID))

		got, err := h.userSvc.GetByIDAdmin(ctx, target.ID)
		require.NoError(t, err)
		require.Equal(t, epoch, got.SessionEpoch, "no session ends")

		entries := auditActionsOf(h.entriesFor(t, "user", target.ID), "user.domain_exemption_changed")
		require.Len(t, entries, 1)
		require.NotNil(t, entries[0].ActorID)
		require.Equal(t, h.adminID, *entries[0].ActorID)
		require.Equal(t, map[string]any{"domain_exempt": false}, entries[0].Before)
		require.Equal(t, map[string]any{"domain_exempt": true}, entries[0].After)
		require.NotContains(t, h.rawAudit(t, target.ID), "break-glass@test.local", "no address in the trail")
	})

	t.Run("the value it already holds is 204 and writes no entry", func(t *testing.T) {
		res, body := adminSession(t, h).send(t, http.MethodPut, path, on)
		require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", body)
		require.Equal(t, 1, exemptionEntries(h, t, target.ID))
	})

	t.Run("clearing it, on the list, is 204", func(t *testing.T) {
		res, body := adminSession(t, h).send(t, http.MethodPut, path, off)
		require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", body)
		require.False(t, exemptOf(t, h, target.ID))
		require.Equal(t, 2, exemptionEntries(h, t, target.ID))
	})

	t.Run("a staff target is 400 in either direction", func(t *testing.T) {
		sess := adminSession(t, h)
		for _, b := range []map[string]any{on, off} {
			res, body := sess.send(t, http.MethodPut, domainExemptionURL(h.staffID), b)
			require.Equal(t, http.StatusBadRequest, res.StatusCode, "body: %s", body)
			require.Contains(t, string(body), "Only an administrator can be exempt from the allowed-domain list.")
		}
	})

	t.Run("a deleted or unknown target is 404", func(t *testing.T) {
		gone, err := h.userSvc.Create(ctx, user.CreateUserInput{
			Email: "gone-admin@test.local", DisplayName: "Gone", Role: user.RoleAdmin, Password: "password",
		})
		require.NoError(t, err)
		require.NoError(t, h.userSvc.SoftDelete(ctx, gone.ID, nil))
		sess := adminSession(t, h)
		res, body := sess.send(t, http.MethodPut, domainExemptionURL(gone.ID), on)
		require.Equal(t, http.StatusNotFound, res.StatusCode, "body: %s", body)
		res, body = sess.send(t, http.MethodPut, domainExemptionURL(uuid.New()), on)
		require.Equal(t, http.StatusNotFound, res.StatusCode, "body: %s", body)
		res, body = sess.send(t, http.MethodPut, "/api/v1/admin/users/not-a-uuid/domain-exemption", on)
		require.Equal(t, http.StatusBadRequest, res.StatusCode, "body: %s", body)
	})

	t.Run("a disabled administrator may be exempted", func(t *testing.T) {
		off2, err := h.userSvc.Create(ctx, user.CreateUserInput{
			Email: "disabled-admin@test.local", DisplayName: "Disabled", Role: user.RoleAdmin, Password: "password",
		})
		require.NoError(t, err)
		require.NoError(t, h.userSvc.Disable(ctx, off2.ID, nil))
		res, body := adminSession(t, h).send(t, http.MethodPut, domainExemptionURL(off2.ID), on)
		require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", body)
		require.True(t, exemptOf(t, h, off2.ID))
	})
}

// Clearing the flag of an administrator the list excludes runs #300's guard,
// now with the list: a warning naming them, a refusal when nobody would be left
// able to sign in, and nothing when the list admits them.
func TestAdminClearsDomainExemption_Guards(t *testing.T) {
	ssoAdmin := func(t *testing.T, h *harness, email string) user.User {
		t.Helper()
		u, err := h.userSvc.Create(context.Background(), user.CreateUserInput{
			Email: email, DisplayName: "SSO Admin", Role: user.RoleAdmin, SAMLSubject: "sub-" + email, SAMLProvider: testIDP,
		})
		require.NoError(t, err)
		setExempt(t, h, u.ID, true)
		return u
	}
	list := func(t *testing.T, h *harness) {
		t.Helper()
		require.NoError(t, h.adminSvc.SetRaw(context.Background(), admin.KeyAllowedEmailDomains, []byte(`["corp.example"]`)))
	}
	off := map[string]any{"exempt": false}

	t.Run("another administrator has a password: a warning naming them", func(t *testing.T) {
		h, cleanup := newHarness(t)
		defer cleanup()
		target := ssoAdmin(t, h, "sso@other.example")
		list(t, h)
		res, body := adminSession(t, h).send(t, http.MethodPut, domainExemptionURL(target.ID), off)
		require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)
		require.Contains(t, string(body), "sso@other.example")
		require.Contains(t, string(body), "no password")
		require.False(t, exemptOf(t, h, target.ID), "the change was made")
	})

	t.Run("they are the only administrator able to sign in: 400 and nothing is written", func(t *testing.T) {
		oh, cleanup := newOIDCHarness(t)
		defer cleanup()
		ctx := context.Background()
		cookies := createOIDCAdmin(t, oh, "caller@other.example", "caller-sub")
		require.NoError(t, oh.userSvc.SetRole(ctx, oh.adminID, user.RoleStaff, nil))
		// The target is an SSO-only administrator too; the caller is exempt and so a way in only while exempt.
		target, err := oh.userSvc.Create(ctx, user.CreateUserInput{
			Email: "target@other.example", DisplayName: "Target", Role: user.RoleAdmin, OIDCSubject: "target-sub", OIDCProvider: oh.idp.issuer(),
		})
		require.NoError(t, err)
		setExempt(t, oh.harness, target.ID, true)
		require.NoError(t, oh.adminSvc.SetRaw(ctx, admin.KeyAllowedEmailDomains, []byte(`["corp.example"]`)))
		// The caller is on no list and not exempt: stranded; the target's exemption is the only way in.
		sess := &session{h: oh.harness, jar: cookies}
		res, body := sess.send(t, http.MethodPut, domainExemptionURL(target.ID), off)
		require.Equal(t, http.StatusBadRequest, res.StatusCode, "body: %s", body)
		require.True(t, exemptOf(t, oh.harness, target.ID), "nothing was written")
		require.Zero(t, exemptionEntries(oh.harness, t, target.ID))
	})

	t.Run("on the list: 204 and no warning", func(t *testing.T) {
		h, cleanup := newHarness(t)
		defer cleanup()
		target := ssoAdmin(t, h, "sso@corp.example")
		list(t, h)
		res, body := adminSession(t, h).send(t, http.MethodPut, domainExemptionURL(target.ID), off)
		require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", body)
		require.False(t, exemptOf(t, h, target.ID))
	})

	t.Run("no list: 204", func(t *testing.T) {
		h, cleanup := newHarness(t)
		defer cleanup()
		target := ssoAdmin(t, h, "sso@other.example")
		res, body := adminSession(t, h).send(t, http.MethodPut, domainExemptionURL(target.ID), off)
		require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", body)
	})
}

// domain_exempt is in the administrator's views, on every account (false for a
// non-administrator), and in no other.
func TestAdminUserView_DomainExempt(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	exempt, err := h.userSvc.Create(ctx, user.CreateUserInput{
		Email: "view-exempt@test.local", DisplayName: "View Exempt", Role: user.RoleAdmin, Password: "password",
	})
	require.NoError(t, err)
	setExempt(t, h, exempt.ID, true)
	sess := adminSession(t, h)

	res, body := sess.send(t, http.MethodGet, "/api/v1/admin/users/"+exempt.ID.String(), nil)
	require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)
	require.Contains(t, string(body), `"domain_exempt":true`)

	res, body = sess.send(t, http.MethodGet, "/api/v1/admin/users/"+h.staffID.String(), nil)
	require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)
	require.Contains(t, string(body), `"domain_exempt":false`)

	res, body = sess.send(t, http.MethodGet, "/api/v1/admin/users?limit=100", nil)
	require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)
	require.Contains(t, string(body), `"domain_exempt":true`)
	require.Contains(t, string(body), `"domain_exempt":false`)

	res, body = sess.send(t, http.MethodPatch, "/api/v1/admin/users/"+exempt.ID.String(), map[string]any{"display_name": "Renamed"})
	require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)
	require.Contains(t, string(body), `"domain_exempt":true`)

	for _, p := range []string{"/api/v1/me", "/api/v1/staff", "/api/v1/users/lookup?q=view"} {
		res, body = sess.send(t, http.MethodGet, p, nil)
		require.Equal(t, http.StatusOK, res.StatusCode, "%s; body: %s", p, body)
		require.NotContains(t, string(body), "domain_exempt", p)
	}

	res, body = sess.send(t, http.MethodPost, "/api/v1/admin/users", map[string]any{
		"email": "created-admin@test.local", "display_name": "Created", "role": "admin", "password": "a-long-enough-password",
	})
	require.Equal(t, http.StatusCreated, res.StatusCode, "body: %s", body)
	require.Contains(t, string(body), `"domain_exempt":false`, "the create answer is the admin view")
}
