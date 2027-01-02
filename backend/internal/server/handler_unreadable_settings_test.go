package server_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
)

// damage stores a value no security setting can decode.
func damage(t *testing.T, h *harness, keys ...string) {
	t.Helper()
	for _, k := range keys {
		_, err := h.tx.Exec(`INSERT INTO settings (key, value) VALUES ($1, '{}')
			ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value`, k)
		require.NoError(t, err)
	}
}

// With every security setting unreadable, an administrator in the state
// "server unlock" leaves (a temporary password and no second factor) signs in,
// enrols what is asked, and saves every setting again.
func TestSettings_UnreadableSecuritySettingsCanBeRepairedAfterUnlock(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	damage(t, h,
		admin.KeyMFAEnabled, admin.KeySAMLEnabled, admin.KeySAMLSignRequests,
		admin.KeySelfSignupEnabled, admin.KeyOpenRegistrationEnabled,
		admin.KeyMFAEnforcedRoles, admin.KeyPasskeyRequiredRoles,
		admin.KeyAllowedEmailDomains, admin.KeyTrustedNetworks,
		admin.KeyAttachmentAllowedTypes, admin.KeyAttachmentScanPolicy, admin.KeyAttachmentScanAddress,
		admin.KeyAPIKeyMaxLifetimeYears, admin.KeyPasswordRehashGraceDays)
	_, err := h.tx.ExecContext(ctx, `UPDATE users SET must_change_password = true WHERE id = $1`, h.adminID)
	require.NoError(t, err)

	s, got := loginAs(t, h, "admin@test.local")
	require.Equal(t, loginAnswer{PasskeyEnrollmentNeeded: true, PasswordChangeRequired: true}, got)
	res, body := s.send(t, http.MethodPatch, "/api/v1/me/password",
		map[string]any{"current_password": "password", "new_password": "a-brand-new-password"})
	require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", body)
	res, body = registerKey(t, s)
	keepLastCookies(s)
	require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)

	res, body = s.send(t, http.MethodGet, "/api/v1/admin/security-warnings", nil)
	require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)
	var warnings struct {
		Unreadable []struct {
			Key string `json:"key"`
		} `json:"unreadable_settings"`
	}
	require.NoError(t, json.Unmarshal(body, &warnings))
	require.Len(t, warnings.Unreadable, 14)

	// The settings page opens, and a save that concerns none of them goes through.
	res, body = s.send(t, http.MethodGet, "/api/v1/admin/settings", nil)
	require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)
	res, body = s.send(t, http.MethodPatch, "/api/v1/admin/settings", map[string]any{"sla_enabled": true})
	require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", body)

	res, body = s.send(t, http.MethodPatch, "/api/v1/admin/settings", map[string]any{
		"mfa_enabled": false, "saml_enabled": false, "saml_sign_requests": true,
		"self_signup_enabled": false, "open_registration_enabled": false,
		"mfa_enforced_roles": []string{}, "passkey_required_roles": []string{},
		"allowed_email_domains": []string{}, "trusted_networks": []string{},
		"attachment_allowed_types": []string{".pdf"}, "attachment_scan_policy": "off",
		"attachment_scan_address": "", "api_key_max_lifetime_years": 2, "password_rehash_grace_days": 30,
	})
	require.Less(t, res.StatusCode, http.StatusMultipleChoices, "body: %s", body)

	left, err := h.adminSvc.ListAll(ctx)
	require.NoError(t, err)
	for k, v := range left {
		_, bad := admin.InForce(k, v)
		require.False(t, bad, k)
	}
}

// "Save the values now enforced" PATCHes exactly the values the warnings mark
// saveable, and that save goes through. A setting the server keeps is never
// marked: the PATCH refuses it, which would take the rest down with it.
func TestSettings_SavingTheEnforcedValuesRepairs(t *testing.T) {
	type row struct {
		Key      string          `json:"key"`
		Value    json.RawMessage `json:"value"`
		Saveable bool            `json:"saveable"`
	}
	all := []string{
		admin.KeyMFAEnabled, admin.KeySAMLEnabled, admin.KeySAMLSignRequests, admin.KeyTicketScopeEnforced,
		admin.KeySelfSignupEnabled, admin.KeyOpenRegistrationEnabled,
		admin.KeyMFAEnforcedRoles, admin.KeyPasskeyRequiredRoles,
		admin.KeyAllowedEmailDomains, admin.KeyTrustedNetworks,
		admin.KeyAttachmentAllowedTypes, admin.KeyAttachmentScanPolicy, admin.KeyAttachmentScanAddress,
		admin.KeyAPIKeyMaxLifetimeYears, admin.KeyPasswordRehashGraceDays, admin.KeyPasswordRehashStartedAt,
	}
	for name, keys := range map[string][]string{
		"every setting":            all,
		"only the server-kept one": {admin.KeyPasswordRehashStartedAt},
	} {
		t.Run(name, func(t *testing.T) {
			h, cleanup := newHarness(t)
			defer cleanup()
			damage(t, h, keys...)

			s, got := loginAs(t, h, "admin@test.local")
			if got.PasskeyEnrollmentNeeded {
				res, body := registerKey(t, s)
				keepLastCookies(s)
				require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)
			}
			res, body := s.send(t, http.MethodGet, "/api/v1/admin/security-warnings", nil)
			require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)
			var warnings struct {
				Unreadable []row `json:"unreadable_settings"`
			}
			require.NoError(t, json.Unmarshal(body, &warnings))
			require.Len(t, warnings.Unreadable, len(keys))

			save := map[string]json.RawMessage{}
			for _, r := range warnings.Unreadable {
				if r.Saveable {
					save[r.Key] = r.Value
				}
			}
			require.NotContains(t, save, admin.KeyPasswordRehashStartedAt)
			if len(keys) == 1 {
				require.Empty(t, save, "no button to offer")
				return
			}
			// Nothing stands for "refuse" on the domain list and the scanner address.
			require.Len(t, save, len(keys)-3)
			res, body = s.send(t, http.MethodPatch, "/api/v1/admin/settings", save)
			require.Less(t, res.StatusCode, http.StatusMultipleChoices, "body: %s", body)

			// The domain list is still unreadable: nor does that stop the
			// single sign-on pages from saving.
			res, body = s.send(t, http.MethodPut, "/api/v1/admin/oidc", map[string]any{"enabled": false})
			require.Less(t, res.StatusCode, http.StatusMultipleChoices, "body: %s", body)
		})
	}
}
