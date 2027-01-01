package server_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/pquerna/otp/totp"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/stretchr/testify/require"
)

const (
	// testIDP is an identity provider no test runs.
	testIDP = "https://idp.test"
	// samlTestEntityID is the entity ID in samlIDPMetadataXML.
	samlTestEntityID = "https://idp.testshib.org/idp/shibboleth"
)

// moveOIDC saves idp as the OIDC provider, as an administrator with a password.
func moveOIDC(t *testing.T, sess *session, idp *fakeOIDC, extra map[string]any) (*http.Response, string) {
	t.Helper()
	body := map[string]any{"enabled": true, "issuer_url": idp.issuer(), "client_id": idp.clientID, "client_secret": idp.clientSecret}
	for k, v := range extra {
		body[k] = v
	}
	res, raw := sess.send(t, http.MethodPut, "/api/v1/admin/oidc", body)
	return res, string(raw)
}

// A changed issuer is another provider. The save goes through and says how many
// people are linked at the old one; their subjects are nobody's at the new one, and
// their accounts are not linked to it until an administrator clears the old link.
func TestOIDCProviderChanged_NotLinkedAgainUntilCleared(t *testing.T) {
	oh, cleanup := newOIDCHarness(t)
	defer cleanup()
	ctx := context.Background()
	linked := createFederated(t, oh, "linked@test.local", user.RoleStaff, "shared-sub")
	from := oh.idp.issuer()

	next := newFakeOIDCTLS(t)
	sess := adminSession(t, oh.harness)
	res, body := moveOIDC(t, sess, next, nil)
	require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)
	require.Contains(t, body, "Accounts linked to another identity provider: 1.")

	oh.idp = next
	resp := oh.login(t, fakeOIDCClaims{Subject: "shared-sub", Email: "someone@test.local", EmailVerified: true, Name: "Someone"})
	require.Equal(t, "/", resp.Header.Get("Location"))
	who, ok := findUser(t, oh.harness, "someone@test.local")
	require.True(t, ok)
	require.NotEqual(t, linked.ID, who.ID)

	signIn := func() *http.Response {
		return oh.login(t, fakeOIDCClaims{Subject: "new-sub", Email: "linked@test.local", EmailVerified: true, Name: "Linked"})
	}
	requireLoginRefused(t, oh.harness, signIn(), "account_link_refused")
	kept, err := oh.userSvc.GetByIDAdmin(ctx, linked.ID)
	require.NoError(t, err)
	require.Equal(t, []string{from, "shared-sub"}, []string{kept.OIDCProvider, kept.OIDCSubject})

	res, raw := sess.send(t, http.MethodDelete, linksURL("oidc", from), nil)
	require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", raw)
	require.JSONEq(t, `{"cleared": 1, "kept": []}`, string(raw))

	require.Equal(t, "/", signIn().Header.Get("Location"))
	again, err := oh.userSvc.GetByIDAdmin(ctx, linked.ID)
	require.NoError(t, err)
	require.Equal(t, []string{next.issuer(), "new-sub"}, []string{again.OIDCProvider, again.OIDCSubject})
	require.Equal(t, user.RoleStaff, again.Role)
}

func linksURL(protocol, provider string) string {
	return "/api/v1/admin/" + protocol + "/links?provider=" + url.QueryEscape(provider)
}

// The same for SAML, an administrator with a password included: their password
// confirms a new NameID from the provider they are linked at, not a new provider.
func TestSAMLProviderChanged_NotLinkedAgain(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	idp := samlIdPFor(t, h)
	for _, id := range []uuid.UUID{h.staffID, h.adminID} {
		_, err := h.tx.Exec(`UPDATE users SET saml_provider = $2, saml_subject = $3 WHERE id = $1`, id, testIDP, "old-"+id.String())
		require.NoError(t, err)
	}
	for _, email := range []string{"staff@test.local", "admin@test.local"} {
		requireLoginRefused(t, h, samlComplete(t, h, idp, email, nil), "account_link_refused")
	}
}

