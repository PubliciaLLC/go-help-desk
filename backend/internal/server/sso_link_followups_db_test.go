package server_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// PUT /admin/saml names the links made under its metadata source, and loads
// also when one of their subjects is already held at the entity ID.
func TestSaveSAMLConfig_NamesTheLinksOfItsSource(t *testing.T) {
	for name, collide := range map[string]bool{"every subject free": false, "a subject already at the entity ID": true} {
		t.Run(name, func(t *testing.T) {
			h, cleanup := newHarness(t)
			defer cleanup()
			idp := newFakeIdP(t, h.cfgBaseURL()+"/api/v1/auth/saml/acs")
			source, entity := user.SAMLMetadataSource(idp.srv.URL, ""), idp.idp.MetadataURL.String()
			setSAMLLink(t, h, h.staffID, source, "dup")
			want := entity
			if collide {
				setSAMLLink(t, h, h.adminID, entity, "dup")
				want = source
			}

			res, body := adminSession(t, h).send(t, http.MethodPut, "/api/v1/admin/saml",
				map[string]any{"metadata_url": idp.srv.URL, "cert_pem": validSAMLCert, "key_pem": validSAMLKey})

			require.Contains(t, []int{http.StatusOK, http.StatusNoContent}, res.StatusCode, "body: %s", body)
			require.Equal(t, entity, h.srv.SSOProvidersForTest().SAML, "SAML is loaded")
			require.Equal(t, []string{want, "dup"}, samlLinkOf(t, h, h.staffID))
		})
	}
}

// localSession is a session whose proof was given here, just now.
func localSession(t *testing.T, h *harness, u user.User) *session {
	t.Helper()
	sd := auth.SessionData{UserID: u.ID, Role: u.Role, MFAPassed: true}
	return &session{h: h, jar: cookiesFrom(h.sessionCookieFor(t, sd))}
}

// soleAdmin makes in the only active administrator.
func soleAdmin(t *testing.T, h *harness, in user.CreateUserInput) user.User {
	t.Helper()
	ctx := context.Background()
	in.Email, in.DisplayName, in.Role = "sole@test.local", "Sole", user.RoleAdmin
	u, err := h.userSvc.Create(ctx, in)
	require.NoError(t, err)
	require.NoError(t, h.userSvc.SetRole(ctx, h.adminID, user.RoleStaff, nil))
	return u
}

// A change of provider that would leave the only administrator without a way in
// is refused: through PATCH /admin/settings, and with keep_links_from when the
// new name already has the administrator's subject.
func TestProviderChange_NeverStrandsTheOnlyAdministrator(t *testing.T) {
	for _, keep := range []bool{false, true} {
		name := map[bool]string{false: "PATCH settings", true: "keep_links_from with the subject taken"}[keep]
		t.Run("oidc "+name, func(t *testing.T) {
			oh, cleanup := newOIDCHarness(t)
			defer cleanup()
			ctx := context.Background()
			from, next := oh.idp.issuer(), newFakeOIDCTLS(t)
			u := soleAdmin(t, oh.harness, user.CreateUserInput{OIDCProvider: from, OIDCSubject: "dup"})
			sess := localSession(t, oh.harness, u)

			var res *http.Response
			var body string
			if keep {
				_, err := oh.userSvc.Create(ctx, user.CreateUserInput{Email: "other@test.local", DisplayName: "Other",
					Role: user.RoleStaff, OIDCProvider: next.issuer(), OIDCSubject: "dup"})
				require.NoError(t, err)
				res, body = moveOIDC(t, sess, next, map[string]any{"keep_links_from": from})
			} else {
				var raw []byte
				res, raw = sess.send(t, http.MethodPatch, "/api/v1/admin/settings", map[string]any{"oidc_issuer_url": next.issuer()})
				body = string(raw)
			}

			require.Equal(t, http.StatusBadRequest, res.StatusCode, "body: %s", body)
			require.Equal(t, from, oidcSettings(t, oh.adminSvc, ctx).IssuerURL, "nothing was saved")
		})
		t.Run("saml "+name, func(t *testing.T) {
			h, cleanup := newHarness(t)
			defer cleanup()
			loadSAML(t, h, adminSession(t, h))
			from := h.srv.SSOProvidersForTest().SAML
			next := newFakeIdP(t, h.cfgBaseURL()+"/api/v1/auth/saml/acs")
			u := soleAdmin(t, h, user.CreateUserInput{SAMLProvider: from, SAMLSubject: "dup"})
			sess := localSession(t, h, u)

			method, path, in := http.MethodPatch, "/api/v1/admin/settings", map[string]any{"saml_metadata_url": next.srv.URL}
			if keep {
				setSAMLLink(t, h, h.staffID, next.idp.MetadataURL.String(), "dup")
				method, path, in = http.MethodPut, "/api/v1/admin/saml", map[string]any{"metadata_url": next.srv.URL, "keep_links_from": from}
			}
			res, body := sess.send(t, method, path, in)

			require.Equal(t, http.StatusBadRequest, res.StatusCode, "body: %s", body)
			require.Equal(t, from, h.srv.SSOProvidersForTest().SAML)
			require.Equal(t, []string{from, "dup"}, samlLinkOf(t, h, u.ID))
		})
	}
}
