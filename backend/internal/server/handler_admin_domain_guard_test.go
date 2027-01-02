package server_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// Saving allowed_email_domains is guarded like the SSO settings (#300), now that
// the list applies to every SSO sign-in: a save that takes single sign-on from a
// non-exempt administrator warns, naming them, and a save that would leave no
// administrator able to sign in is refused. Before the write, so a refusal
// stores nothing.
func TestPatchSettings_AllowedDomainsWarnsOfExcludedAdministrators(t *testing.T) {
	type seed func(t *testing.T, h *harness)
	ssoAdmin := func(email string, exempt bool) seed {
		return func(t *testing.T, h *harness) {
			t.Helper()
			u, err := h.userSvc.Create(context.Background(), user.CreateUserInput{
				Email: email, DisplayName: "SSO Admin", Role: user.RoleAdmin, SAMLSubject: "sub-" + email, SAMLProvider: testIDP,
			})
			require.NoError(t, err)
			if exempt {
				_, err := h.tx.ExecContext(context.Background(), `UPDATE users SET domain_exempt = TRUE WHERE id = $1`, u.ID)
				require.NoError(t, err)
			}
		}
	}
	cases := []struct {
		name     string
		seed     seed
		list     []string
		wantCode int
		contains []string
	}{
		{"a non-exempt SSO administrator off the list is named, and has no password",
			ssoAdmin("sso-admin@other.example", false), []string{"corp.example"}, http.StatusOK,
			[]string{"sso-admin@other.example", "no password", "no longer be able to sign in"}},
		{"an exempt administrator is not named", ssoAdmin("sso-admin@other.example", true), []string{"corp.example"}, http.StatusNoContent, nil},
		{"an administrator with no subject is not named", func(*testing.T, *harness) {}, []string{"corp.example"}, http.StatusNoContent, nil},
		{"an empty list warns of nothing", ssoAdmin("sso-admin@other.example", false), []string{}, http.StatusNoContent, nil},
		{"an administrator on the list is not named", ssoAdmin("sso-admin@corp.example", false), []string{"corp.example"}, http.StatusNoContent, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h, cleanup := newHarness(t)
			defer cleanup()
			tc.seed(t, h)
			sess := &session{h: h}
			res, body := sess.send(t, http.MethodPost, "/api/v1/auth/local/login",
				map[string]any{"email": "admin@test.local", "password": "password"})
			require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)

			res, body = sess.send(t, http.MethodPatch, "/api/v1/admin/settings", map[string]any{"allowed_email_domains": tc.list})
			require.Equal(t, tc.wantCode, res.StatusCode, "body: %s", body)
			for _, want := range tc.contains {
				require.Contains(t, string(body), want)
			}
			got, err := h.adminSvc.ReadAllowedEmailDomains(context.Background())
			require.NoError(t, err)
			require.ElementsMatch(t, tc.list, got, "a warned save is stored")
		})
	}
}

// Every active administrator would be left unable to sign in: refused, and the
// list is not stored.
func TestPatchSettings_AllowedDomainsRefusedWhenEveryAdministratorIsStranded(t *testing.T) {
	oh, cleanup := newOIDCHarness(t)
	defer cleanup()
	ctx := context.Background()
	cookies := createOIDCAdmin(t, oh, "sole-sso-admin@other.example", "sole-sso-admin-sub")
	require.NoError(t, oh.userSvc.SetRole(ctx, oh.adminID, user.RoleStaff, nil))

	sess := &session{h: oh.harness, jar: cookies}
	res, body := sess.send(t, http.MethodPatch, "/api/v1/admin/settings",
		map[string]any{"allowed_email_domains": []string{"corp.example"}})
	require.Equal(t, http.StatusBadRequest, res.StatusCode, "body: %s", body)
	require.Contains(t, string(body), "no administrator able to sign in")
	got, err := oh.adminSvc.ReadAllowedEmailDomains(ctx)
	require.NoError(t, err)
	require.Empty(t, got, "the list is not stored")

	// An exempt administrator is a way in: the same save goes through.
	_, err = oh.tx.ExecContext(ctx, `UPDATE users SET domain_exempt = TRUE WHERE email = 'sole-sso-admin@other.example'`)
	require.NoError(t, err)
	res, body = sess.send(t, http.MethodPatch, "/api/v1/admin/settings",
		map[string]any{"allowed_email_domains": []string{"corp.example"}})
	require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", body)
}

// The stranding guard of the SSO keys counts the stored list: an SAML-only
// administrator the list already excludes is not a way in, so a save that leaves
// both providers up still names them.
func TestPatchSettings_SSOGuardCountsTheDomainList(t *testing.T) {
	oh, cleanup := newOIDCHarness(t)
	defer cleanup()
	ctx := context.Background()
	samlIdPFor(t, oh.harness)
	_, err := oh.userSvc.Create(ctx, user.CreateUserInput{
		Email: "saml-only@other.example", DisplayName: "SAML Only", Role: user.RoleAdmin,
		SAMLSubject: "saml-only-sub", SAMLProvider: orTestIDP(oh.srv.SSOProvidersForTest().SAML),
	})
	require.NoError(t, err)
	require.NoError(t, oh.adminSvc.SetRaw(ctx, admin.KeyAllowedEmailDomains, []byte(`["corp.example"]`)))

	sess := &session{h: oh.harness}
	res, body := sess.send(t, http.MethodPost, "/api/v1/auth/local/login",
		map[string]any{"email": "admin@test.local", "password": "password"})
	require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)

	res, body = sess.send(t, http.MethodPatch, "/api/v1/admin/settings", map[string]any{"oidc_enabled": true})
	require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)
	require.Contains(t, string(body), "saml-only@other.example")

	_, err = oh.tx.ExecContext(ctx, `UPDATE users SET domain_exempt = TRUE WHERE email = 'saml-only@other.example'`)
	require.NoError(t, err)
	res, body = sess.send(t, http.MethodPatch, "/api/v1/admin/settings", map[string]any{"oidc_enabled": true})
	require.Equal(t, http.StatusNoContent, res.StatusCode, "an exempt administrator is a way in; body: %s", body)
}