// What clearing them all does, and what it must not.
func TestClearSSOLinks(t *testing.T) {
	type ids struct{ user, staff, other, running, saml, noPassword, deleted uuid.UUID }
	setup := func(t *testing.T) (*oidcHarness, ids) {
		oh, cleanup := newOIDCHarness(t)
		t.Cleanup(cleanup)
		add := func(role user.Role, password, provider, samlProvider string) uuid.UUID {
			in := user.CreateUserInput{Email: uuid.NewString() + "@test.local", DisplayName: "N", Role: role, Password: password}
			if provider != "" {
				in.OIDCProvider, in.OIDCSubject = provider, uuid.NewString()
			}
			if samlProvider != "" {
				in.SAMLProvider, in.SAMLSubject = samlProvider, uuid.NewString()
			}
			u, err := oh.userSvc.Create(context.Background(), in)
			require.NoError(t, err)
			return u.ID
		}
		x := ids{
			user: add(user.RoleUser, "", testIDP, ""), staff: add(user.RoleStaff, "", testIDP, testIDP),
			other: add(user.RoleUser, "", "https://third.test", ""), running: add(user.RoleUser, "", oh.idp.issuer(), ""),
			saml: add(user.RoleUser, "", "", testIDP), noPassword: add(user.RoleAdmin, "", testIDP, ""),
			deleted: add(user.RoleUser, "", testIDP, ""),
		}
		require.NoError(t, oh.userSvc.SoftDelete(context.Background(), x.deleted, nil))
		return oh, x
	}
	get := func(t *testing.T, oh *oidcHarness, id uuid.UUID) user.User {
		u, err := oh.userSvc.GetByIDAdmin(context.Background(), id)
		require.NoError(t, err)
		return u
	}

	t.Run("only that provider's links go, and not a passwordless administrator's", func(t *testing.T) {
		oh, x := setup(t)
		res, raw := adminSession(t, oh.harness).send(t, http.MethodDelete, linksURL("oidc", testIDP), nil)
		require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", raw)
		var got struct {
			Cleared int
			Kept    []string
		}
		require.NoError(t, json.Unmarshal(raw, &got))
		require.Equal(t, 2, got.Cleared)
		require.Equal(t, []string{get(t, oh, x.noPassword).Email}, got.Kept)

		for _, id := range []uuid.UUID{x.user, x.staff} {
			u := get(t, oh, id)
			require.Empty(t, u.OIDCSubject+u.OIDCProvider)
			require.Len(t, auditActionsOf(oh.entriesFor(t, "user", id), "sso_binding_cleared"), 1)
		}
		require.Equal(t, testIDP, get(t, oh, x.staff).SAMLProvider, "the other protocol's link stays")
		for _, id := range []uuid.UUID{x.other, x.running, x.noPassword, x.deleted} {
			require.NotEmpty(t, get(t, oh, id).OIDCSubject)
			require.Empty(t, auditActionsOf(oh.entriesFor(t, "user", id), "sso_binding_cleared"))
		}
		require.NotEmpty(t, get(t, oh, x.saml).SAMLSubject)
		all := auditActionsOf(oh.entriesFor(t, "setting", admin.SecuritySettingsEntityID), "sso_links_cleared")
		require.Len(t, all, 1)
		require.Equal(t, map[string]any{"auth": "oidc", "count": float64(2)}, all[0].After)
	})

	t.Run("never the provider in use, even with OIDC off", func(t *testing.T) {
		oh, x := setup(t)
		sess := adminSession(t, oh.harness)
		for _, enabled := range []bool{true, false} {
			require.NoError(t, oh.adminSvc.SetBool(context.Background(), admin.KeyOIDCEnabled, enabled))
			res, raw := sess.send(t, http.MethodDelete, linksURL("oidc", oh.idp.issuer()), nil)
			require.Equal(t, http.StatusConflict, res.StatusCode, "body: %s", raw)
			require.Equal(t, "provider_in_use", errorCodeOf(t, raw))
		}
		require.NotEmpty(t, get(t, oh, x.running).OIDCSubject)
	})

	t.Run("SAML set up but not running: nobody can say which is in use", func(t *testing.T) {
		oh, x := setup(t)
		require.NoError(t, oh.adminSvc.SetSAMLConfig(context.Background(), "https://idp.test/metadata", validSAMLCert, validSAMLKey))
		res, raw := adminSession(t, oh.harness).send(t, http.MethodDelete, linksURL("saml", testIDP), nil)
		require.Equal(t, http.StatusConflict, res.StatusCode, "body: %s", raw)
		require.Equal(t, "provider_unknown", errorCodeOf(t, raw))
		require.NotEmpty(t, get(t, oh, x.saml).SAMLSubject)
	})

	t.Run("SAML given up: its links can go", func(t *testing.T) {
		oh, x := setup(t)
		res, raw := adminSession(t, oh.harness).send(t, http.MethodDelete, linksURL("saml", testIDP), nil)
		require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", raw)
		require.Empty(t, get(t, oh, x.saml).SAMLSubject)
		require.NotEmpty(t, get(t, oh, x.staff).OIDCSubject)
	})

	t.Run("it asks every time, and an identity provider's word is not enough", func(t *testing.T) {
		oh, x := setup(t)
		for _, protocol := range []string{"saml", "oidc"} {
			for name, sd := range map[string]auth.SessionData{
				"confirmed five minutes ago": {ProvedAt: time.Now().Add(-5 * time.Minute)},
				"confirmed through SSO":      {ProvedAt: time.Now(), ProvedBySSO: true},
			} {
				sd.UserID, sd.Role, sd.MFAPassed = oh.adminID, user.RoleAdmin, true
				sess := &session{h: oh.harness, jar: cookiesFrom(oh.sessionCookieFor(t, sd))}
				res, raw := sess.send(t, http.MethodDelete, linksURL(protocol, testIDP), nil)
				require.Equal(t, http.StatusForbidden, res.StatusCode, "%s %s: %s", protocol, name, raw)
				require.Equal(t, "reauth_required", errorCodeOf(t, raw), name)
				require.NotEmpty(t, get(t, oh, x.user).OIDCSubject)

				res, raw = sess.send(t, http.MethodPost, "/api/v1/me/reauth", map[string]any{"password": "password"})
				require.Equal(t, http.StatusNoContent, res.StatusCode, "%s %s: %s", protocol, name, raw)
				res, raw = sess.send(t, http.MethodDelete, linksURL(protocol, "https://nobody.test"), nil)
				require.Equal(t, http.StatusOK, res.StatusCode, "%s, then the password: %s", name, raw)
			}
		}
	})
}

