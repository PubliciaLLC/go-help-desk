package server_test

import (
	"cmp"
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/crewjam/saml"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// The SSO parity harness (reuse design, stage 0).
//
// One scenario is run through SAML and through OIDC by one driver, and each
// row of the table says what each protocol must answer. A difference between
// the two protocols is written into the row, with its reason, so it is a
// decision someone made and not a drift nobody noticed. Owner decision 1:
// everything that applies to SAML applies to OIDC where relevant.
//
// A row (or a part of a row) whose OIDC or SAML side is not true yet carries a
// `pending` stage. pendingSSO skips it, with the stage in the reason, and the
// stage that fixes it deletes the `pending` field in the same commit. Run the
// whole table as it will be once every stage has landed, and see the pending
// parts fail, with:
//
//	SSO_PARITY_PENDING=1 go test -run TestSSOParity ./internal/server/
//
// The repo has no expected-failure convention, so this is the smallest one
// that keeps CI green and keeps the failing tests runnable.
//
// Stages (the numbers are the reuse design's):
//
//	S1    shared handler helpers: one refusal log line for OIDC, with a capped reason
//	S2    one takeover rule in the domain: link/adopt/refuse, one code, case folding,
//	      the audit entry, the address re-check, the allowed-domain scope on every login
//	S3    one fetch policy and the OIDC configuration rules
//	S5    OIDC recreates a deleted account's person, as SAML does
//	MISC  the small OIDC fixes (pre-login 401, string email_verified, iss/azp, invalid_grant)
//	ADMIN the administrator action that clears an SSO binding
//
// Deliberately not here: the address re-check on adoption (S2, rule C). It
// guards AdoptUserByOIDCSubject against an account whose address changed between
// the read and the write, which no HTTP sign-in can arrange. It is
// TestLinkWritesAskTheSameRules (internal/database/userstore): the store refuses
// the adoption when the address no longer matches, for both providers.
const pendingEnv = "SSO_PARITY_PENDING"

func pendingSSO(t *testing.T, stage, why string) {
	t.Helper()
	if os.Getenv(pendingEnv) != "" {
		return
	}
	t.Skipf("pending %s: %s (set %s=1 to run it and see it fail)", stage, why, pendingEnv)
}

// ── Drivers ──────────────────────────────────────────────────────────────────

// ssoPerson is who the identity provider says is signing in.
type ssoPerson struct {
	Subject, Email, Name string
	// PasskeyGrade makes the provider assert a passkey-grade sign-in (amr fido,
	// or fido with multipleauthn in SAML).
	PasskeyGrade bool
}

// ssoResult is what the browser is left holding after the sign-in.
type ssoResult struct {
	Status   int
	Location string
	Cookies  []*http.Cookie
}

// code is the /login?error= code of a refusal, "" when there is none.
func (r ssoResult) code() string {
	loc, err := url.Parse(r.Location)
	if err != nil || loc.Path != "/login" {
		return ""
	}
	return loc.Query().Get("error")
}

// step is the /login?sso_step= code of a sign-in parked at a passkey step.
func (r ssoResult) step() string {
	loc, err := url.Parse(r.Location)
	if err != nil || loc.Path != "/login" {
		return ""
	}
	return loc.Query().Get("sso_step")
}

type ssoIdP interface {
	signIn(t *testing.T, who ssoPerson) ssoResult
}

type ssoDriver struct {
	name string
	// setup configures this protocol's identity provider on h.
	setup func(t *testing.T, h *harness) ssoIdP
	// bindOwn and bindOther put a subject of this protocol, or of the other one,
	// on an account about to be created.
	bindOwn, bindOther func(in *user.CreateUserInput, p user.SSOProviders, subject string)
	// own and other read them back.
	own, other func(u user.User) string
	// linkedAction and relinkedAction are the audit actions of a link and of a
	// relink; changedKey is the one flag their entries carry.
	linkedAction, relinkedAction, changedKey string
	// logsRefusals is whether an application-level refusal (the account is
	// disabled, the address is taken, ...) writes a WARN line with its code. Only
	// OIDC does, after S1. SAML's library-level refusals are logged by
	// logSAMLRefusals and tested in saml_refusal_log_test.go; nothing in the
	// owner's decisions asks for the same line on the SAML application refusals.
	logsRefusals bool
}

var ssoDrivers = []ssoDriver{
	{
		name: "saml",
		setup: func(t *testing.T, h *harness) ssoIdP {
			return samlParityIdP{h: h, idp: samlIdPFor(t, h)}
		},
		bindOwn: func(in *user.CreateUserInput, p user.SSOProviders, s string) {
			in.SAMLProvider, in.SAMLSubject = orTestIDP(p.SAML), s
		},
		bindOther: func(in *user.CreateUserInput, p user.SSOProviders, s string) {
			in.OIDCProvider, in.OIDCSubject = orTestIDP(p.OIDC), s
		},
		own:            func(u user.User) string { return u.SAMLSubject },
		other:          func(u user.User) string { return u.OIDCSubject },
		linkedAction:   "saml_linked",
		relinkedAction: "saml_relinked",
		changedKey:     "saml_subject_changed",
	},
	{
		name: "oidc",
		setup: func(t *testing.T, h *harness) ssoIdP {
			return oidcParityIdP{oh: newOIDCHarnessOn(t, h)}
		},
		bindOwn: func(in *user.CreateUserInput, p user.SSOProviders, s string) {
			in.OIDCProvider, in.OIDCSubject = orTestIDP(p.OIDC), s
		},
		bindOther: func(in *user.CreateUserInput, p user.SSOProviders, s string) {
			in.SAMLProvider, in.SAMLSubject = orTestIDP(p.SAML), s
		},
		own:            func(u user.User) string { return u.OIDCSubject },
		other:          func(u user.User) string { return u.SAMLSubject },
		linkedAction:   "oidc_linked",
		relinkedAction: "oidc_relinked",
		changedKey:     "oidc_subject_changed",
		logsRefusals:   true,
	},
}

// orTestIDP is the loaded provider's name, or testIDP for a protocol that is not
// loaded: a link always names a provider.
func orTestIDP(provider string) string { return cmp.Or(provider, testIDP) }

type oidcParityIdP struct{ oh *oidcHarness }

func (p oidcParityIdP) signIn(t *testing.T, who ssoPerson) ssoResult {
	t.Helper()
	c := fakeOIDCClaims{Subject: who.Subject, Email: who.Email, EmailVerified: true, Name: who.Name}
	if who.PasskeyGrade {
		c.AMR = []string{"fido"}
	}
	res := p.oh.login(t, c)
	res.Body.Close()
	return ssoResult{Status: res.StatusCode, Location: res.Header.Get("Location"), Cookies: res.Cookies()}
}

type samlParityIdP struct {
	h   *harness
	idp *fakeIdP
}

// signAs is fakeIdP.sign with the NameID, the address and the name chosen.
func (f *fakeIdP) signAs(t *testing.T, redirect string, who ssoPerson, attrs []saml.Attribute) url.Values {
	t.Helper()
	req, err := saml.NewIdpAuthnRequest(f.idp, httptest.NewRequest(http.MethodGet, redirect, nil))
	require.NoError(t, err)
	require.NoError(t, req.Validate())
	require.NoError(t, saml.DefaultAssertionMaker{}.MakeAssertion(req, &saml.Session{
		ID: "s1", NameID: who.Subject, UserEmail: who.Email, UserCommonName: who.Name,
		CustomAttributes: attrs,
	}))
	form, err := req.PostBinding()
	require.NoError(t, err)
	return url.Values{"SAMLResponse": {form.SAMLResponse}, "RelayState": {form.RelayState}}
}

func (p samlParityIdP) signIn(t *testing.T, who ssoPerson) ssoResult {
	t.Helper()
	var attrs []saml.Attribute
	if who.PasskeyGrade {
		attrs = samlAttrs("fido", ssoMultiple)
	}
	res := p.h.rawGet(t, "/api/v1/auth/saml/login", nil)
	res.Body.Close()
	require.Equal(t, http.StatusFound, res.StatusCode)
	var tracking *http.Cookie
	for _, c := range res.Cookies() {
		if strings.HasPrefix(c.Name, "saml_") {
			tracking = c
		}
	}
	require.NotNil(t, tracking)

	form := p.idp.signAs(t, res.Header.Get("Location"), who, attrs)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/saml/acs", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(tracking)
	rr := httptest.NewRecorder()
	p.h.srv.ServeHTTP(rr, req)
	res = rr.Result()
	res.Body.Close()
	require.Equal(t, http.StatusFound, res.StatusCode, "ACS body: %s", rr.Body.String())
	var token *http.Cookie
	for _, c := range res.Cookies() {
		if c.Name == "token" && c.Value != "" {
			token = c
		}
	}
	require.NotNil(t, token)

	res = p.h.rawGet(t, "/api/v1/auth/saml/complete", []*http.Cookie{token})
	res.Body.Close()
	return ssoResult{Status: res.StatusCode, Location: res.Header.Get("Location"), Cookies: appCookies(res)}
}

// ── Table ────────────────────────────────────────────────────────────────────

// ssoEnv is one run of one row on one protocol.
type ssoEnv struct {
	h     *harness
	d     ssoDriver
	idp   ssoIdP
	held  user.User      // the account the row is about, when the row seeds one
	who   ssoPerson      // who signs in
	res   ssoResult      // what the browser was left with
	logs  *lockedBuffer  // everything logged since the sign-in began
	state map[string]any // whatever the row's seed wants its check to find again
}

// ssoWant is what one protocol must answer for a row.
type ssoWant struct {
	// code is the /login?error= code, "" when the person is signed in.
	code string
	// step is the passkey step the sign-in is parked at, "" for none.
	step string
	// pending is the stage that makes this answer true, "" when it is true today.
	pending string
	// check looks at what the sign-in left behind. checkPending is its own stage,
	// for a row whose answer is already right and whose side effects are not.
	check        func(t *testing.T, e *ssoEnv)
	checkPending string
	// abortsTx marks a refusal that fails a unique-index write inside the
	// harness's one transaction, which aborts it: every later statement fails
	// (SQLSTATE 25P02). In production the failed statement aborts nothing. The
	// driver checks the transaction after the sign-in and fails when it does not
	// agree with this flag, so a row cannot carry it by habit or miss it. Such a
	// row cannot say anything about the session or the rows it left behind, and
	// the handler's own "clearing spent OIDC state" ERROR is the harness's
	// doing, so those three checks are skipped for it.
	abortsTx bool
}

type ssoRow struct {
	name string
	// setup changes settings, before the identity provider is configured.
	setup func(t *testing.T, h *harness)
	// seed creates the accounts that exist before the sign-in.
	seed func(t *testing.T, e *ssoEnv)
	// person is who signs in. Default: a new person at the held account's address.
	person func(e *ssoEnv) ssoPerson
	// saml and oidc are the two answers. A difference between them is intended
	// unless one of them carries a pending stage; say why in `why`.
	saml, oidc ssoWant
	why        string
}

// newLocal creates an active local account with the password "password".
func (e *ssoEnv) newLocal(t *testing.T, email string, role user.Role, tweak func(*user.CreateUserInput)) user.User {
	t.Helper()
	in := user.CreateUserInput{Email: email, DisplayName: "Before Name", Role: role, Password: "password"}
	if tweak != nil {
		tweak(&in)
	}
	u, err := e.h.userSvc.Create(context.Background(), in)
	require.NoError(t, err)
	return u
}

// newFederated creates an account that only this protocol's subject can sign in to.
func (e *ssoEnv) newFederated(t *testing.T, email, subject string) user.User {
	t.Helper()
	return e.newLocal(t, email, user.RoleUser, func(in *user.CreateUserInput) {
		in.Password = ""
		e.d.bindOwn(in, e.h.srv.SSOProvidersForTest(), subject)
	})
}

func (e *ssoEnv) reloadHeld(t *testing.T) user.User {
	t.Helper()
	u, err := e.h.userSvc.GetByIDAdmin(context.Background(), e.held.ID)
	require.NoError(t, err)
	return u
}

func (e *ssoEnv) accountsAt(t *testing.T, email string) int {
	t.Helper()
	var n int
	require.NoError(t, e.h.tx.QueryRowContext(context.Background(),
		`SELECT count(*) FROM users WHERE lower(email) = lower($1)`, email).Scan(&n))
	return n
}

func (e *ssoEnv) auditActions(t *testing.T) []string {
	t.Helper()
	var out []string
	for _, en := range e.h.entriesFor(t, "user", e.held.ID) {
		out = append(out, en.Action)
	}
	return out
}

const (
	codeLinkRefused = "account_link_refused"
	codeEmailTaken  = "email_taken"
	codeDisabled    = "account_disabled"
	codeDomain      = "domain_not_allowed"
	codeRequireSAML = "saml_required"
)

// seedLocal creates one active local account of the given role.
func seedLocal(email string, role user.Role) func(t *testing.T, e *ssoEnv) {
	return func(t *testing.T, e *ssoEnv) { e.held = e.newLocal(t, email, role, nil) }
}

// seedFederatedAdmin creates an account that only this protocol's subject can
// sign in to, promotes it, and sets or leaves its domain exemption.
func seedFederatedAdmin(email, subject string, exempt bool) func(t *testing.T, e *ssoEnv) {
	return func(t *testing.T, e *ssoEnv) {
		t.Helper()
		e.held = e.newFederated(t, email, subject)
		require.NoError(t, e.h.userSvc.SetRole(context.Background(), e.held.ID, user.RoleAdmin, nil))
		if exempt {
			_, err := e.h.tx.ExecContext(context.Background(), `UPDATE users SET domain_exempt = TRUE WHERE id = $1`, e.held.ID)
			require.NoError(t, err)
		}
	}
}

// signedInStored: the account that was there is signed in, holding this address.
func signedInStored(email string) func(t *testing.T, e *ssoEnv) {
	return func(t *testing.T, e *ssoEnv) {
		t.Helper()
		require.Equal(t, email, e.reloadHeld(t).Email)
		signedInAs(t, e, e.held.ID.String())
	}
}

func domainsOff(t *testing.T, h *harness) {
	t.Helper()
	require.NoError(t, h.adminSvc.SetRaw(context.Background(), admin.KeyAllowedEmailDomains, []byte(`["elsewhere.example"]`)))
}

// signedInAs checks the person got a session and that it is the account.
func signedInAs(t *testing.T, e *ssoEnv, id string) {
	t.Helper()
	require.Equal(t, id, sessionFrom(t, e.h, e.res.Cookies).UserID.String())
}

func ssoRows() []ssoRow {
	return []ssoRow{
		{
			name: "first sign-in creates an account",
			saml: ssoWant{check: func(t *testing.T, e *ssoEnv) { createdAccount(t, e) }},
			oidc: ssoWant{check: func(t *testing.T, e *ssoEnv) { createdAccount(t, e) }},
		},
		{
			name: "a second sign-in refreshes the name",
			seed: func(t *testing.T, e *ssoEnv) { e.held = e.newFederated(t, "known@test.local", "sub-known") },
			person: func(e *ssoEnv) ssoPerson {
				return ssoPerson{Subject: "sub-known", Email: "known@test.local", Name: "After Name"}
			},
			saml: ssoWant{check: nameRefreshed},
			oidc: ssoWant{check: nameRefreshed},
		},
		{
			// Addresses ignore case (owner ruling, migration 000090): every address
			// is stored in lower case, so the provider's capitals are no change and
			// nothing is written.
			name: "a known subject whose address differs only in case changes nothing",
			seed: func(t *testing.T, e *ssoEnv) {
				e.held = e.newFederated(t, "case-known@test.local", "sub-case-known")
			},
			person: func(e *ssoEnv) ssoPerson {
				return ssoPerson{Subject: "sub-case-known", Email: "Case-Known@test.local", Name: "Case Known"}
			},
			saml: ssoWant{check: storedEmailIs("case-known@test.local")},
			oidc: ssoWant{check: storedEmailIs("case-known@test.local")},
		},
		{
			name: "a known subject whose address changed at the provider gets the new one",
			seed: func(t *testing.T, e *ssoEnv) { e.held = e.newFederated(t, "old-address@test.local", "sub-moved") },
			person: func(e *ssoEnv) ssoPerson {
				return ssoPerson{Subject: "sub-moved", Email: "new-address@test.local", Name: "Moved"}
			},
			saml: ssoWant{check: storedEmailIs("new-address@test.local")},
			oidc: ssoWant{check: storedEmailIs("new-address@test.local")},
		},
		{
			name: "a known subject whose new address belongs to another account is email_taken",
			seed: func(t *testing.T, e *ssoEnv) {
				e.held = e.newFederated(t, "mover@test.local", "sub-collide")
				e.newLocal(t, "occupied@test.local", user.RoleUser, nil)
			},
			person: func(e *ssoEnv) ssoPerson {
				return ssoPerson{Subject: "sub-collide", Email: "occupied@test.local", Name: "Mover"}
			},
			saml: ssoWant{code: codeEmailTaken, abortsTx: true},
			oidc: ssoWant{code: codeEmailTaken, abortsTx: true},
		},
		{
			// The Fable N1 finding. The other account's address in other capitals is
			// the same address: the unique index refuses it, so the sync answers
			// email_taken instead of writing a second live row on one address.
			name: "a known subject whose new address is another account's in other capitals is email_taken",
			seed: func(t *testing.T, e *ssoEnv) {
				e.held = e.newFederated(t, "mover-n1@test.local", "sub-collide-n1")
				e.newLocal(t, "occupied-n1@test.local", user.RoleAdmin, nil)
			},
			person: func(e *ssoEnv) ssoPerson {
				return ssoPerson{Subject: "sub-collide-n1", Email: "OCCUPIED-N1@test.local", Name: "Mover"}
			},
			saml: ssoWant{code: codeEmailTaken, abortsTx: true},
			oidc: ssoWant{code: codeEmailTaken, abortsTx: true},
		},
		{
			name: "a known subject on a disabled account is refused",
			seed: func(t *testing.T, e *ssoEnv) {
				e.held = e.newFederated(t, "known-off@test.local", "sub-known-off")
				require.NoError(t, e.h.userSvc.Disable(context.Background(), e.held.ID, nil))
			},
			person: func(e *ssoEnv) ssoPerson {
				return ssoPerson{Subject: "sub-known-off", Email: "known-off@test.local", Name: "Off"}
			},
			saml: ssoWant{code: codeDisabled},
			oidc: ssoWant{code: codeDisabled},
		},

		// ── Who may be linked to a new subject (design rules B to E, Q) ──────────
		{
			name: "an active local staff account is linked at its owner's first sign-in",
			seed: seedLocal("staff-link@test.local", user.RoleStaff),
			saml: ssoWant{check: linkedStaff},
			oidc: ssoWant{check: linkedStaff},
		},
		{
			// Rule E. Both protocols hand an existing account to the provider's
			// word; the trail says so, and holds neither the subject nor the address.
			name: "a link is audited",
			seed: seedLocal("audited-link@test.local", user.RoleStaff),
			saml: ssoWant{check: linkAudited},
			oidc: ssoWant{check: linkAudited},
		},
		{
			// Rule Q. A link moves neither the security epoch nor any session: the
			// owner of the account is the person signing in.
			name: "a link leaves the epoch and the sessions the account already has",
			seed: func(t *testing.T, e *ssoEnv) {
				e.held = e.newLocal(t, "epoch-link@test.local", user.RoleStaff, nil)
				s := &session{h: e.h}
				res, body := s.send(t, http.MethodPost, "/api/v1/auth/local/login",
					map[string]any{"email": "epoch-link@test.local", "password": "password"})
				require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)
				e.state = map[string]any{"session": s, "epoch": e.reloadHeld(t).SessionEpoch}
			},
			saml: ssoWant{check: linkLeavesSessions},
			oidc: ssoWant{check: linkLeavesSessions},
		},
		{
			// Rules C and D, owner decision (case-insensitive match). The provider's
			// capitals are the same person: the account is linked, not twinned.
			name: "an address in other capitals links the local account, not a twin",
			seed: func(t *testing.T, e *ssoEnv) {
				e.held = e.newLocal(t, "legacy-case@test.local", user.RoleStaff, nil)
			},
			person: func(e *ssoEnv) ssoPerson {
				return ssoPerson{Subject: "sub-legacy-case", Email: "Legacy-Case@test.local", Name: "Legacy Case"}
			},
			saml: ssoWant{check: linkedWithoutATwin},
			oidc: ssoWant{check: linkedWithoutATwin},
		},
		{
			name: "a disabled local account is refused",
			seed: func(t *testing.T, e *ssoEnv) {
				e.held = e.newLocal(t, "local-off@test.local", user.RoleStaff, nil)
				require.NoError(t, e.h.userSvc.Disable(context.Background(), e.held.ID, nil))
			},
			saml: ssoWant{code: codeDisabled, check: nothingBound},
			oidc: ssoWant{code: codeDisabled, check: nothingBound},
		},
		{
			// Owner decision 3: one refusal code for "this account cannot be linked".
			name: "an administrator is never linked",
			seed: func(t *testing.T, e *ssoEnv) {
				e.held = e.newLocal(t, "second-admin@test.local", user.RoleAdmin, nil)
			},
			saml: ssoWant{code: codeLinkRefused, check: nothingBound},
			oidc: ssoWant{code: codeLinkRefused, check: nothingBound},
		},
		{
			// Owner decision 7: an account bound to one provider that signs in through
			// the other is still refused.
			name: "an account bound to the other provider is not linked",
			seed: func(t *testing.T, e *ssoEnv) {
				e.held = e.newLocal(t, "other-idp@test.local", user.RoleUser, func(in *user.CreateUserInput) {
					in.Password = ""
					e.d.bindOther(in, e.h.srv.SSOProvidersForTest(), "the-other-idp-subject")
				})
			},
			saml: ssoWant{code: codeLinkRefused, check: otherBindingKept},
			oidc: ssoWant{code: codeLinkRefused, check: otherBindingKept},
		},
		{
			// Intended difference. A NameID can differ from one sign-in to the next
			// (transient format, an account made before persistent was requested), so
			// SAML relinks the same person; an OIDC subject is stable, so another
			// subject on the address is somebody else (linkRefusal).
			name: "an account bound to another subject of this provider",
			seed: func(t *testing.T, e *ssoEnv) {
				e.held = e.newFederated(t, "other-subject@test.local", "the-old-subject")
			},
			person: func(e *ssoEnv) ssoPerson {
				return ssoPerson{Subject: "the-new-subject", Email: "other-subject@test.local", Name: "Other Subject"}
			},
			saml: ssoWant{check: relinked},
			oidc: ssoWant{code: codeLinkRefused, check: oldSubjectKept},
			why:  "SAML relinks a changed NameID (DESIGN: SAML step 3); an OIDC subject is stable",
		},
		{
			// Both providers recreate the account of a person who was deleted (owner
			// ruling, stage 5): the old row's address is retired, a fresh row is made,
			// and the old row keeps its id and so its tickets.
			name: "a deleted account this provider created is recreated",
			seed: func(t *testing.T, e *ssoEnv) {
				e.held = e.newFederated(t, "deleted-sso@test.local", "the-deleted-subject")
				require.NoError(t, e.h.userSvc.SoftDelete(context.Background(), e.held.ID, nil))
			},
			person: func(e *ssoEnv) ssoPerson {
				return ssoPerson{Subject: "a-new-subject", Email: "deleted-sso@test.local", Name: "Come Back"}
			},
			saml: ssoWant{check: recreatedAfterDelete},
			oidc: ssoWant{check: recreatedAfterDelete},
		},
		{
			// The same person, the same subject, the same address: a deleted account
			// holds all three. The retired row gives up the subject with the address.
			name: "a deleted account comes back with its own subject and address",
			seed: func(t *testing.T, e *ssoEnv) {
				e.held = e.newFederated(t, "deleted-same@test.local", "the-deleted-same-subject")
				require.NoError(t, e.h.userSvc.SoftDelete(context.Background(), e.held.ID, nil))
			},
			person: func(e *ssoEnv) ssoPerson {
				return ssoPerson{Subject: "the-deleted-same-subject", Email: "deleted-same@test.local", Name: "Come Back"}
			},
			saml: ssoWant{check: recreatedAfterDelete},
			oidc: ssoWant{check: recreatedAfterDelete},
		},
		{
			// The recreate is a first sign-in and asks what a first sign-in asks: the
			// allowed-domain list. Refused, the deleted row is as it was.
			name:  "a deleted account off the allowed-domain list is not recreated",
			setup: domainsOff,
			seed: func(t *testing.T, e *ssoEnv) {
				e.held = e.newFederated(t, "deleted-domain@test.local", "the-deleted-domain-subject")
				require.NoError(t, e.h.userSvc.SoftDelete(context.Background(), e.held.ID, nil))
			},
			saml: ssoWant{code: codeDomain, check: deletedRowUntouched},
			oidc: ssoWant{code: codeDomain, check: deletedRowUntouched},
		},
		{
			// What the other provider created is not this provider's to recreate: the
			// address stays taken, as it was.
			name: "a deleted account the other provider created keeps its address",
			seed: func(t *testing.T, e *ssoEnv) {
				e.held = e.newLocal(t, "deleted-other@test.local", user.RoleUser, func(in *user.CreateUserInput) {
					in.Password = ""
					e.d.bindOther(in, e.h.srv.SSOProvidersForTest(), "the-other-deleted-subject")
				})
				require.NoError(t, e.h.userSvc.SoftDelete(context.Background(), e.held.ID, nil))
			},
			saml: ssoWant{code: codeEmailTaken, check: deletedRowUntouched},
			oidc: ssoWant{code: codeEmailTaken, check: deletedRowUntouched},
		},
		{
			name: "a deleted local account keeps its address",
			seed: func(t *testing.T, e *ssoEnv) {
				e.held = e.newLocal(t, "deleted-local@test.local", user.RoleUser, nil)
				require.NoError(t, e.h.userSvc.SoftDelete(context.Background(), e.held.ID, nil))
			},
			saml: ssoWant{code: codeEmailTaken},
			oidc: ssoWant{code: codeEmailTaken},
		},
		{
			// A service account is not a person. Both answer email_taken today and
			// nothing in the owner's decisions changes that; the design's linkRefusal
			// would answer account_link_refused for it, which is an OWNER QUESTION.
			name: "a service account's address is taken",
			seed: func(t *testing.T, e *ssoEnv) {
				_, userID, _ := e.h.createClient(t, "parity-client", "tickets:read")
				u, err := e.h.userSvc.GetByIDAdmin(context.Background(), userID)
				require.NoError(t, err)
				e.held = u
			},
			// No check afterwards: the database refuses an SSO identity on a service
			// account (users CHECK), so there is nothing to find.
			saml: ssoWant{code: codeEmailTaken},
			oidc: ssoWant{code: codeEmailTaken},
		},

		// ── Allowed-domain scope (owner decision 5: every login, both providers) ──
		{
			name:  "a new account off the allowed-domain list is refused",
			setup: domainsOff,
			saml:  ssoWant{code: codeDomain},
			oidc:  ssoWant{code: codeDomain},
		},
		{
			name:  "a local account off the allowed-domain list is not linked",
			setup: domainsOff,
			seed:  seedLocal("domain-link@test.local", user.RoleStaff),
			saml:  ssoWant{code: codeDomain, check: nothingBound},
			oidc:  ssoWant{code: codeDomain, check: nothingBound},
		},
		{
			// Owner decision 5: both providers ask the list of every sign-in. SAML
			// used to ask it only of a new account and of a link
			// (TestSAMLSignIn_RelinkRespectsTheDomainAllowlist is the store-level pin).
			name:  "a known subject off the allowed-domain list is refused",
			setup: domainsOff,
			seed: func(t *testing.T, e *ssoEnv) {
				e.held = e.newFederated(t, "known-domain@test.local", "sub-known-domain")
			},
			person: func(e *ssoEnv) ssoPerson {
				return ssoPerson{Subject: "sub-known-domain", Email: "known-domain@test.local", Name: "Known Domain"}
			},
			saml: ssoWant{code: codeDomain},
			oidc: ssoWant{code: codeDomain},
		},
		{
			// The provider vouches for no address (OIDC: email_verified false or no
			// claim; SAML: no address attribute). The account is still judged, by the
			// address it holds, or an identity provider could keep an account the list
			// has put off signing in by saying less.
			name:  "a known subject sent no address, off the allowed-domain list, is refused",
			setup: domainsOff,
			seed: func(t *testing.T, e *ssoEnv) {
				e.held = e.newFederated(t, "known-silent@test.local", "sub-known-silent")
			},
			person: func(e *ssoEnv) ssoPerson {
				return ssoPerson{Subject: "sub-known-silent", Name: "Known Silent"}
			},
			saml: ssoWant{code: codeDomain},
			oidc: ssoWant{code: codeDomain},
		},
		{
			name:  "a relinked subject off the allowed-domain list is refused",
			setup: domainsOff,
			seed: func(t *testing.T, e *ssoEnv) {
				e.held = e.newFederated(t, "relink-domain@test.local", "the-old-subject")
			},
			person: func(e *ssoEnv) ssoPerson {
				return ssoPerson{Subject: "the-new-subject", Email: "relink-domain@test.local", Name: "Relink Domain"}
			},
			saml: ssoWant{code: codeDomain},
			oidc: ssoWant{code: codeDomain},
		},

		// ── Domain exemption (administrators only; migration 000089) ─────────
		{
			// The exemption skips the comparison with the list, on both providers:
			// a break-glass administrator whose address is off the list signs in.
			name:  "an exempt administrator off the allowed-domain list signs in",
			setup: domainsOff,
			seed:  seedFederatedAdmin("exempt-admin@test.local", "sub-exempt-admin", true),
			person: func(e *ssoEnv) ssoPerson {
				return ssoPerson{Subject: "sub-exempt-admin", Email: "exempt-admin@test.local", Name: "Exempt Admin"}
			},
			saml: ssoWant{check: signedInStored("exempt-admin@test.local")},
			oidc: ssoWant{check: signedInStored("exempt-admin@test.local")},
		},
		{
			name:  "a non-exempt administrator off the allowed-domain list is refused",
			setup: domainsOff,
			seed:  seedFederatedAdmin("plain-admin@test.local", "sub-plain-admin", false),
			person: func(e *ssoEnv) ssoPerson {
				return ssoPerson{Subject: "sub-plain-admin", Email: "plain-admin@test.local", Name: "Plain Admin"}
			},
			saml: ssoWant{code: codeDomain},
			oidc: ssoWant{code: codeDomain},
		},
		{
			// Pins the OIDC callback's pre-check: it judged the token's address
			// before it knew who the subject was, so an exempt administrator whose
			// provider sends another off-list address was refused there.
			name:  "an exempt administrator whose provider sends an off-list address signs in and the address is stored",
			setup: domainsOff,
			seed:  seedFederatedAdmin("exempt-moved@test.local", "sub-exempt-moved", true),
			person: func(e *ssoEnv) ssoPerson {
				return ssoPerson{Subject: "sub-exempt-moved", Email: "exempt-moved-new@test.local", Name: "Exempt Moved"}
			},
			saml: ssoWant{check: signedInStored("exempt-moved-new@test.local")},
			oidc: ssoWant{check: signedInStored("exempt-moved-new@test.local")},
		},

		// ── Require SAML ("saml_enabled") ─────────────────────────────────────
		{
			// Intended difference: SAML is the method the setting requires. OIDC is
			// turned away for staff and users before anything is provisioned or linked.
			name: "Require SAML: local staff, first sign-in",
			setup: func(t *testing.T, h *harness) {
				require.NoError(t, h.adminSvc.SetBool(context.Background(), admin.KeySAMLEnabled, true))
			},
			seed: seedLocal("req-staff@test.local", user.RoleStaff),
			saml: ssoWant{check: linkedStaff},
			oidc: ssoWant{code: codeRequireSAML, check: nothingBound},
			why:  "Require SAML makes SAML the way in; OIDC is refused for staff and users",
		},
		{
			name: "Require SAML: a new person",
			setup: func(t *testing.T, h *harness) {
				require.NoError(t, h.adminSvc.SetBool(context.Background(), admin.KeySAMLEnabled, true))
			},
			saml: ssoWant{},
			oidc: ssoWant{code: codeRequireSAML},
			why:  "Require SAML makes SAML the way in; OIDC is refused for staff and users",
		},

		// ── Passkey-required roles (shared signInSSO) ─────────────────────────
		{
			name: "a passkey-required role without a passkey-grade assertion is parked at the passkey step",
			setup: func(t *testing.T, h *harness) {
				requirePasskeysFor(t, h, "user")
			},
			saml: ssoWant{step: "passkey_enroll"},
			oidc: ssoWant{step: "passkey_enroll"},
		},
		{
			name: "a passkey-required role with a passkey-grade assertion is let in",
			setup: func(t *testing.T, h *harness) {
				requirePasskeysFor(t, h, "user")
			},
			person: func(e *ssoEnv) ssoPerson {
				return ssoPerson{Subject: "sub-passkey", Email: "passkey@test.local", Name: "Passkey", PasskeyGrade: true}
			},
			saml: ssoWant{},
			oidc: ssoWant{},
		},
	}
}

