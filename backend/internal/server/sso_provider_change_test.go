package server_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/pquerna/otp/totp"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/adminstore"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

const otherProviderCount = "Accounts linked to another identity provider: 1."

func samlLinkOf(t *testing.T, h *harness, id uuid.UUID) []string {
	t.Helper()
	u, err := h.userSvc.GetByIDAdmin(context.Background(), id)
	require.NoError(t, err)
	return []string{u.SAMLProvider, u.SAMLSubject}
}

func setSAMLLink(t *testing.T, h *harness, id uuid.UUID, provider, subject string) {
	t.Helper()
	_, err := h.tx.ExecContext(context.Background(),
		`UPDATE users SET saml_provider = $2, saml_subject = $3 WHERE id = $1`, id, provider, subject)
	require.NoError(t, err)
}

// The assertion was made by the provider configured then; the hand-over happens
// after another one took its place.
func TestSAMLProviderChanged_SignInFinishedAfterwardsIsRefused(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	idp := samlIdPFor(t, h)
	token := samlHandover(t, h, idp, "staff@test.local", nil)
	samlIdPFor(t, h) // another entity ID

	res := h.rawGet(t, "/api/v1/auth/saml/complete", []*http.Cookie{token})
	res.Body.Close()
	require.Equal(t, "/login?error=sso_session_used", res.Header.Get("Location"))
	require.Equal(t, []string{"", ""}, samlLinkOf(t, h, h.staffID))
}

// PATCH /admin/settings warns as the two provider forms do.
func TestPatchSettings_ProviderChangeWarns(t *testing.T) {
	t.Run("oidc", func(t *testing.T) {
		oh, cleanup := newOIDCHarness(t)
		defer cleanup()
		createFederated(t, oh, "linked@test.local", user.RoleStaff, "sub")
		next := newFakeOIDCTLS(t)

		res, body := adminSession(t, oh.harness).send(t, http.MethodPatch, "/api/v1/admin/settings",
			map[string]any{"oidc_issuer_url": next.issuer()})
		require.Contains(t, warningOf(t, res.StatusCode, body), otherProviderCount)
	})
	t.Run("saml", func(t *testing.T) {
		h, cleanup := newHarness(t)
		defer cleanup()
		sess := adminSession(t, h)
		loadSAML(t, h, sess)
		setSAMLSubject(t, h, h.staffID, "sub")
		next := newFakeIdP(t, h.cfgBaseURL()+"/api/v1/auth/saml/acs")

		res, body := sess.send(t, http.MethodPatch, "/api/v1/admin/settings",
			map[string]any{"saml_metadata_url": next.srv.URL})
		require.Contains(t, warningOf(t, res.StatusCode, body), otherProviderCount)
	})
}

// A save that keeps the provider says nothing, whatever is left from earlier ones.
func TestProviderUnchanged_NoWarning(t *testing.T) {
	oh, cleanup := newOIDCHarness(t)
	defer cleanup()
	_, err := oh.userSvc.Create(context.Background(), user.CreateUserInput{
		Email: "old@test.local", DisplayName: "Old", Role: user.RoleStaff,
		OIDCProvider: testIDP, OIDCSubject: "sub",
	})
	require.NoError(t, err)
	sess := adminSession(t, oh.harness)

	res, body := moveOIDC(t, sess, oh.idp, nil)
	require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)
	require.NotContains(t, body, "another identity provider")

	res, raw := sess.send(t, http.MethodPatch, "/api/v1/admin/settings", map[string]any{"oidc_client_id": "renamed-client"})
	require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", raw)
}

// noKeepingWrite fails the write that saves a configuration and moves its links.
type noKeepingWrite struct{ *adminstore.Store }

func (noKeepingWrite) SetManyKeepingLinks(context.Context, map[string][]byte, *audit.Entry, admin.LinksKept, audit.Entry) error {
	return errSettingsFault
}