// The same provider under a new name keeps its people, in the save that renames it.
func TestOIDCProviderRenamed_KeepLinksFrom(t *testing.T) {
	oh, cleanup := newOIDCHarness(t)
	defer cleanup()
	u := createFederated(t, oh, "linked@test.local", user.RoleStaff, "the-sub")
	from := oh.idp.issuer()

	next := newFakeOIDCTLS(t)
	res, body := moveOIDC(t, adminSession(t, oh.harness), next, map[string]any{"keep_links_from": from})
	require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)
	require.NotContains(t, body, "another identity provider")

	oh.idp = next
	resp := oh.login(t, fakeOIDCClaims{Subject: "the-sub", Email: "linked@test.local", EmailVerified: true, Name: "Linked"})
	who, authed := whoami(t, oh.harness, resp.Cookies())
	require.True(t, authed)
	require.Equal(t, u.ID, who.ID)
}

// An administrator whose only way in is a link at the old provider is not left
// outside: the change is refused, and keeping the links makes it pass.
func TestOIDCProviderChanged_RefusedWhenNoAdministratorCouldSignIn(t *testing.T) {
	oh, cleanup := newOIDCHarness(t)
	defer cleanup()
	ctx := context.Background()
	sess := &session{h: oh.harness, jar: createOIDCAdmin(t, oh, "sole@test.local", "sole-sub")}
	require.NoError(t, oh.userSvc.SetRole(ctx, oh.adminID, user.RoleStaff, nil))
	from := oh.idp.issuer()

	next := newFakeOIDCTLS(t)
	res, body := moveOIDC(t, sess, next, nil)
	require.Equal(t, http.StatusBadRequest, res.StatusCode, "body: %s", body)
	require.Equal(t, from, oidcSettings(t, oh.adminSvc, ctx).IssuerURL, "nothing was saved")

	// Single sign-on is all this administrator has, so keeping the links takes
	// an authenticator code given here.
	res, body = moveOIDC(t, sess, next, map[string]any{"keep_links_from": from})
	require.Equal(t, http.StatusForbidden, res.StatusCode, "body: %s", body)

	u, err := oh.userSvc.GetByOIDCSubject(ctx, from, "sole-sub")
	require.NoError(t, err)
	code, err := totp.GenerateCode(setTOTP(t, ctx, oh.userStore, u.ID), time.Now())
	require.NoError(t, err)
	res, raw := sess.send(t, http.MethodPost, "/api/v1/auth/local/mfa/verify", map[string]any{"code": code})
	require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", raw)

	res, body = moveOIDC(t, sess, next, map[string]any{"keep_links_from": from})
	require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)
}

