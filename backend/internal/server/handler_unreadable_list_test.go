package server_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
)

// An unreadable list refuses what it decides, and an administrator can still
// read the settings and save the list again.
func TestSettings_UnreadableDomainListRefusesAndCanBeRepaired(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	sess := adminSession(t, h)
	ctx := context.Background()

	_, err := h.tx.Exec(`INSERT INTO settings (key, value) VALUES ($1, '"allowed.test"')
		ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value`, admin.KeyAllowedEmailDomains)
	require.NoError(t, err)

	res, body := sess.send(t, http.MethodGet, "/api/v1/admin/settings", nil)
	require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)

	res, body = sess.send(t, http.MethodGet, "/api/v1/auth/signup/status", nil)
	require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)
	require.Contains(t, string(body), `"restricted_by_domain_list":true`)

	// A save that does not touch the list is not held up by it.
	status, out := patchOneSetting(t, sess, "sla_enabled", true)
	require.Equal(t, http.StatusNoContent, status, out)

	for _, list := range [][]string{{"allowed.test"}, {}} {
		status, out = patchOneSetting(t, sess, admin.KeyAllowedEmailDomains, list)
		require.Less(t, status, http.StatusMultipleChoices, out)
		got, err := h.adminSvc.ReadAllowedEmailDomains(ctx)
		require.NoError(t, err)
		require.ElementsMatch(t, list, got)
	}
}

func TestSettings_UnreadableMFARolesCanBeSavedAgain(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	sess := adminSession(t, h)

	_, err := h.tx.Exec(`INSERT INTO settings (key, value) VALUES ($1, '"admin"')
		ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value`, admin.KeyMFAEnforcedRoles)
	require.NoError(t, err)

	status, out := patchOneSetting(t, sess, admin.KeyMFAEnforcedRoles, []string{"staff"})
	require.Equal(t, http.StatusNoContent, status, out)
	got, err := h.adminSvc.ReadMFAEnforcedRoles(context.Background())
	require.NoError(t, err)
	require.Equal(t, []string{"staff"}, got)
}
