package server_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
)

// Every setting the PATCH accepts is type-checked, not just the ones added
// since #420. These ten took whatever JSON they were sent: "false" as a string
// reads back as off, null reads back as off, a negative reopen window reads
// back as a window that has already closed, and the administrator is told 204.
// The write is refused whole and the stored value is left as it was.
// (site_logo_url is not here: it is read-only, and every value is refused for
// that reason, which TestSettingsPatch_SiteLogoURLIsReadonly asserts.)
func TestSettings_TheOlderKeysAreTypeChecked(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	sess := adminSession(t, h)

	cases := []struct {
		name string
		body map[string]any
	}{
		{"mfa_enabled as a string", map[string]any{"mfa_enabled": "true"}},
		{"mfa_enabled null", map[string]any{"mfa_enabled": nil}},
		{"ticket_scope_enforced as a number", map[string]any{"ticket_scope_enforced": 1}},
		{"sla_enabled as a string", map[string]any{"sla_enabled": "yes"}},
		{"self_signup_enabled null", map[string]any{"self_signup_enabled": nil}},
		{"open_registration_enabled as a string", map[string]any{"open_registration_enabled": "true"}},
		{"saml_enabled as an object", map[string]any{"saml_enabled": map[string]any{}}},
		{"reopen_window_days as a string", map[string]any{"reopen_window_days": "7"}},
		{"reopen_window_days null", map[string]any{"reopen_window_days": nil}},
		{"reopen_window_days negative", map[string]any{"reopen_window_days": -1}},
		{"mfa_enforced_roles as a string", map[string]any{"mfa_enforced_roles": "admin"}},
		{"mfa_enforced_roles with a non-string entry", map[string]any{"mfa_enforced_roles": []any{1}}},
		{"mfa_enforced_roles null", map[string]any{"mfa_enforced_roles": nil}},
		{"reopen_target_status_name as a number", map[string]any{"reopen_target_status_name": 5}},
		{"reopen_target_status_name null", map[string]any{"reopen_target_status_name": nil}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			before, err := h.adminSvc.ListAll(context.Background())
			require.NoError(t, err)

			res, body := sess.send(t, http.MethodPatch, "/api/v1/admin/settings", c.body)
			require.Equal(t, http.StatusBadRequest, res.StatusCode, "body: %s", body)

			after, err := h.adminSvc.ListAll(context.Background())
			require.NoError(t, err)
			for k := range c.body {
				require.Equal(t, string(before[k]), string(after[k]), "%s must be left as it was", k)
			}
		})
	}
}

// The other half: what the settings page really sends must still be accepted,
// or the check would break every save. (site_logo_url is not among them: since
// 1.3.0 only the logo upload writes it.)
func TestSettings_TheOlderKeysStillAcceptTheirRealValues(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	sess := adminSession(t, h)

	res, body := sess.send(t, http.MethodPatch, "/api/v1/admin/settings", map[string]any{
		"mfa_enabled":               false,
		"ticket_scope_enforced":     false,
		"sla_enabled":               true,
		"self_signup_enabled":       false,
		"open_registration_enabled": false,
		"saml_enabled":              false,
		"reopen_window_days":        0,
		"mfa_enforced_roles":        []string{"admin"},
		"reopen_target_status_name": "New",
	})
	require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", body)
}

