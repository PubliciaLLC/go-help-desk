package server_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// C-04, DE-9: the settings table decides who writes each setting and what the
// dump shows. These tests drive the HTTP surface of that table; the table
// itself is held by internal/domain/admin/settings_policy_test.go.

type settingsError struct {
	Error struct{ Code, Message string } `json:"error"`
}

func settingsErrorCode(t *testing.T, body []byte) string {
	t.Helper()
	var e settingsError
	require.NoError(t, json.Unmarshal(body, &e), string(body))
	return e.Error.Code
}

// The dump reports a row only when the table has it, and a secret as a flag
// only: a stray row (a typo someone stored before #421, or a key a later branch
// removed) is never echoed.
func TestSettingsDump_IsAnAllowList(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()

	require.NoError(t, h.adminSvc.SetRaw(ctx, "stray_row_nothing_reads", []byte(`"leaked"`)))
	require.NoError(t, h.adminSvc.SetRaw(ctx, "an_api_token_somebody_stored", []byte(`"s3cret"`)))
	require.NoError(t, h.adminSvc.SetRaw(ctx, admin.KeySiteLogoURL, []byte(`"/api/v1/logo?v=1"`)))
	require.NoError(t, h.adminSvc.SetRaw(ctx, admin.KeyUpdateCheckResult, []byte(`{"latest":"9.9.9"}`)))
	require.NoError(t, h.adminSvc.SetRaw(ctx, admin.KeyOIDCClientSecret, []byte(`"oidc-sekrit"`)))
	require.NoError(t, h.adminSvc.SetRaw(ctx, admin.KeySiteName, []byte(`"Acme Desk"`)))

	got := settingsDump(t, adminSession(t, h))

	for _, absent := range []string{
		"stray_row_nothing_reads", "an_api_token_somebody_stored",
		admin.KeySiteLogoURL, admin.KeyUpdateCheckResult, admin.KeyPasswordRehashStartedAt,
		admin.KeyOIDCClientSecret, admin.KeySAMLKeyPEM,
	} {
		_, present := got[absent]
		require.False(t, present, "%s must not be in the dump", absent)
	}
	require.JSONEq(t, `"Acme Desk"`, string(got[admin.KeySiteName]))
	require.JSONEq(t, `true`, string(got["oidc_client_secret_set"]))
	for _, k := range admin.SecretKeys() {
		_, ok := got[k+"_set"]
		require.True(t, ok, "%s_set is always reported, set or not", k)
	}
	require.JSONEq(t, `false`, string(got["saml_key_pem_set"]))
	for k, v := range got {
		require.NotContains(t, string(v), "oidc-sekrit", k)
		if strings.HasSuffix(k, "_set") {
			require.True(t, slices.Contains(admin.SecretKeys(), strings.TrimSuffix(k, "_set")), "%s is not a secret's flag", k)
			continue
		}
		p, ok := admin.Policy(k)
		require.True(t, ok, "the dump shows %s, which the table does not know", k)
		require.Equal(t, admin.DumpShown, p.Dump, k)
	}
}

// PATCH /admin/settings is refused to a machine credential whatever the key
// (C-04). Until 1.3.0 only the auth-critical keys were: a key could change the
// name the sign-in page shows, the ticket prefix, whether SLA mail goes out,
// who may reopen, the mail forced on staff, and dismiss the upgrade questions.
func TestSettingsPatch_MachineRefusedEveryKey(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	before, err := h.adminSvc.ListAll(ctx)
	require.NoError(t, err)

	t.Run("the nine regression keys", func(t *testing.T) {
		for k, v := range map[string]any{
			"site_name": "Evil Desk", "site_logo_url": "/x", "ticket_prefix": "EVL", "sla_enabled": true,
			"sla_alerts_enabled": false, "reopen_window_days": 365, "reopen_target_status_name": "Closed",
			"staff_email_assigned_override": "off", "post_upgrade_130_seen": true,
		} {
			res := h.doAsAdmin(t, http.MethodPatch, "/api/v1/admin/settings", map[string]any{k: v})
			var e settingsError
			decodeJSON(t, res, &e)
			require.Equal(t, http.StatusForbidden, res.StatusCode, k)
			require.Equal(t, "session_required", e.Error.Code, k)
		}
	})

	t.Run("every key the table has", func(t *testing.T) {
		for _, k := range admin.KnownKeys() {
			res := h.doAsAdmin(t, http.MethodPatch, "/api/v1/admin/settings", map[string]any{k: nil})
			var e settingsError
			decodeJSON(t, res, &e)
			require.Equal(t, http.StatusForbidden, res.StatusCode, k)
			require.Equal(t, "session_required", e.Error.Code, k)
		}
	})

	t.Run("an OAuth client is a machine too", func(t *testing.T) {
		c := h.newOverScopedServiceClient(t, "settings-writer", allScopes()...)
		req := httptest.NewRequest(http.MethodPatch, "/api/v1/admin/settings", strings.NewReader(`{"site_name":"Evil Desk"}`))
		req.Header.Set("Authorization", "Bearer "+c.Token)
		req.Header.Set("Content-Type", "application/json")
		rr := httptest.NewRecorder()
		h.srv.ServeHTTP(rr, req)
		require.Equal(t, http.StatusForbidden, rr.Code, rr.Body.String())
		// Whichever refusal answers first (the route's scope check or the
		// handler's own), nothing is written; the subtest below checks that.
	})

	t.Run("nothing was written and the product still reads the old values", func(t *testing.T) {
		after, err := h.adminSvc.ListAll(ctx)
		require.NoError(t, err)
		require.Equal(t, before, after)
		require.NotEqual(t, "Evil Desk", h.adminSvc.SiteName(ctx))
		require.NotEqual(t, "EVL", h.adminSvc.TicketPrefix(ctx))

		res := h.doUnauth(t, http.MethodGet, "/api/v1/site", nil)
		var site struct {
			Name string `json:"name"`
		}
		decodeJSON(t, res, &site)
		require.NotEqual(t, "Evil Desk", site.Name)
	})

	t.Run("a session still writes them", func(t *testing.T) {
		res, body := adminSession(t, h).send(t, http.MethodPatch, "/api/v1/admin/settings", map[string]any{"site_name": "Real Desk"})
		require.Equal(t, http.StatusNoContent, res.StatusCode, string(body))
		require.Equal(t, "Real Desk", h.adminSvc.SiteName(ctx))
	})
}