// ── Checks ───────────────────────────────────────────────────────────────────

func createdAccount(t *testing.T, e *ssoEnv) {
	t.Helper()
	got, ok := findUser(t, e.h, e.who.Email)
	require.True(t, ok)
	require.Equal(t, user.RoleUser, got.Role)
	require.Equal(t, e.who.Subject, e.d.own(got))
	require.Empty(t, e.d.other(got))
	require.Equal(t, e.who.Name, got.DisplayName)
	require.Equal(t, 1, e.accountsAt(t, e.who.Email))
	signedInAs(t, e, got.ID.String())
}

func nameRefreshed(t *testing.T, e *ssoEnv) {
	t.Helper()
	got := e.reloadHeld(t)
	require.Equal(t, "After Name", got.DisplayName)
	require.Equal(t, 1, e.accountsAt(t, "known@test.local"))
	signedInAs(t, e, e.held.ID.String())
}

func storedEmailIs(want string) func(t *testing.T, e *ssoEnv) {
	return func(t *testing.T, e *ssoEnv) {
		t.Helper()
		require.Equal(t, want, e.reloadHeld(t).Email)
		signedInAs(t, e, e.held.ID.String())
	}
}

// linkedStaff: signed in as the account that was already there, and nothing
// about how it signs in locally changed.
func linkedStaff(t *testing.T, e *ssoEnv) {
	t.Helper()
	signedInAs(t, e, e.held.ID.String())
	got := e.reloadHeld(t)
	require.Equal(t, e.who.Subject, e.d.own(got))
	require.Empty(t, e.d.other(got))
	require.Equal(t, user.RoleStaff, got.Role, "the role is the account's own")
	require.Equal(t, e.who.Name, got.DisplayName, "the name is refreshed from the provider")
	require.Equal(t, 1, e.accountsAt(t, e.who.Email), "exactly one account holds the address")
	require.Equal(t, e.held.PasswordHash, got.PasswordHash, "the password is untouched")
}

