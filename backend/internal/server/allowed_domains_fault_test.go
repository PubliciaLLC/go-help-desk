package server_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// The allowed-domain list is read at every decision it applies to. A list that
// cannot be read refuses the decision (or keeps the copy as a copy): it is
// never taken as "unrestricted" (F7).

// TestResetPassword_AnUnreadableDomainListKeepsTheCopy: the reset itself
// succeeds with its usual answer; the copy stays an email-only copy and the
// conversion failure is logged at ERROR.
func TestResetPassword_AnUnreadableDomainListKeepsTheCopy(t *testing.T) {
	h, cleanup := harnessWithEmail(t)
	defer cleanup()
	ctx := context.Background()
	const addr = "reset-domains@test.local"
	require.NoError(t, h.adminSvc.SetRaw(ctx, admin.KeyAllowedEmailDomains, []byte(`["test.local"]`)))
	_, row := emailOnlyCopy(t, h, addr)
	_, err := h.userSvc.Create(ctx, user.CreateUserInput{Email: addr, DisplayName: "Reset", Role: user.RoleUser, Password: "the-old-password"})
	require.NoError(t, err)

	status, _ := forgot(t, h, addr)
	require.Equal(t, http.StatusAccepted, status)
	logs := captureLog(t)
	failRead(t, h, admin.KeyAllowedEmailDomains)
	res, body := resetPassword(t, h, h.resetMail.latest(t).token, "a-chosen-new-password")
	require.Equal(t, http.StatusNoContent, res.StatusCode, body)

	require.False(t, copyAccount(t, h, row).Valid, "the copy is not converted while the list is unreadable")
	require.Contains(t, logs.String(), "copy conversion failed")
	require.Contains(t, logs.String(), "level=ERROR")
}

// TestOIDC_AnUnreadableDomainListRefusesTheSignIn: the browser is sent to
// internal_error, and no account is provisioned for the new address.
func TestOIDC_AnUnreadableDomainListRefusesTheSignIn(t *testing.T) {
	oh, cleanup := newOIDCHarness(t)
	defer cleanup()
	require.NoError(t, oh.adminSvc.SetRaw(context.Background(), admin.KeyAllowedEmailDomains, []byte(`["test.local"]`)))

	ok := oh.login(t, fakeOIDCClaims{Subject: "dom-ok", Email: "dom-ok@test.local", EmailVerified: true, Name: "Dom"})
	ok.Body.Close()
	require.NotContains(t, ok.Header.Get("Location"), "error=", "the list readable: an allowed address signs in")

	failRead(t, oh.harness, admin.KeyAllowedEmailDomains)
	resp := oh.login(t, fakeOIDCClaims{Subject: "dom-sub", Email: "dom@test.local", EmailVerified: true, Name: "Dom"})
	resp.Body.Close()
	require.Contains(t, resp.Header.Get("Location"), "/login?error=internal_error")
	_, exists := findUser(t, oh.harness, "dom@test.local")
	require.False(t, exists, "no account is provisioned while the list cannot be read")
	requireNoSignIn(t, oh.harness, resp)
}

// TestSAML_AnUnreadableDomainListRefusesProvisioning: the sign-in ends at the
// login page's internal_error and provisions nothing.
func TestSAML_AnUnreadableDomainListRefusesProvisioning(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	idp := newFakeIdP(t, h.cfgBaseURL()+"/api/v1/auth/saml/acs")
	require.NoError(t, h.adminSvc.SetSAMLConfig(ctx, idp.srv.URL, validSAMLCert, validSAMLKey))
	h.srv.InitSAML(ctx)
	require.NoError(t, h.adminSvc.SetRaw(ctx, admin.KeyAllowedEmailDomains, []byte(`["test.local"]`)))

	failRead(t, h, admin.KeyAllowedEmailDomains)
	form, tracking := samlLoginStart(t, h, idp)
	acs := acsPost(t, h, form, tracking)
	acs.Body.Close()
	require.Equal(t, http.StatusFound, acs.StatusCode)
	var token *http.Cookie
	for _, c := range acs.Cookies() {
		if c.Name == "token" && c.Value != "" {
			token = c
		}
	}
	require.NotNil(t, token)
	// Provisioning happens at the completion step, as samlSignIn follows it.
	logs := captureLogs(t)
	resp := h.rawGet(t, "/api/v1/auth/saml/complete", []*http.Cookie{token})
	resp.Body.Close()
	// The same answer the OIDC callback gives: the login page's own message.
	require.Equal(t, http.StatusSeeOther, resp.StatusCode)
	require.Equal(t, "/login?error=internal_error", resp.Header.Get("Location"))
	require.Contains(t, logs.String(), "level=ERROR")
	_, exists := findUser(t, h, "sso@test.local")
	require.False(t, exists, "no account is provisioned while the list cannot be read")
}

// TestSignup_AnUnreadableDomainListIs500: the request is a 500 and no pending
// registration or verification mail is made.
func TestSignup_AnUnreadableDomainListIs500(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	h.openSignup(t)
	require.NoError(t, h.adminSvc.SetRaw(context.Background(), admin.KeyAllowedEmailDomains, []byte(`["test.local"]`)))

	healthy := h.doUnauth(t, http.MethodPost, "/api/v1/auth/signup", map[string]any{"email": "ok@test.local"})
	healthy.Body.Close()
	require.Equal(t, http.StatusAccepted, healthy.StatusCode, "the list readable: an allowed address is accepted")
	sent := len(h.verifyMail.tokens)

	failRead(t, h, admin.KeyAllowedEmailDomains)
	res := h.doUnauth(t, http.MethodPost, "/api/v1/auth/signup", map[string]any{"email": "dom@signup.test"})
	defer res.Body.Close()
	require.Equal(t, http.StatusInternalServerError, res.StatusCode)
	require.Len(t, h.verifyMail.tokens, sent, "no verification mail is made")
}
