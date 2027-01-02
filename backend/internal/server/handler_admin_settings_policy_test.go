package server_test

import (
	"context"
	"encoding/json"
	"net/http"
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

// requireWriter asserts the table's writer class for key: the question the old
// "is it on AuthCriticalKeys" assertions could not ask, because that list is
// every key the server does not keep.
func requireWriter(t *testing.T, want admin.Writer, key string) {
	t.Helper()
	p, ok := admin.Policy(key)
	require.True(t, ok, "%s is not a setting", key)
	require.Equal(t, want, p.Writer, "%s", key)
}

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

	// An OAuth client is a machine too; the subtest for that is
	// TestUpdateSettings_RefusesAnOAuthClientItself (package server): through the
	// router the route's role check answers a service user first (the schema
	// forbids an administrator service account), so only a call that skips the
	// route reaches the handler's own refusal.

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
		require.Equal(t, "reauth_required", settingsErrorCode(t, body))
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

// What the instance will accept and keep is step-up: a stale or hijacked
// session that cannot move the scanner's address must not switch scanning off,
// stop quarantining, or allow executables either (review ruling, WP-E). Each
// key is tried alone with a VALID value, so the 403 is the proof check and not
// a validation answer, and the stored value is still the old one afterwards.
// attachment_max_mb stays a session write.
func TestSettingsPatch_UploadSafetyKeysAreStepUp(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	stale, _ := h.staleSessionFor(t, auth.SessionData{UserID: h.adminID, Role: user.RoleAdmin, MFAPassed: true})

	for k, v := range map[string]any{
		admin.KeyAttachmentScanPolicy:       "off",
		admin.KeyAttachmentInfectedHandling: "quarantine",
		admin.KeyAttachmentMismatchHandling: "wrap",
		admin.KeyAttachmentAllowedTypes:     []string{".exe", ".html"},
	} {
		t.Run(k, func(t *testing.T) {
			p, _ := admin.Policy(k)
			require.Equal(t, admin.WriterStepUp, p.Writer)
			before, err := h.adminSvc.ListAll(ctx)
			require.NoError(t, err)

			res, body := stale.send(t, http.MethodPatch, "/api/v1/admin/settings", map[string]any{k: v})
			require.Equal(t, http.StatusForbidden, res.StatusCode, string(body))
			require.Equal(t, "reauth_required", settingsErrorCode(t, body))
			after, err := h.adminSvc.ListAll(ctx)
			require.NoError(t, err)
			require.Equal(t, before, after, "nothing was written")

			// A machine credential is refused first, as for every key.
			res = h.doAsAdmin(t, http.MethodPatch, "/api/v1/admin/settings", map[string]any{k: v})
			require.Equal(t, http.StatusForbidden, res.StatusCode)
		})
	}

	t.Run("attachment_max_mb stays a session write", func(t *testing.T) {
		res, body := stale.send(t, http.MethodPatch, "/api/v1/admin/settings", map[string]any{admin.KeyAttachmentMaxMB: 7})
		require.Equal(t, http.StatusNoContent, res.StatusCode, string(body))
	})
}

// site_logo_url is written by the logo upload and delete alone. It accepted any
// https URL that the content security policy then blocked.
func TestSettingsPatch_SiteLogoURLIsReadonly(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	sess := adminSession(t, h)

	for _, v := range []any{
		"https://evil.example/logo.png", "/api/v1/logo?v=1", "", nil, 5,
		"javascript:alert(1)", "data:image/png;base64,AAAA", "file:///etc/passwd", "//evil.example/logo.png",
	} {
		res, body := sess.send(t, http.MethodPatch, "/api/v1/admin/settings", map[string]any{"site_logo_url": v})
		require.Equal(t, http.StatusBadRequest, res.StatusCode, "%v: %s", v, body)
		require.Equal(t, "readonly_setting", settingsErrorCode(t, body), "%v", v)
	}
	require.Empty(t, h.adminSvc.SiteLogoURL(ctx), "nothing was written")
}