func TestSAMLProviderRenamed_KeepLinksFrom(t *testing.T) {
	setup := func(t *testing.T) (*harness, *session, *fakeIdP, string) {
		h, cleanup := newHarness(t)
		t.Cleanup(cleanup)
		sess := adminSession(t, h)
		loadSAML(t, h, sess)
		from := h.srv.SSOProvidersForTest().SAML
		setSAMLLink(t, h, h.staffID, from, "sso-staff@test.local")
		return h, sess, newFakeIdP(t, h.cfgBaseURL()+"/api/v1/auth/saml/acs"), from
	}
	rename := func(t *testing.T, sess *session, next *fakeIdP, from string) (*http.Response, []byte) {
		return sess.send(t, http.MethodPut, "/api/v1/admin/saml",
			map[string]any{"metadata_url": next.srv.URL, "keep_links_from": from})
	}

	t.Run("the links follow and sign in", func(t *testing.T) {
		h, sess, next, from := setup(t)
		res, body := rename(t, sess, next, from)
		require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", body)

		to := next.idp.MetadataURL.String()
		require.Equal(t, []string{to, "sso-staff@test.local"}, samlLinkOf(t, h, h.staffID))
		kept := auditActionsOf(h.entriesFor(t, "setting", admin.SecuritySettingsEntityID), "sso_links_kept")
		require.Len(t, kept, 1)
		require.Equal(t, map[string]any{"auth": "saml", "count": float64(1)}, kept[0].After)
		require.Equal(t, "/", samlComplete(t, h, next, "staff@test.local", nil).Header.Get("Location"))
	})

	t.Run("a subject already linked at the new name stays where it was", func(t *testing.T) {
		h, sess, next, from := setup(t)
		to := next.idp.MetadataURL.String()
		setSAMLLink(t, h, h.adminID, to, "sso-staff@test.local")

		res, body := rename(t, sess, next, from)
		require.Contains(t, warningOf(t, res.StatusCode, body), otherProviderCount)
		require.Equal(t, []string{from, "sso-staff@test.local"}, samlLinkOf(t, h, h.staffID))
		require.Equal(t, []string{to, "sso-staff@test.local"}, samlLinkOf(t, h, h.adminID))
	})

	t.Run("a save that fails moves nothing", func(t *testing.T) {
		h, sess, next, from := setup(t)
		store := adminstore.New(h.q).WithKey(harnessAtRestKey(t))
		h.srv.SetAdminServiceForTest(admin.NewService(noKeepingWrite{store}))

		res, body := rename(t, sess, next, from)
		require.Equal(t, http.StatusInternalServerError, res.StatusCode, "body: %s", body)
		require.Equal(t, []string{from, "sso-staff@test.local"}, samlLinkOf(t, h, h.staffID))
		require.Equal(t, from, h.srv.SSOProvidersForTest().SAML)
	})
}

// "Confirm it's you" does not send a person to a provider their link is not at.
func TestReauthMethods_LinkAtAnotherProvider(t *testing.T) {
	oh, cleanup := newOIDCHarness(t)
	defer cleanup()
	u, err := oh.userSvc.Create(context.Background(), user.CreateUserInput{
		Email: "old@test.local", DisplayName: "Old", Role: user.RoleStaff,
		OIDCProvider: testIDP, OIDCSubject: "sub",
	})
	require.NoError(t, err)
	require.Equal(t, []string{}, reauthMethods(t, meBody(t, oh.sessionFor(t, u.ID, user.RoleStaff))))
}

// Signed in through single sign-on, then an authenticator code: a proof given
// here, which clearing links accepts.
func TestClearSSOLinks_CodeAfterSSOSignInIsAProof(t *testing.T) {
	oh, cleanup := newOIDCHarness(t)
	defer cleanup()
	ctx := context.Background()
	sess := &session{h: oh.harness, jar: createOIDCAdmin(t, oh, "sso-admin@test.local", "sso-admin-sub")}
	u, err := oh.userSvc.GetByOIDCSubject(ctx, oh.idp.issuer(), "sso-admin-sub")
	require.NoError(t, err)
	secret := setTOTP(t, ctx, oh.userStore, u.ID)

	res, raw := sess.send(t, http.MethodDelete, linksURL("oidc", testIDP), nil)
	require.Equal(t, http.StatusForbidden, res.StatusCode, "body: %s", raw)
	require.Equal(t, "reauth_required", errorCodeOf(t, raw))

	code, err := totp.GenerateCode(secret, time.Now())
	require.NoError(t, err)
	res, raw = sess.send(t, http.MethodPost, "/api/v1/auth/local/mfa/verify", map[string]any{"code": code})
	require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", raw)

	res, raw = sess.send(t, http.MethodDelete, linksURL("oidc", testIDP), nil)
	require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", raw)
}

// Keeping a renamed provider's links decides who the next sign-in becomes, so it
// asks what clearing them asks, before anything is built: the configurations
// here would not load, and the answer is still about the proof.
func TestKeepLinksFrom_NeedsAProofGivenHere(t *testing.T) {
	oh, cleanup := newOIDCHarness(t)
	defer cleanup()
	createFederated(t, oh, "linked@test.local", user.RoleStaff, "sub")
	bodies := map[string]map[string]any{
		"/api/v1/admin/oidc": {"enabled": true, "issuer_url": "https://nobody.invalid", "client_id": "c", "client_secret": "s", "keep_links_from": oh.idp.issuer()},
		"/api/v1/admin/saml": {"metadata_url": "https://nobody.invalid/metadata", "keep_links_from": testIDP},
	}
	for name, sd := range map[string]auth.SessionData{
		"confirmed five minutes ago": {ProvedAt: time.Now().Add(-5 * time.Minute)},
		"confirmed through SSO":      {ProvedAt: time.Now(), ProvedBySSO: true},
	} {
		sd.UserID, sd.Role, sd.MFAPassed = oh.adminID, user.RoleAdmin, true
		sess := &session{h: oh.harness, jar: cookiesFrom(oh.sessionCookieFor(t, sd))}
		for path, body := range bodies {
			res, raw := sess.send(t, http.MethodPut, path, body)
			require.Equal(t, http.StatusForbidden, res.StatusCode, "%s %s: %s", name, path, raw)
			require.Equal(t, "reauth_required", errorCodeOf(t, raw), "%s %s", name, path)
		}
	}
	require.NotEqual(t, "https://nobody.invalid", oidcSettings(t, oh.adminSvc, context.Background()).IssuerURL)
}
