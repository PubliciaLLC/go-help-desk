package server_test

import (
	"context"
	"encoding/json"
	"net/http"
	"sort"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/ticketstore"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// emailOnlyCopy files a ticket for the harness's reporter and copies an address
// with no account on it, as a staff add would. The row is written directly: the
// copy routes are not part of this test. It returns the ticket and the row.
func emailOnlyCopy(t *testing.T, h *harness, addr string) (uuid.UUID, uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	tk, err := h.ticketSvc.Create(ctx, ticket.CreateInput{
		DescriptionFormat: ticket.TextFormatPlain, SourceChannel: ticket.ChannelWeb,
		Subject: "Copied to " + addr, Description: "copy", CategoryID: h.catID,
		ReporterUserID: &h.userID,
	})
	require.NoError(t, err)
	row := uuid.New()
	_, err = h.ticketStore.InsertCC(ctx, ticketstore.CC{ID: row, TicketID: tk.ID, Email: addr, AddedBy: "requester", CanReply: true})
	require.NoError(t, err)
	return tk.ID, row
}

// copyAccount is the account a copy row names, or NULL while the row is
// email-only.
func copyAccount(t *testing.T, h *harness, row uuid.UUID) uuid.NullUUID {
	t.Helper()
	var linked uuid.NullUUID
	require.NoError(t, h.tx.QueryRow(`SELECT user_id FROM ticket_ccs WHERE id = $1`, row).Scan(&linked))
	return linked
}

// signupAndVerify signs addr up and follows the link, returning the verify
// response. The account the link creates is addr's.
func signupAndVerify(t *testing.T, h *harness, addr string) *http.Response {
	t.Helper()
	ctx := context.Background()
	require.NoError(t, h.adminSvc.SetBool(ctx, admin.KeySelfSignupEnabled, true))
	require.NoError(t, h.adminSvc.SetBool(ctx, admin.KeyOpenRegistrationEnabled, true))
	res := h.doUnauth(t, http.MethodPost, "/api/v1/auth/signup", map[string]any{"email": addr})
	res.Body.Close()
	require.Equal(t, http.StatusAccepted, res.StatusCode)
	return h.doUnauth(t, http.MethodPost, "/api/v1/auth/verify-email",
		map[string]any{"token": h.verifyMail.latest(t), "display_name": "Copied", "password": "copied-chooses-now"})
}

// Design §2.3: signing up is a proof of the address, so an email-only
// copy for that address links to the new account in the same request.
func TestVerifyEmail_Converts(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	const addr = "copied@signup.test"
	_, row := emailOnlyCopy(t, h, addr)

	res := signupAndVerify(t, h, addr)
	defer res.Body.Close()
	require.Equal(t, http.StatusOK, res.StatusCode)

	linked := copyAccount(t, h, row)
	require.True(t, linked.Valid, "the copy row is linked to the account that proved the address")
	var acct uuid.UUID
	require.NoError(t, h.tx.QueryRow(`SELECT id FROM users WHERE email = $1`, addr).Scan(&acct))
	require.Equal(t, acct, linked.UUID)
}

// Conversion changes nothing a proof route answers. A verify with a copy to
// convert answers the same status and the same body shape as one with none.
func TestProofRoutes_ResponsesUnchanged(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	shape := func(res *http.Response) (int, []string) {
		defer res.Body.Close()
		var body map[string]json.RawMessage
		require.NoError(t, json.NewDecoder(res.Body).Decode(&body))
		keys := make([]string, 0, len(body))
		for k := range body {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		return res.StatusCode, keys
	}
	emailOnlyCopy(t, h, "with-copy@signup.test")
	withCopyStatus, withCopyKeys := shape(signupAndVerify(t, h, "with-copy@signup.test"))
	plainStatus, plainKeys := shape(signupAndVerify(t, h, "no-copy@signup.test"))

	require.Equal(t, plainStatus, withCopyStatus)
	require.Equal(t, plainKeys, withCopyKeys)
}

// A reset proves the address the link was mailed to, and converts at completion,
// after the reset has committed. The answer is the same as a reset with no copy.
func TestResetPassword_ConvertsCopyAtCompletion(t *testing.T) {
	h, cleanup := harnessWithEmail(t)
	defer cleanup()
	ctx := context.Background()
	const addr = "reset-copy@test.local"
	_, row := emailOnlyCopy(t, h, addr)
	acct, err := h.userSvc.Create(ctx, user.CreateUserInput{Email: addr, DisplayName: "Reset", Role: user.RoleUser, Password: "the-old-password"})
	require.NoError(t, err)
	require.False(t, copyAccount(t, h, row).Valid, "creating the account is not a proof")

	status, _ := forgot(t, h, addr)
	require.Equal(t, http.StatusAccepted, status)
	res, body := resetPassword(t, h, h.resetMail.latest(t).token, "a-chosen-new-password")
	require.Equal(t, http.StatusNoContent, res.StatusCode, body)

	linked := copyAccount(t, h, row)
	require.True(t, linked.Valid)
	require.Equal(t, acct.ID, linked.UUID)
}

// OIDC converts only a verified address; an unverified one proves nothing, and
// its sign-in is refused before conversion is reached.
func TestOIDC_UnverifiedNeverConverts(t *testing.T) {
	oh, cleanup := newOIDCHarness(t)
	defer cleanup()
	ctx := context.Background()
	const addr = "oidc-copy@test.local"
	_, row := emailOnlyCopy(t, oh.harness, addr)
	_, err := oh.userSvc.Create(ctx, user.CreateUserInput{Email: addr, DisplayName: "Copy", Role: user.RoleUser, Password: "the-old-password"})
	require.NoError(t, err)

	oh.login(t, fakeOIDCClaims{Subject: "copy-sub", Email: addr, EmailVerified: false, Name: "Copy"})
	require.False(t, copyAccount(t, oh.harness, row).Valid, "an unverified address never converts a copy")

	// The control: the same subject, verified, converts.
	oh.login(t, fakeOIDCClaims{Subject: "copy-sub", Email: addr, EmailVerified: true, Name: "Copy"})
	require.True(t, copyAccount(t, oh.harness, row).Valid, "a verified address converts")
}

// TestOIDC_UnverifiedClaimForAKnownSubjectNeverConverts pins the other half of
// the rule: the subject is already bound to the account (a verified sign-in
// came first), so the sign-in is accepted, and the address the account holds
// is the one the unverified claim carries. Only a verified address may convert,
// so the copy stays a copy. Passing the claim's address in place of the
// verified one would convert here, and no other test would notice.
func TestOIDC_UnverifiedClaimForAKnownSubjectNeverConverts(t *testing.T) {
	oh, cleanup := newOIDCHarness(t)
	defer cleanup()
	ctx := context.Background()
	const addr = "known-copy@test.local"
	_, err := oh.userSvc.Create(ctx, user.CreateUserInput{Email: addr, DisplayName: "Known", Role: user.RoleUser, Password: "the-old-password"})
	require.NoError(t, err)
	oh.login(t, fakeOIDCClaims{Subject: "known-sub", Email: addr, EmailVerified: true, Name: "Known"})

	_, row := emailOnlyCopy(t, oh.harness, addr)
	oh.login(t, fakeOIDCClaims{Subject: "known-sub", Email: addr, EmailVerified: false, Name: "Known"})
	require.False(t, copyAccount(t, oh.harness, row).Valid, "an unverified claim for a known subject never converts a copy")

	// The control: the same subject, verified, converts the same copy.
	oh.login(t, fakeOIDCClaims{Subject: "known-sub", Email: addr, EmailVerified: true, Name: "Known"})
	require.True(t, copyAccount(t, oh.harness, row).Valid, "a verified address converts")
}

// samlSignIn runs the assertion through the ACS and then /complete, which is where
// the sign-in is provisioned and its conversion runs. It returns /complete's answer.
func samlSignIn(t *testing.T, h *harness, idp *fakeIdP) *http.Response {
	t.Helper()
	form, tracking := samlLoginStart(t, h, idp)
	acs := acsPost(t, h, form, tracking)
	require.Equal(t, http.StatusFound, acs.StatusCode)
	var token *http.Cookie
	for _, c := range acs.Cookies() {
		if c.Name == "token" && c.Value != "" {
			token = c
		}
	}
	require.NotNil(t, token)
	res := h.rawGet(t, "/api/v1/auth/saml/complete", []*http.Cookie{token})
	res.Body.Close()
	return res
}

// SAML converts on the asserted address, and an address outside the domain list
// never converts a copy. The list is asked of every sign-in (owner decision 5),
// a known subject's included, so the sign-in is refused before the conversion is
// reached; it used to be accepted for a known subject and only the conversion's
// own check stopped the copy. That check in the conversion is no longer reached
// from here, and is pinned on its own by
// TestConvertEmailOnlyCCs_AnAddressOffTheDomainListConvertsNothing (internal/database).
func TestSAML_DomainRecheckedAtConversion(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	idp := newFakeIdP(t, h.cfgBaseURL()+"/api/v1/auth/saml/acs")
	require.NoError(t, h.adminSvc.SetSAMLConfig(ctx, idp.srv.URL, validSAMLCert, validSAMLKey))
	h.srv.InitSAML(ctx)

	// First sign-in, no domain list: the subject is bound to sso@test.local.
	res := samlSignIn(t, h, idp)
	require.Equal(t, "/", res.Header.Get("Location"))

	// The list now excludes the address; the copy is for that address.
	require.NoError(t, h.adminSvc.SetRaw(ctx, admin.KeyAllowedEmailDomains, []byte(`["allowed.test"]`)))
	_, row := emailOnlyCopy(t, h, "sso@test.local")

	res = samlSignIn(t, h, idp)
	require.Equal(t, "/login?error=domain_not_allowed", res.Header.Get("Location"),
		"the list is asked of a known subject's sign-in too")
	require.False(t, copyAccount(t, h, row).Valid, "an address outside the list never converts a copy")

	// The control: the list admits the address, and the same SAML sign-in converts
	// the copy to the account it signed in as. Without this, deleting the SAML
	// conversion hook would leave the refusal above passing.
	require.NoError(t, h.adminSvc.SetRaw(ctx, admin.KeyAllowedEmailDomains, []byte(`["allowed.test","test.local"]`)))
	res = samlSignIn(t, h, idp)
	require.Equal(t, "/", res.Header.Get("Location"))
	var acct uuid.UUID
	require.NoError(t, h.tx.QueryRow(`SELECT id FROM users WHERE email = $1`, "sso@test.local").Scan(&acct))
	linked := copyAccount(t, h, row)
	require.True(t, linked.Valid, "a SAML sign-in on an admitted address converts the copy")
	require.Equal(t, acct, linked.UUID)
}

// Changing an account's address never converts a copy for the new address: only
// a proof does, and an edit is not one (design §2.3).
func TestEmailChange_NeverConverts(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	const next = "renamed-copy@test.local"
	_, row := emailOnlyCopy(t, h, next)
	acct, err := h.userSvc.Create(ctx, user.CreateUserInput{Email: "before-rename@test.local", DisplayName: "Rename", Role: user.RoleUser, Password: "the-old-password"})
	require.NoError(t, err)

	require.NoError(t, h.userSvc.UpdateProfile(ctx, acct.ID, next, "Rename"))

	require.False(t, copyAccount(t, h, row).Valid, "an address changed by an edit is not a proof")
}