// A step-up key asks for a fresh proof, after the readonly and unknown checks
// and before the value is looked at; a session-only key in the same body is not
// written either, and a body with no step-up key never asks.
func TestSettingsPatch_StepUpKeysAsk(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	stale, _ := h.staleSessionFor(t, auth.SessionData{UserID: h.adminID, Role: user.RoleAdmin, MFAPassed: true})

	t.Run("every step-up key, with a value the validation would refuse", func(t *testing.T) {
		keys := admin.StepUpKeys()
		require.Contains(t, keys, admin.KeyAttachmentScanAddress)
		require.Contains(t, keys, admin.KeyAuditRetentionDays)
		for _, k := range keys {
			before, err := h.adminSvc.ListAll(ctx)
			require.NoError(t, err)
			res, body := stale.send(t, http.MethodPatch, "/api/v1/admin/settings", map[string]any{k: []int{1, 2, 3}})
			require.Equal(t, http.StatusForbidden, res.StatusCode, "%s: %s", k, body)
			require.Equal(t, "reauth_required", settingsErrorCode(t, body), k)
			after, err := h.adminSvc.ListAll(ctx)
			require.NoError(t, err)
			require.Equal(t, before, after, k)
		}
	})

	t.Run("a session-only key beside a step-up key is not written", func(t *testing.T) {
		res, body := stale.send(t, http.MethodPatch, "/api/v1/admin/settings",
			map[string]any{"site_name": "Half Done", "audit_retention_days": 30})
		require.Equal(t, http.StatusForbidden, res.StatusCode, string(body))
		require.NotEqual(t, "Half Done", h.adminSvc.SiteName(ctx))
	})

	t.Run("session-only keys never ask", func(t *testing.T) {
		res, body := stale.send(t, http.MethodPatch, "/api/v1/admin/settings", map[string]any{"site_name": "Quiet Change"})
		require.Equal(t, http.StatusNoContent, res.StatusCode, string(body))
		require.Equal(t, "Quiet Change", h.adminSvc.SiteName(ctx))
	})

	t.Run("an unknown or read-only key is answered before the proof is asked for", func(t *testing.T) {
		res, body := stale.send(t, http.MethodPatch, "/api/v1/admin/settings", map[string]any{"audit_retention_days": 30, "nonsense": 1})
		require.Equal(t, http.StatusBadRequest, res.StatusCode)
		require.Equal(t, "unknown_setting", settingsErrorCode(t, body), "the map body's unknown key is E's, not the decoder's unknown_field")
		res, body = stale.send(t, http.MethodPatch, "/api/v1/admin/settings", map[string]any{"audit_retention_days": 30, "update_check_result": 1})
		require.Equal(t, http.StatusBadRequest, res.StatusCode)
		require.Equal(t, "readonly_setting", settingsErrorCode(t, body))
	})

	t.Run("a fresh session writes the step-up key", func(t *testing.T) {
		res, body := adminSession(t, h).send(t, http.MethodPatch, "/api/v1/admin/settings", map[string]any{"audit_retention_days": 45})
		require.Equal(t, http.StatusNoContent, res.StatusCode, string(body))
		require.Equal(t, 45, h.adminSvc.AuditRetentionDays(ctx))
	})
}

// site_logo_url is written by the logo upload and delete alone. It accepted any
// https URL that the content security policy then blocked.
func TestSettingsPatch_SiteLogoURLIsReadonly(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	sess := adminSession(t, h)

	for _, v := range []any{"https://evil.example/logo.png", "/api/v1/logo?v=1", "", nil, 5} {
		res, body := sess.send(t, http.MethodPatch, "/api/v1/admin/settings", map[string]any{"site_logo_url": v})
		require.Equal(t, http.StatusBadRequest, res.StatusCode, "%v: %s", v, body)
		require.Equal(t, "readonly_setting", settingsErrorCode(t, body), "%v", v)
	}
	require.Empty(t, h.adminSvc.SiteLogoURL(ctx), "nothing was written")
}
