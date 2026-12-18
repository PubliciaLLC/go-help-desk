package server_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// The callback judged the token's address against the allowed-domain list before
// it knew who the subject was, so an administrator exempted from the list was
// refused there although the upsert would have admitted them. It now asks the
// account the subject is bound to. The order of refusals for everyone else is
// what it was: domain_not_allowed comes before saml_required.
func TestOIDCCallback_ExemptAdministratorPassesThePreCheck(t *testing.T) {
	oh, cleanup := newOIDCHarness(t)
	defer cleanup()
	ctx := context.Background()
	require.NoError(t, oh.adminSvc.SetRaw(ctx, admin.KeyAllowedEmailDomains, []byte(`["elsewhere.example"]`)))
	require.NoError(t, oh.adminSvc.SetSAMLEnabled(ctx, true))

	exempt := createFederated(t, oh, "boss@test.local", user.RoleAdmin, "boss-sub")
	_, err := oh.tx.ExecContext(ctx, `UPDATE users SET domain_exempt = TRUE WHERE id = $1`, exempt.ID)
	require.NoError(t, err)
	createFederated(t, oh, "plain@test.local", user.RoleAdmin, "plain-sub")

	t.Run("exempt administrator, a verified off-list address", func(t *testing.T) {
		resp := oh.login(t, fakeOIDCClaims{Subject: "boss-sub", Email: "boss@test.local", EmailVerified: true, Name: "Boss"})
		require.Equal(t, http.StatusSeeOther, resp.StatusCode)
		require.Equal(t, "/", resp.Header.Get("Location"))
		_, authed := whoami(t, oh.harness, resp.Cookies())
		require.True(t, authed)
	})

	t.Run("administrator who is not exempt", func(t *testing.T) {
		resp := oh.login(t, fakeOIDCClaims{Subject: "plain-sub", Email: "plain@test.local", EmailVerified: true, Name: "Plain"})
		requireLoginRefused(t, oh.harness, resp, "domain_not_allowed")
	})

	t.Run("an unknown subject at the exempt administrator's address", func(t *testing.T) {
		resp := oh.login(t, fakeOIDCClaims{Subject: "stranger-sub", Email: "boss@test.local", EmailVerified: true, Name: "Stranger"})
		requireLoginRefused(t, oh.harness, resp, "domain_not_allowed")
	})
}
