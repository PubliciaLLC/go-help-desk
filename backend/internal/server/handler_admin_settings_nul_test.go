package server_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
)

// A NUL in any string of a settings PATCH, a list element included, is a 400
// that names the key and writes nothing. The column is jsonb, which cannot hold
// the character: 1.2 and the Beta answered 500, and the keys before the bad one
// were already written (J6). Secret keys are refused the same way.
func TestUpdateSettings_ANULInAnyStringIsRefusedWhole(t *testing.T) {
	cases := []struct {
		name string
		body map[string]any
		key  string
	}{
		{"site name", map[string]any{"site_name": "x\x00y"}, "site_name"},
		{"allowed domain list element", map[string]any{"allowed_email_domains": []string{"a.test", "x\x00y"}}, "allowed_email_domains"},
		{"reopen target status name", map[string]any{"reopen_target_status_name": "x\x00y"}, "reopen_target_status_name"},
		{"OIDC issuer URL", map[string]any{"oidc_issuer_url": "https://x\x00y"}, "oidc_issuer_url"},
		{"SAML certificate PEM", map[string]any{"saml_cert_pem": "x\x00y"}, "saml_cert_pem"},
		{"reputation key (secret)", map[string]any{"attachment_reputation_virustotal_key": "x\x00y"}, "attachment_reputation_virustotal_key"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h, cleanup := newHarness(t)
			defer cleanup()
			sess := signInAsAdmin(t, h)
			logs := captureSignInLog(t)

			res, body := sess.send(t, http.MethodPatch, "/api/v1/admin/settings", c.body)

			require.Equal(t, http.StatusBadRequest, res.StatusCode, "body: %s", body)
			var got struct {
				Error struct{ Code, Message string }
			}
			require.NoError(t, json.Unmarshal(body, &got))
			require.Equal(t, "bad_request", got.Error.Code)
			require.Contains(t, got.Error.Message, c.key)
			require.Contains(t, got.Error.Message, "must not contain a NUL character")
			require.NotContains(t, logs.String(), "level=ERROR")
		})
	}
}

// The keys written before a refused one stay unwritten: a request that holds a
// NUL changes nothing, the valid keys beside it included.
func TestUpdateSettings_ANULRefusesTheWholeBodyAndWritesNoKey(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	sess := signInAsAdmin(t, h)
	ctx := context.Background()
	res, body := sess.send(t, http.MethodPatch, "/api/v1/admin/settings", map[string]any{"ticket_prefix": "OLD"})
	require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", body)

	res, body = sess.send(t, http.MethodPatch, "/api/v1/admin/settings", map[string]any{
		"ticket_prefix": "ABC",
		"site_name":     "x\x00y",
	})

	require.Equal(t, http.StatusBadRequest, res.StatusCode, "body: %s", body)
	after, err := h.adminSvc.GetString(ctx, admin.KeyTicketPrefix)
	require.NoError(t, err)
	require.Equal(t, "OLD", after, "the valid key beside a refused one must not be written")
}

// PUT /admin/oidc refuses a NUL in its issuer, client id or secret before it
// saves anything (J6). Disabled, so no discovery is attempted.
func TestSaveOIDCConfig_ANULIsRefusedAndNothingIsSaved(t *testing.T) {
	for _, field := range []string{"issuer_url", "client_id", "client_secret"} {
		t.Run(field, func(t *testing.T) {
			h, cleanup := newHarness(t)
			defer cleanup()
			sess := signInAsAdmin(t, h)
			ctx := context.Background()
			before := h.adminSvc.GetOIDCConfig(ctx)
			logs := captureSignInLog(t)

			form := map[string]any{"enabled": false, "issuer_url": "https://idp.test", "client_id": "cid", "client_secret": ""}
			form[field] = "x\x00y"
			res, body := sess.send(t, http.MethodPut, "/api/v1/admin/oidc", form)

			require.Equal(t, http.StatusBadRequest, res.StatusCode, "body: %s", body)
			require.Contains(t, string(body), "bad_request")
			require.Equal(t, before, h.adminSvc.GetOIDCConfig(ctx), "a refused form must save nothing")
			require.NotContains(t, logs.String(), "level=ERROR")
		})
	}
}