// A value that is not a list of strings reads back as no list, which lets every
// domain sign in, so it is refused and the stored list stays in force. An empty
// list is the way to clear it.
func TestSettings_AllowedEmailDomainsRefusesAWrongType(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	sess := adminSession(t, h)
	ctx := context.Background()

	save := func(v any) (int, []byte) {
		res, body := sess.send(t, http.MethodPatch, "/api/v1/admin/settings", map[string]any{"allowed_email_domains": v})
		return res.StatusCode, body
	}
	status, body := save([]string{"allowed.test"})
	require.Equal(t, http.StatusNoContent, status, "body: %s", body)

	const wrongType = "invalid input: allowed_email_domains has the wrong type"
	cases := []struct {
		name    string
		value   any
		message string
	}{
		{"null", nil, "invalid input: allowed_email_domains must not be null"},
		{"a string", "allowed.test", wrongType},
		{"an object", map[string]any{"0": "allowed.test"}, wrongType},
		{"a number", 5, wrongType},
		{"a list with a number in it", []any{"allowed.test", 5}, wrongType},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			status, body := save(c.value)
			require.Equal(t, http.StatusBadRequest, status, "body: %s", body)
			var got struct {
				Error struct{ Code, Message string }
			}
			require.NoError(t, json.Unmarshal(body, &got))
			require.Equal(t, "bad_request", got.Error.Code)
			require.Equal(t, c.message, got.Error.Message)

			domains, err := h.adminSvc.ReadAllowedEmailDomains(ctx)
			require.NoError(t, err)
			require.Equal(t, []string{"allowed.test"}, domains, "the list stays in force")
		})
	}

	status, body = save([]string{})
	require.Equal(t, http.StatusNoContent, status, "body: %s", body)
	domains, err := h.adminSvc.ReadAllowedEmailDomains(ctx)
	require.NoError(t, err)
	require.Empty(t, domains, "an empty list clears the restriction")
}

func patchOneSetting(t *testing.T, sess *session, key string, value any) (int, string) {
	t.Helper()
	res, body := sess.send(t, http.MethodPatch, "/api/v1/admin/settings", map[string]any{key: value})
	return res.StatusCode, string(body)
}

// A misspelt role used to answer 204 and enforce MFA on nobody.
func TestSettingsPatch_MFAEnforcedRoleNames(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	sess := adminSession(t, h)

	code, body := patchOneSetting(t, sess, admin.KeyMFAEnforcedRoles, []string{"staff", "admin"})
	require.Equal(t, http.StatusNoContent, code, body)

	code, body = patchOneSetting(t, sess, admin.KeyMFAEnforcedRoles, []string{"Staff"})
	require.Equal(t, http.StatusBadRequest, code, body)
	require.Contains(t, body, "mfa_enforced_roles may only list admin, staff or user")
	roles, err := h.adminSvc.ReadMFAEnforcedRoles(ctx)
	require.NoError(t, err)
	require.Equal(t, []string{"staff", "admin"}, roles)

	code, body = patchOneSetting(t, sess, admin.KeyMFAEnforcedRoles, []string{})
	require.Equal(t, http.StatusNoContent, code, body)

	// A name already stored is accepted: the settings page sends it back.
	require.NoError(t, h.adminSvc.SetRaw(ctx, admin.KeyMFAEnforcedRoles, []byte(`["amdin"]`)))
	code, body = patchOneSetting(t, sess, admin.KeyMFAEnforcedRoles, []string{"amdin", "staff"})
	require.Equal(t, http.StatusNoContent, code, body)
	code, body = patchOneSetting(t, sess, admin.KeyMFAEnforcedRoles, []string{"amdin", "Staff"})
	require.Equal(t, http.StatusBadRequest, code, body)
}

// Guard for the next setting: every setting a client may write refuses a value
// of the wrong shape.
func TestSettingsPatch_EveryKeyRefusesAnObject(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	sess := adminSession(t, h)
	for _, key := range admin.KnownKeys() {
		if admin.IsServerKeptKey(key) {
			continue
		}
		t.Run(key, func(t *testing.T) {
			code, body := patchOneSetting(t, sess, key, map[string]any{"a": 1})
			require.Equal(t, http.StatusBadRequest, code, body)
		})
	}
}

// These read back as empty when stored as null. "" is how to clear them.
func TestSettingsPatch_TextSettingsRefuseNull(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	sess := adminSession(t, h)
	for _, key := range []string{
		admin.KeySiteName, admin.KeyOIDCRedirectURL, admin.KeyAttachmentReputationVirusTotalKey,
		admin.KeyAttachmentReputationMetaDefenderKey, admin.KeyAttachmentReputationPolySwarmKey,
	} {
		t.Run(key, func(t *testing.T) {
			code, body := patchOneSetting(t, sess, key, nil)
			require.Equal(t, http.StatusBadRequest, code, body)
			code, body = patchOneSetting(t, sess, key, "")
			require.Equal(t, http.StatusNoContent, code, body)
		})
	}
}