func linkAudited(t *testing.T, e *ssoEnv) {
	t.Helper()
	entries := e.h.entriesFor(t, "user", e.held.ID)
	var linked []string
	for _, en := range entries {
		if en.Action == e.d.linkedAction {
			require.NotNil(t, en.ActorID)
			require.Equal(t, e.held.ID, *en.ActorID, "the actor is the account that was linked")
			require.Equal(t, map[string]any{e.d.changedKey: true}, en.After)
			linked = append(linked, en.Action)
		}
	}
	require.Len(t, linked, 1, "exactly one %s entry; actions: %v", e.d.linkedAction, e.auditActions(t))
	raw := e.h.rawAudit(t, e.held.ID)
	require.NotContains(t, raw, e.who.Subject, "the audit trail never holds the subject")
	require.NotContains(t, raw, e.who.Email, "the audit trail never holds the address")
}

func linkLeavesSessions(t *testing.T, e *ssoEnv) {
	t.Helper()
	signedInAs(t, e, e.held.ID.String())
	require.Equal(t, e.state["epoch"], e.reloadHeld(t).SessionEpoch, "a link does not move the security epoch")
	old := e.state["session"].(*session)
	require.Equal(t, http.StatusOK, meStatus(t, e.h, old.jar), "the session the account already held still works")
}

