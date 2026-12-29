package server_test

import (
	"context"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
)

const securitySettingsChanged = "security_settings_changed"

func securityEntries(t *testing.T, h *harness) []audit.Entry {
	t.Helper()
	pg, err := h.auditStore.Search(context.Background(), audit.Filter{EntityType: "setting", Action: securitySettingsChanged}, 50, 0)
	require.NoError(t, err)
	return pg.Entries
}

// rawAuditRows is every stored security-settings row as text, not as the API
// renders it, so a value written and merely redacted on the way out shows up.
func rawAuditRows(t *testing.T, h *harness) string {
	t.Helper()
	var all string
	require.NoError(t, h.tx.QueryRowContext(context.Background(),
		`SELECT coalesce(string_agg(audit_log::text, E'\n'), '') FROM audit_log WHERE action = $1`,
		securitySettingsChanged).Scan(&all))
	return all
}

func TestSecuritySettingsAudit_Patch(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	sess := adminSession(t, h)

	res, body := sess.send(t, http.MethodPatch, "/api/v1/admin/settings",
		map[string]any{admin.KeyAuditRetentionDays: 30, admin.KeySiteName: "Audited"})
	require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", body)

	es := securityEntries(t, h)
	require.Len(t, es, 1)
	require.NotNil(t, es[0].ActorID)
	require.Equal(t, h.adminID, *es[0].ActorID)
	require.Nil(t, es[0].Before)
	require.Equal(t, map[string]any{"changed_settings": "audit_retention_days"}, es[0].After)

	// The admin view shows the names, and searching for one finds the entry.
	// Change details are searched only inside a date range.
	rng := "&from=" + url.QueryEscape(time.Now().Add(-time.Hour).Format(time.RFC3339)) +
		"&to=" + url.QueryEscape(time.Now().Add(time.Hour).Format(time.RFC3339))
	for _, path := range []string{
		"/api/v1/admin/audit?action=" + securitySettingsChanged,
		"/api/v1/admin/audit?q=audit_retention_days" + rng,
	} {
		r := h.doAsAdmin(t, http.MethodGet, path, nil)
		require.Equal(t, http.StatusOK, r.StatusCode, path)
		var page struct {
			Entries []struct {
				Action string         `json:"action"`
				After  map[string]any `json:"after"`
			} `json:"entries"`
		}
		decodeJSON(t, r, &page)
		r.Body.Close()
		require.Len(t, page.Entries, 1, path)
		require.Equal(t, securitySettingsChanged, page.Entries[0].Action, path)
		require.Equal(t, "audit_retention_days", page.Entries[0].After["changed_settings"], path)
	}

	// The same value again changes nothing, so it records nothing.
	res, body = sess.send(t, http.MethodPatch, "/api/v1/admin/settings",
		map[string]any{admin.KeyAuditRetentionDays: 30})
	require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", body)
	require.Len(t, securityEntries(t, h), 1)
}

// A secret is named and never written, old value or new, through any door.
func TestSecuritySettingsAudit_SecretValuesNeverStored(t *testing.T) {
	idp := newFakeSAMLIdP(t)
	cases := []struct {
		name, method, path, key, old, new string
		body                              map[string]any
		want                              int
	}{
		{name: "PATCH settings", method: http.MethodPatch, path: "/api/v1/admin/settings",
			key: admin.KeyOIDCClientSecret, old: "old-oidc-sekrit", new: "new-oidc-sekrit",
			body: map[string]any{admin.KeyOIDCClientSecret: "new-oidc-sekrit"}, want: http.StatusNoContent},
		{name: "PUT oidc", method: http.MethodPut, path: "/api/v1/admin/oidc",
			key: admin.KeyOIDCClientSecret, old: "old-oidc-sekrit", new: "new-oidc-sekrit",
			body: map[string]any{"enabled": false, "issuer_url": "https://idp.example.com", "client_id": "audited", "client_secret": "new-oidc-sekrit"},
			want: http.StatusOK},
		{name: "PUT saml", method: http.MethodPut, path: "/api/v1/admin/saml",
			key: admin.KeySAMLKeyPEM, old: "old-saml-sekrit", new: validSAMLKey,
			body: map[string]any{"metadata_url": idp.URL, "cert_pem": validSAMLCert, "key_pem": validSAMLKey},
			want: http.StatusNoContent},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h, cleanup := newHarness(t)
			defer cleanup()
			require.NoError(t, h.adminSvc.SetString(context.Background(), tc.key, tc.old))
			sess := signInAsAdmin(t, h)

			res, body := sess.send(t, tc.method, tc.path, tc.body)
			require.Equal(t, tc.want, res.StatusCode, "body: %s", body)

			es := securityEntries(t, h)
			require.Len(t, es, 1)
			require.Equal(t, h.adminID, *es[0].ActorID)
			require.Contains(t, es[0].After["changed_settings"], tc.key)

			raw := rawAuditRows(t, h)
			require.Contains(t, raw, tc.key)
			require.NotContains(t, raw, tc.old)
			require.NotContains(t, raw, tc.new)
			// A PEM is stored with its newlines escaped; check a line of the body too.
			require.NotContains(t, raw, "PRIVATE KEY")
		})
	}
}