// A SAML link from before 1.3.0 carries its metadata's source until that metadata
// is loaded; then it is the provider's, and signs in.
func TestSAMLLinkFromBefore_IsNamedWhenTheProviderLoads(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	idp := samlIdPFor(t, h)
	_, err := h.tx.Exec(`UPDATE users SET saml_provider = $2, saml_subject = 'sso-staff@test.local' WHERE id = $1`,
		h.staffID, user.SAMLMetadataSource(idp.srv.URL, ""))
	require.NoError(t, err)

	require.NoError(t, h.srv.ReloadSAMLForTest(context.Background()))

	u, err := h.userSvc.GetByIDAdmin(context.Background(), h.staffID)
	require.NoError(t, err)
	require.Equal(t, h.srv.SSOProvidersForTest().SAML, u.SAMLProvider)
	res := samlComplete(t, h, idp, "staff@test.local", nil)
	require.Equal(t, "/", res.Header.Get("Location"))
	require.Empty(t, auditActionsOf(h.entriesFor(t, "user", h.staffID), "saml_relinked"), "the link itself was used")
}

// A SAML link made with an earlier provider is nobody's at the one that
// replaced it.
func TestSAMLProviderChanged_TheOldLinkIsNotUsed(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	samlIdPFor(t, h)
	setSAMLSubject(t, h, h.staffID, "sso-other@test.local")
	next := samlIdPFor(t, h) // another entity ID

	res := samlComplete(t, h, next, "other@test.local", nil)
	require.Equal(t, "/", res.Header.Get("Location"))
	who, ok := findUser(t, h, "other@test.local")
	require.True(t, ok)
	require.NotEqual(t, h.staffID, who.ID)
}

// GET /admin/oidc says who is linked where, and never answers null.
func TestGetOIDCConfig_Links(t *testing.T) {
	oh, cleanup := newOIDCHarness(t)
	defer cleanup()
	sess := adminSession(t, oh.harness)
	links := func() []user.SSOLinks {
		_, raw := sess.send(t, http.MethodGet, "/api/v1/admin/oidc", nil)
		var got struct {
			Links []user.SSOLinks `json:"links"`
		}
		require.NoError(t, json.Unmarshal([]byte(raw), &got))
		require.NotNil(t, got.Links)
		return got.Links
	}
	require.Empty(t, links())
	createFederated(t, oh, "linked@test.local", user.RoleStaff, "sub")
	require.Equal(t, []user.SSOLinks{{Provider: oh.idp.issuer(), Accounts: 1}}, links())
}