func linkedWithoutATwin(t *testing.T, e *ssoEnv) {
	t.Helper()
	require.Equal(t, 1, e.accountsAt(t, e.who.Email), "one account holds the address, not a twin of it")
	signedInAs(t, e, e.held.ID.String())
	require.Equal(t, e.who.Subject, e.d.own(e.reloadHeld(t)))
}

// recreatedAfterDelete: the person is signed in as a new account that holds the
// address and the subject; the deleted row stays, with its id, under a retired
// address and no subject; both rows' audit entries say so, and neither holds the
// address or a subject.
func recreatedAfterDelete(t *testing.T, e *ssoEnv) {
	t.Helper()
	fresh, ok := findUser(t, e.h, e.who.Email)
	require.True(t, ok)
	require.NotEqual(t, e.held.ID, fresh.ID, "a fresh row, not the deleted one brought back")
	require.Nil(t, fresh.DeletedAt)
	require.Equal(t, user.RoleUser, fresh.Role)
	require.Equal(t, e.who.Subject, e.d.own(fresh))
	require.Empty(t, e.d.other(fresh))
	require.Equal(t, e.who.Name, fresh.DisplayName)
	signedInAs(t, e, fresh.ID.String())

	old := e.reloadHeld(t)
	require.NotNil(t, old.DeletedAt, "the old row stays deleted")
	require.Equal(t, "deleted-"+e.held.ID.String()+"@invalid", old.Email, "the old row's address is retired")
	require.Empty(t, old.OIDCSubject)
	require.Empty(t, old.SAMLSubject)
	require.Equal(t, e.held.DisplayName, old.DisplayName, "the old row keeps its name")

	require.Contains(t, e.auditActions(t), "email_released")
	var replaced bool
	for _, en := range e.h.entriesFor(t, "user", fresh.ID) {
		if en.Action == "replaced_deleted_user" {
			replaced = true
			require.Equal(t, e.held.ID.String(), en.After["previous_user_id"])
		}
	}
	require.True(t, replaced, "the new row says which deleted row it replaced")
	for _, id := range []uuid.UUID{e.held.ID, fresh.ID} {
		raw := e.h.rawAudit(t, id)
		require.NotContains(t, raw, e.who.Subject, "the audit trail never holds the subject")
		require.NotContains(t, raw, e.who.Email, "the audit trail never holds the address")
	}
}

// deletedRowUntouched: a refused sign-in leaves the deleted row as it was.
func deletedRowUntouched(t *testing.T, e *ssoEnv) {
	t.Helper()
	got := e.reloadHeld(t)
	require.NotNil(t, got.DeletedAt)
	require.Equal(t, e.held.Email, got.Email, "the address is not retired")
	require.Equal(t, e.d.own(e.held), e.d.own(got))
	require.Equal(t, e.d.other(e.held), e.d.other(got))
	require.Equal(t, 1, e.accountsAt(t, e.held.Email))
}

func nothingBound(t *testing.T, e *ssoEnv) {
	t.Helper()
	got := e.reloadHeld(t)
	require.Empty(t, e.d.own(got), "nothing is bound")
	require.Equal(t, e.held.DisplayName, got.DisplayName, "nothing is overwritten")
	require.Equal(t, 1, e.accountsAt(t, e.held.Email))
}

func otherBindingKept(t *testing.T, e *ssoEnv) {
	t.Helper()
	got := e.reloadHeld(t)
	require.Empty(t, e.d.own(got))
	require.Equal(t, "the-other-idp-subject", e.d.other(got), "the account's own identity is untouched")
	require.Equal(t, e.held.DisplayName, got.DisplayName)
}

func relinked(t *testing.T, e *ssoEnv) {
	t.Helper()
	signedInAs(t, e, e.held.ID.String())
	require.Equal(t, e.who.Subject, e.d.own(e.reloadHeld(t)))
	require.Contains(t, e.auditActions(t), e.d.relinkedAction)
}

func oldSubjectKept(t *testing.T, e *ssoEnv) {
	t.Helper()
	require.Equal(t, "the-old-subject", e.d.own(e.reloadHeld(t)))
}

// ── Runner ───────────────────────────────────────────────────────────────────

func TestSSOParity_SignIn(t *testing.T) {
	for _, row := range ssoRows() {
		t.Run(row.name, func(t *testing.T) {
			for _, d := range ssoDrivers {
				want := row.saml
				if d.name == "oidc" {
					want = row.oidc
				}
				t.Run(d.name, func(t *testing.T) { runSSORow(t, row, d, want) })
			}
		})
	}
}

func runSSORow(t *testing.T, row ssoRow, d ssoDriver, want ssoWant) {
	h, cleanup := newHarness(t)
	defer cleanup()
	if row.setup != nil {
		row.setup(t, h)
	}
	e := &ssoEnv{h: h, d: d}
	e.idp = d.setup(t, h)
	if row.seed != nil {
		row.seed(t, e)
	}
	if row.person != nil {
		e.who = row.person(e)
	} else {
		email := "new-person@test.local"
		if e.held.Email != "" {
			email = e.held.Email
		}
		e.who = ssoPerson{Subject: "sub-" + d.name + "-person", Email: email, Name: "IdP Name"}
	}
	e.logs = captureLogs(t)
	e.res = e.idp.signIn(t, e.who)

	// The harness runs in one transaction: a refusal that fails a write leaves it
	// aborted, and what is read afterwards says nothing about the handler.
	_, txErr := h.tx.ExecContext(context.Background(), `SELECT 1`)
	t.Run("transaction", func(t *testing.T) {
		if want.abortsTx {
			require.Error(t, txErr, "the row says the sign-in aborts the harness transaction; it does not, so drop abortsTx")
		} else {
			require.NoError(t, txErr, "the sign-in aborted the harness transaction; the checks below would pass or fail by accident. Mark the row abortsTx")
		}
	})
	aborted := txErr != nil

	t.Run("outcome", func(t *testing.T) {
		if want.pending != "" {
			pendingSSO(t, want.pending, row.name)
		}
		require.Equal(t, http.StatusSeeOther, e.res.Status)
		require.Equal(t, want.code, e.res.code(), "location %q", e.res.Location)
		require.Equal(t, want.step, e.res.step(), "location %q", e.res.Location)
		switch {
		case want.code != "":
		case want.step != "":
			require.Equal(t, http.StatusForbidden, meStatus(t, h, e.res.Cookies), "parked at a step is not signed in yet")
		default:
			require.Equal(t, "/", e.res.Location)
			require.Equal(t, http.StatusOK, meStatus(t, h, e.res.Cookies))
		}
	})

	if want.code != "" {
		// A refused sign-in leaves nobody signed in, and the answer to "who am I?"
		// is 401 whatever cookie the browser holds: SAML leaves none; OIDC leaves
		// the pre-login session, which has no user and so is not a session (audit
		// F12).
		t.Run("no session", func(t *testing.T) {
			if want.pending != "" {
				pendingSSO(t, want.pending, row.name)
			}
			if aborted {
				t.Skip("the harness transaction is aborted, so the session lookup fails whatever the handler did")
			}
			require.Equal(t, http.StatusUnauthorized, meStatus(t, h, e.res.Cookies))
		})
	}

	if want.check != nil {
		t.Run("after", func(t *testing.T) {
			if aborted {
				t.Skip("the harness transaction is aborted, so nothing can be read back")
			}
			if want.pending != "" {
				pendingSSO(t, want.pending, row.name)
			}
			if want.checkPending != "" {
				pendingSSO(t, want.checkPending, row.name)
			}
			want.check(t, e)
		})
	}

	t.Run("log", func(t *testing.T) {
		out := e.logs.String()
		for _, secret := range []string{e.who.Email, e.who.Subject, e.who.Name} {
			if secret == "" { // a person who sends no address has none to leak
				continue
			}
			require.NotContains(t, out, secret, "the log never holds the person's address, subject or name")
		}
		// Both checks above and below are true today and run whatever is pending.
		// The handler's own ERROR after an aborted transaction is the harness's.
		if !aborted {
			require.NotContains(t, out, "level=ERROR", "a refusal is not a server fault")
		}
		if want.code != "" && d.logsRefusals {
			var found bool
			for _, line := range strings.Split(out, "\n") {
				require.Less(t, len(line), 1024, "every line is bounded")
				if strings.Contains(line, "level=WARN") && strings.Contains(line, "code="+want.code) {
					found = true
				}
			}
			require.True(t, found, "a WARN line names the code %q; log:\n%s", want.code, out)
		}
	})
}
