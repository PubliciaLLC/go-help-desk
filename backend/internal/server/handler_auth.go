package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/crewjam/saml/samlsp"
	"github.com/google/uuid"
	"github.com/gorilla/sessions"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	authmw "github.com/publiciallc/go-help-desk/backend/internal/middleware"
)

// POST /api/v1/auth/local/login
func (s *Server) handleLocalLogin(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}

	// The password is checked FIRST, and a correct one is honoured even when
	// the budget is spent.
	//
	// Refusing on the count before verifying — which this did — let any
	// anonymous caller lock any account out of its own login just by knowing
	// the email address and sending wrong guesses. Verified: three guesses,
	// then the real user's correct password answered 429. That is the very
	// property this change criticised in the address-keyed version, on a key
	// that is far easier to learn than an IP.
	//
	// Ordering it this way costs nothing real. bcrypt is what actually limits
	// password guessing — every attempt burns tens of milliseconds of server
	// CPU whatever the counter says — so the counter's job is to stop sustained
	// wrong guessing, not to be the primary cost. It cannot be used to deny
	// anyone their own account, because the correct password always works.
	//
	// (TOTP is the opposite case: verification is a cheap HMAC, so there the
	// count has to gate before the check. It does — see ClaimMFAAttempt.)
	//
	// What the counter could NOT do on its own is limit guessing, and
	// measuring it said so: with a limit of three, eight wrong guesses
	// answered 401 401 401 429 429 429 429 429, and every one of those 429s
	// had still run the password check. Ignore the status code and the
	// guesses were unlimited, bounded only by bcrypt — ten to fifteen a
	// second per core. MFA is off by default, so on most instances that was
	// the whole of the online defence.
	//
	// Those rules hold for an account that may use a password. A SAML-only
	// account (saml_enabled, not an administrator) is a wrong password in every
	// respect: counted, tarpitted and refused over budget (S-19).
	//
	// So an account over its budget waits before the password is checked.
	// Measured, that costs a serial attacker about twenty times and costs one
	// with a couple of hundred parallel connections nothing — a request that
	// cannot get its turn goes ahead rather than being refused. Tarpit has
	// the numbers and the reasoning for that trade. What it keeps is the
	// property this ordering exists for: the right password always works, and
	// nothing here can be used to keep somebody out of their own account.
	loginKey := "login:" + loginRateKey(body.Email)

	s.tarpitIfExceeded(r.Context(), loginKey)

	// Read before the check. A failed read is a 500 and counts no failure: the
	// answer must not depend on the address, and it is not the password's fault.
	samlOn, err := s.adminSvc.ReadSAMLEnabled(r.Context())
	if err != nil {
		handleError(w, err)
		return
	}
	u, err := s.users.VerifyPasswordForSignIn(r.Context(), s.signInClient(r), body.Email, body.Password, samlOn)
	if errors.Is(err, user.ErrPasswordResetRequired) {
		// The password was right, so this is not a failed guess: it is not
		// counted, and it does not reset the counter either. It costs the same
		// as a wrong password (see VerifyPasswordForSignIn).
		//
		// Where the person goes from here depends on whether the server can send
		// a reset link (#451). If it can, the link is sent now, by the same
		// request the "Forgot password" page makes (#453, Erik 2026-10-19), so
		// they are not left to find the page; if it cannot, an administrator
		// has to do it.
		//
		// Only here, after the password was verified: a wrong password never
		// reaches this branch, so this cannot be used to mail somebody else.
		// Timing: the work added is one queue insert; the mail itself is sent
		// by the outbox worker, off the request. The 403 already tells the
		// caller the password was right, so there is nothing for timing to hide.
		//
		// Counted against the same per-address budget as "Forgot password", and
		// the per-account budget applies when the worker sends. Over the budget
		// nothing more is queued, and neither is anything when the queue insert
		// fails; the message then says so rather than claiming a mail was sent.
		resetByEmail := s.passwordResetAvailable(r.Context())
		queued := resetByEmail && allowQuietly(r.Context(), s.loginLimiter, forgotPasswordKey(r)) &&
			s.requestPasswordReset(r.Context(), u.Email)
		Error(w, http.StatusForbidden, "password_reset_required", passwordResetRequiredMessage(resetByEmail, queued))
		return
	}
	if errors.Is(err, user.ErrLocalAuthNotAllowed) {
		// The right password for an account that must use SAML. It is answered
		// and counted exactly as a wrong one (S-19); this log is for operators,
		// who otherwise cannot tell "forgot password" from "must use SAML".
		slog.InfoContext(r.Context(), "password sign-in refused: the account must use SAML", "user_id", u.ID)
	}
	if err != nil {
		// Only failures are counted, and the refusal happens here rather than
		// before the check, so a legitimate user is never held out.
		if r.Context().Err() != nil && errors.Is(err, context.Canceled) {
			return // it hung up before its password was checked: not a guess, not a fault
		}
		if errors.Is(err, user.ErrBusy) {
			passwordCheckBusy(w)
			return // nor is this: no password was checked
		}
		if signInFailureIsFault(err) {
			// A store fault, not a wrong password. Logged by its SQLSTATE alone: the
			// store's error names the address it was looking up, so its text is not.
			slog.ErrorContext(r.Context(), "reading the account for a sign-in failed", "sqlstate", sqlStateOf(err))
			// Not counted, and not a wrong password: the fault does not depend on
			// whether the address has an account, so it is no oracle.
			Error(w, http.StatusInternalServerError, "internal_error", "an internal error occurred")
			return
		}
		if !s.countFailedSignIn(w, r, loginKey, u.ID) {
			return
		}
		Error(w, http.StatusUnauthorized, "invalid_credentials", "invalid email or password")
		return
	}

	// The second-factor gate, after a valid password. What is owed is decided
	// by auth.SecondStep, which also explains the TOTP-first order and the
	// stranded refusal.
	// The password was right, so prior failures for this address stop counting.
	s.resetLoginLimit(r.Context(), loginKey)

	passkeys, err := s.passkeyStore.CountForUser(r.Context(), u.ID)
	if err != nil {
		handleError(w, err)
		return
	}

	// auth.SecondStep decides what is owed (it is shared with signup
	// verification, SAML and OIDC). A stranded account is refused here, after
	// the limiter reset so it never counts as a failed attempt, and before any
	// session is written.
	role := string(u.Role)
	enforced, err := s.adminSvc.MFARequiredFor(r.Context(), role)
	if err != nil {
		handleError(w, err)
		return
	}
	passkeyReq, err := s.passkeyRequiredFor(r.Context(), role)
	if err != nil {
		handleError(w, err)
		return
	}
	owed := auth.SecondStep(auth.SignInFacts{
		Enforced:        enforced,
		PasskeyRequired: passkeyReq,
		PasskeysUsable:  s.passkeysAvailable(),
		HasTOTP:         u.MFAEnabled,
		Passkeys:        int(passkeys),
	})
	if owed.Stranded {
		Error(w, http.StatusForbidden, "passkey_unavailable",
			"Your passkey can't be used on this server right now. Ask an administrator to reset your sign-in factors.")
		return
	}

	now := time.Now()
	sd := auth.SessionData{
		UserID:      u.ID,
		Role:        u.Role,
		MFAPassed:   owed.Passed(),
		PasskeyOwed: owed.PasskeyOwed(),
		PasskeyHeld: owed.PasskeyHeld(),
		ProvedWith:  "password",
		// The password was just checked, so this is a proof (C-02), on the
		// half-signed-in session too: that is what lets a person compelled to
		// enrol do it, the pending window never outlasting the proof.
		ProvedAt: now,

		MustChangePassword: u.MustChangePassword,
		// Not the raw flag: see auth.SessionData.PasswordChangeNeedsNoFactor.
		PasswordChangeNeedsNoFactor: u.MustChangePassword && !owed.TOTP && !owed.Passkey,
	}
	// The limit is chosen here, where we know which factor is owed: five
	// minutes to type a code, fifteen to install an app or register a key.
	if !sd.MFAPassed {
		sd.PendingUntil = auth.PendingDeadline(now, owed.Enrol || owed.PasskeyEnrol)
	}

	// The epoch came with the hash the password was checked against, in one
	// row: a recovery that commits after that read leaves this session stale.
	if err := s.startSession(w, r, sd, u.SessionEpoch); err != nil {
		handleError(w, err)
		return
	}

	JSON(w, http.StatusOK, map[string]any{
		"user":                      u,
		"mfa_needed":                owed.TOTP,
		"passkey_needed":            owed.Passkey,
		"mfa_enrollment_needed":     owed.Enrol,
		"passkey_enrollment_needed": owed.PasskeyEnrol,
		"password_change_required":  u.MustChangePassword,
	})
}

// countFailedSignIn counts one failed password against the address's budget.
// It logs the failure (reason invalid_credentials, or locked when the budget
// refused it) and, when the account exists and this failure is the one that
// spent the window, writes a login_throttled entry on the account. It returns
// false after it has answered the request with the refusal; the caller then
// stops. userID is uuid.Nil for an address with no account, which is logged
// and never audited.
//
// The log names the account by id when the address matched one, and the client
// address; it never carries the limiter key (a hash of the typed address, which
// is dictionary-attackable), the typed address, or the password. The response
// is the caller's and is not changed here: whatever the budget says, the client
// sees what it always saw.
func (s *Server) countFailedSignIn(w http.ResponseWriter, r *http.Request, key string, userID uuid.UUID) bool {
	ctx := r.Context()
	tk, err := s.loginLimiter.Take(ctx, key)
	if err != nil {
		handleError(w, err)
		return false
	}
	attrs := []any{"client_addr", authmw.ClientAddr(r)}
	if userID != uuid.Nil {
		attrs = append(attrs, "user_id", userID)
	}
	if !tk.Allowed {
		slog.InfoContext(ctx, "local sign-in failed", append(attrs, "reason", "locked")...)
		tooManyAttempts(w, tk.RetryAfter)
		return false
	}
	slog.InfoContext(ctx, "local sign-in failed", append(attrs, "reason", "invalid_credentials")...)
	if tk.Reached && userID != uuid.Nil && s.auditStore != nil {
		// Off the response path: the attempt that spends the window must answer
		// as fast as the same attempt for an address with no account.
		s.writeAuditInBackground(ctx, audit.Entry{
			ID: uuid.New(), EntityType: "user", EntityID: userID,
			Action: "login_throttled", CreatedAt: time.Now(),
			After: map[string]any{
				"count":          tk.Count,
				"window_seconds": int(s.loginLimiter.Window().Seconds()),
			},
		})
	}
	return true
}

// writeAuditInBackground writes an audit entry off the response path, as
// recordPasskeyUse writes a key's last use. The write is not cancelled with the
// request, so the entry is not lost when the response has gone; it is bounded
// by backgroundWriteTimeout, so a hung database cannot hold the goroutine. s.bg
// lets a test wait for it (WaitBackgroundForTest).
func (s *Server) writeAuditInBackground(reqCtx context.Context, e audit.Entry) {
	s.bg.Add(1)
	go func() {
		defer s.bg.Done()
		ctx, cancel := context.WithTimeout(context.WithoutCancel(reqCtx), backgroundWriteTimeout)
		defer cancel()
		if err := s.auditStore.Create(ctx, e); err != nil {
			slog.ErrorContext(ctx, "writing audit entry failed", "entity_type", e.EntityType, "entity_id", e.EntityID, "action", e.Action, "error", err)
		}
	}()
}

// passwordCheckBusy answers a password that was not checked because too many
// others were (user.ErrBusy): 503, and when to try again.
func passwordCheckBusy(w http.ResponseWriter) {
	w.Header().Set("Retry-After", strconv.Itoa(int(user.CheckWait.Seconds())))
	Error(w, http.StatusServiceUnavailable, "sign_in_busy", user.ErrBusy.Error())
}

// signInFailureIsFault reports whether a failed VerifyPasswordForSignIn is a
// fault reading the account, rather than one of the outcomes a sign-in is meant
// to have: no such address, a wrong password, a disabled account, or the two
// refusals that carry the account.
func signInFailureIsFault(err error) bool {
	for _, known := range []error{
		user.ErrNotFound, user.ErrInvalidCredentials, user.ErrUserDisabled, user.ErrLocalAuthNotAllowed,
	} {
		if errors.Is(err, known) {
			return false
		}
	}
	return true
}

// sqlStateOf is the SQLSTATE of a database error, or "none" when the error
// carries none. It is the only thing about a store fault that is logged.
func sqlStateOf(err error) string {
	var st interface{ SQLState() string }
	if errors.As(err, &st) && st.SQLState() != "" {
		return st.SQLState()
	}
	return "none"
}

// passwordResetRequiredMessage is what a person whose password hash is too old
// to be used (#453) is told to do. With email on, the reset link has just been
// sent; with email on but nothing queued (budget spent, or the queue failed) it
// says so; without email, only an administrator can help.
func passwordResetRequiredMessage(resetByEmail, queued bool) string {
	const head = "Your password was saved in an older, weaker form and must be reset before you can sign in. "
	if resetByEmail && !queued {
		return head + "We could not send a reset link just now. Try again in a minute, or ask an administrator."
	}
	if resetByEmail {
		return head + "We have emailed you a link to choose a new password: check your email. " +
			"If it does not arrive, choose \"Forgot password\" on the sign-in page to be sent another, " +
			"or ask an administrator to reset it for you."
	}
	return head + "Ask an administrator to reset it for you. " +
		"(\"Forgot password\" is not available because this server cannot send email.)"
}

// POST /api/v1/auth/local/logout
//
// The cookie is always expired: the person asked to sign out, and the browser
// must forget the id whatever the server could do. A row that cannot be deleted
// or read is still a 500 internal_error, logged, not a 204 that tells the person
// the session ended while the server may still hold it; that row lives until it
// expires or is revoked. A read fault reaches here through SessionAuth
// (middleware.LogoutPath), which lets this route answer it.
func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	session, err := s.sessions.Get(r, auth.SessionName)
	if err != nil {
		// No row id was read, so the store deletes nothing here: the save only
		// expires the cookie.
		slog.ErrorContext(r.Context(), "reading the session at logout failed", "error", err)
		session.Options = &sessions.Options{MaxAge: -1}
		if err := session.Save(r, w); err != nil {
			slog.ErrorContext(r.Context(), "expiring the cookie at logout failed", "error", err)
		}
		Error(w, http.StatusInternalServerError, "internal_error", "an internal error occurred")
		return
	}
	session.Options = &sessions.Options{MaxAge: -1}
	if err := session.Save(r, w); err != nil {
		slog.ErrorContext(r.Context(), "ending a session at logout failed", "error", err)
		Error(w, http.StatusInternalServerError, "internal_error", "an internal error occurred")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// POST /api/v1/auth/local/mfa/verify
func (s *Server) handleMFAVerify(w http.ResponseWriter, r *http.Request) {
	a := authmw.GetActor(r)
	if a == nil || a.UserID == uuid.Nil {
		Error(w, http.StatusUnauthorized, "unauthorized", "not logged in")
		return
	}
	// A restricted session in a role that requires a passkey (S1). When the
	// account holds a key, a code does not lift the restriction: the role asks
	// for the key, and the cleanup screen offers it. Refused before the attempt
	// is spent or the code is checked, so nothing about the account is learned
	// from it. When it holds none, the code is checked as usual and, if right,
	// leaves the session where a password-and-code sign-in in that role stands:
	// owing a first passkey, which the enrolment routes then take.
	owesKey := false
	if a.CleanupOnly {
		required, err := s.passkeyRequiredFor(r.Context(), string(a.Role))
		if err != nil {
			handleError(w, err)
			return
		}
		if required {
			n, err := s.passkeyStore.CountForUser(r.Context(), a.UserID)
			if err != nil {
				handleError(w, err)
				return
			}
			if n > 0 {
				Error(w, http.StatusForbidden, "passkey_required",
					"Your role requires a passkey. Verify with a passkey, or end the sessions that did not use MFA. If you no longer have your passkey, ask an administrator to remove it.")
				return
			}
			owesKey = true
		}
	}
	var body struct {
		Code string `json:"code"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	// Counted on the user row, not in memory: a counter a restart clears is
	// not a limit on a six-digit secret, and per-process counters multiply by
	// the replica count. Keyed on the account under attack, so no proxy
	// topology obscures it.
	//
	// There is no anonymous lockout vector: reaching this endpoint requires a
	// session that already passed the password, so burning someone's budget
	// means you already hold their password — an alarm, not a denial of
	// service.
	//
	// Spent before the code is checked, not counted after it. The old order
	// left a window: forty parallel wrong codes all read "not locked" and
	// thirty-six of them were verified, against a limit of five.
	if err := s.users.ClaimMFAAttempt(r.Context(), a.UserID); err != nil {
		var locked *user.MFALockedError
		if errors.As(err, &locked) {
			tooManyAttempts(w, locked.RetryAfter)
			return
		}
		handleError(w, err)
		return
	}

	// A right code whose time step was already accepted (S-21) is refused with
	// the same status and code as a wrong one: the code stays invalid_mfa_code,
	// because a 401 on a held session sends the browser to sign-in
	// (REFUSED_PROOF in the client). Only the message says why. The refusal
	// spent the attempt. A right code clears the count inside
	// VerifyMFACodeSecret, in the statement that records its step.
	secret, err := s.users.VerifyMFACodeSecret(r.Context(), a.UserID, body.Code)
	if errors.Is(err, user.ErrMFACodeUsed) {
		Error(w, http.StatusUnauthorized, "invalid_mfa_code",
			"That code has already been used. Wait for your authenticator app to show a new code, then enter it.")
		return
	}
	if errors.Is(err, user.ErrMFAInvalidCode) || errors.Is(err, user.ErrMFANotEnabled) {
		Error(w, http.StatusUnauthorized, "invalid_mfa_code", "invalid TOTP code")
		return
	}
	if err != nil {
		handleError(w, err)
		return
	}
	// Read from the session the sign-in created: whether this sign-in must end
	// with a passkey is a fact of how it began, never recomputed from the
	// settings, so a policy change cannot alter a session that exists (#616c).
	session, _ := s.sessions.Get(r, auth.SessionName)
	prev, _ := session.Values[auth.SessionDataKey].(auth.SessionData)
	proved := "totp:" + auth.TOTPFingerprint(secret)
	now := time.Now()
	sd := afterTOTPProof(prev, a, proved, now)
	if owesKey {
		sd = sd.OwingPasskeyAfterCode(now)
	}
	if err := s.writeSession(w, r, sd); err != nil {
		handleError(w, err)
		return
	}
	if owesKey {
		JSON(w, http.StatusOK, map[string]bool{"passkey_enrollment_needed": true})
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// afterTOTPFields is the session a correct TOTP code leaves behind, apart from
// when it counts as proved. The code proves a factor (FactorVerified), and
// passes MFA unless the sign-in owes a passkey. A pending session keeps the
// deadline it was given: a code does not buy more time to register the key
// (#452), and a zero deadline would read as expired.
//
// proved is the ProvedWith for the secret the code was checked against
// ("totp:" and its fingerprint).
//
// ProvedAt is carried and nothing here decides it: the two callers differ in
// exactly that, which is the point of the split below.
func afterTOTPFields(prev auth.SessionData, a *authmw.Actor, proved string) auth.SessionData {
	sd := auth.SessionData{
		UserID:         a.UserID,
		Role:           a.Role,
		MFAPassed:      !prev.PasskeyOwed,
		FactorVerified: true,
		ProvedWith:     proved,
		PasskeyOwed:    prev.PasskeyOwed,
		PasskeyHeld:    prev.PasskeyHeld,
		ProvedAt:       prev.ProvedAt,
		ProvedBySSO:    prev.ProvedBySSO,

		MustChangePassword: a.MustChangePassword,
	}
	if !sd.MFAPassed {
		sd.PendingUntil = prev.PendingUntil
	}
	return sd
}

// afterTOTPProof is afterTOTPFields for a code from a factor the account
// already had, at sign-in or mid-session (POST /auth/local/mfa/verify): the
// person has just shown the second factor, so it is a proof (C-02).
func afterTOTPProof(prev auth.SessionData, a *authmw.Actor, proved string, now time.Time) auth.SessionData {
	sd := afterTOTPFields(prev, a, proved)
	sd.ProvedAt, sd.ProvedBySSO = now, false
	return sd
}

// afterTOTPEnrol is afterTOTPFields for the confirmation of a factor the
// session has just enrolled. It is NOT a proof and carries the earlier one
// (C-02): a borrowed session that enrols its own authenticator must not walk
// away with a fresh proof, or the enrolment would be the way round the rule
// that guards credentials.
func afterTOTPEnrol(prev auth.SessionData, a *authmw.Actor, proved string) auth.SessionData {
	return afterTOTPFields(prev, a, proved)
}

// GET /api/v1/auth/saml/login — starts a fresh SAML sign-in at the IdP.
//
// It calls HandleStartAuthFlow directly. mw.ServeHTTP serves only the
// metadata and ACS paths and 404s everything else (#390), and redirecting to
// /saml/complete instead would let a "token" cookie already in the browser
// answer for the IdP: a spent one would send the person to
// /login?error=sso_session_used with no way to start over.
//
// The library records r.URL as where the browser goes after the ACS, so the
// URL is replaced with /saml/complete: left as /saml/login, every successful
// assertion would start another sign-in. It is a bare path on purpose. An
// absolute URL built from the request would take its host from the Host
// header and its scheme from r.TLS, which is nil behind a TLS-terminating
// proxy, so the browser would be sent to http:// and its Secure "token"
// cookie would not go with it. Nothing from the query is read, so this route
// cannot be pointed anywhere else.
//
// The one thing read from the query is the flag "reauth=1" (C-02): the sign-in
// is a re-authentication, so the provider is told to ask for credentials
// (ForceAuthn, on a copy of the service provider for this request alone). The
// flag is recorded with the request's ID in the library's signed tracking
// cookie. The ACS compares that ID with the one the signed assertion answers,
// and only a match is held to a fresh AuthnInstant and proves who is there. An
// ordinary sign-in proves nothing, whatever time it carries.
func (s *Server) handleSAMLLogin(w http.ResponseWriter, r *http.Request) {
	mw := s.samlHTTP()
	if mw == nil {
		Error(w, http.StatusServiceUnavailable, "saml_not_configured", "SAML is not configured")
		return
	}
	r2 := r.Clone(r.Context())
	r2.URL = &url.URL{Path: samlCompletePath}
	if r.URL.Query().Get("reauth") == "1" {
		r2.URL.RawQuery = samlReauthQuery
		// A value copy: the middleware is shared by every request and must not
		// be told to force authentication for the next person.
		forced := *mw
		force := true
		forced.ServiceProvider.ForceAuthn = &force
		mw = &forced
	}
	mw.HandleStartAuthFlow(w, r2)
}

// samlReauthQuery is the query /saml/complete is sent back to when the sign-in
// was started as a re-authentication.
const samlReauthQuery = "reauth=1"

const samlCompletePath = "/api/v1/auth/saml/complete"

// maxSAMLACSBody caps what the ACS reads. A real response, even signed and
// encrypted with a certificate chain, is tens of KiB; the route is
// unauthenticated and exempt from the origin guard.
const maxSAMLACSBody = 256 << 10

// POST /api/v1/auth/saml/acs — assertion consumer service.
func (s *Server) handleSAMLACS(w http.ResponseWriter, r *http.Request) {
	mw := s.samlHTTP()
	if mw == nil {
		Error(w, http.StatusServiceUnavailable, "saml_not_configured", "SAML is not configured")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxSAMLACSBody)
	// Read the form here, as the library's own ACS does, to see what it would
	// see: the library resolves an artifact (SAMLart, from the query or the body)
	// by calling the identity provider's artifact endpoint with http.DefaultClient,
	// which has no timeout, for whoever posts one. The artifact binding is not
	// supported and not advertised, so the request is refused here, before the
	// library can send anything anywhere. Through OnError so it is logged and
	// answered like every other refusal at the ACS.
	if err := r.ParseForm(); err != nil {
		mw.OnError(w, r, err)
		return
	}
	if r.Form.Has("SAMLart") {
		mw.OnError(w, r, errSAMLArtifact)
		return
	}
	// Which of this browser's requests asked for re-authentication, from the
	// signed tracking cookies. On a copy, as in handleSAMLLogin.
	session, ok := mw.Session.(samlsp.CookieSessionProvider)
	codec, ok2 := session.Codec.(auth.HandoverCodec)
	if !ok || !ok2 {
		handleError(w, errors.New("SAML session provider is not the hand-over cookie"))
		return
	}
	for _, tr := range mw.RequestTracker.GetTrackedRequests(r) {
		if tr.URI == samlCompletePath+"?"+samlReauthQuery {
			codec.ReauthRequestIDs = append(codec.ReauthRequestIDs, tr.SAMLRequestID)
		}
	}
	session.Codec = codec
	acs := *mw
	acs.Session = session
	acs.ServeHTTP(w, r)
}

// errSAMLArtifact is why the ACS turned a request away: it carries an artifact.
var errSAMLArtifact = errors.New("the SAML artifact binding is not supported")

// GET /api/v1/auth/saml/metadata — SP metadata XML for IdP registration.
func (s *Server) handleSAMLMetadata(w http.ResponseWriter, r *http.Request) {
	mw := s.samlHTTP()
	if mw == nil {
		Error(w, http.StatusServiceUnavailable, "saml_not_configured", "SAML is not configured")
		return
	}
	buf, err := xml.MarshalIndent(auth.SPMetadata(&mw.ServiceProvider), "", "  ")
	if err != nil {
		handleError(w, fmt.Errorf("encoding SP metadata: %w", err))
		return
	}
	w.Header().Set("Content-Type", "application/samlmetadata+xml")
	_, _ = w.Write(buf)
}

// POST /api/v1/auth/saml/slo — landing for a single-logout request.
//
// Single logout is not supported and the SP metadata does not advertise it;
// metadata before 1.3.0 did, so an identity provider registered from it may
// still post here. The request is not read and no session is ended: an
// unauthenticated cross-site POST that signs people out is a logout CSRF, and
// checking a signed LogoutRequest is the single-logout feature itself. It does
// not depend on SAML being loaded, and reads no body and no cookie.
func (s *Server) handleSAMLSLO(w http.ResponseWriter, r *http.Request) {
	http.Redirect(w, r, "/login?error=saml_logout_unsupported", http.StatusSeeOther)
}

// GET /api/v1/auth/saml/complete — post-ACS landing page.
// crewjam redirects here after a successful assertion. RequireAccount injects
// the SAML session into the context; we then convert it to an app session.
func (s *Server) handleSAMLComplete(w http.ResponseWriter, r *http.Request) {
	mw := s.samlHTTP()
	if mw == nil {
		Error(w, http.StatusServiceUnavailable, "saml_not_configured", "SAML is not configured")
		return
	}
	// Without a token cookie the library starts a sign-in that returns to this
	// URL. Only handleSAMLLogin starts a re-authentication, so the query goes.
	r = r.Clone(r.Context())
	r.URL.RawQuery = ""
	mw.RequireAccount(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// The library's "token" cookie is a signed JWT, valid for an hour,
		// and RequireAccount accepts it in place of a fresh assertion. It is
		// the library's own credential: revoking an app session (password
		// change, MFA reset, a new factor) cannot reach it, so a browser
		// still holding it could come back here and mint a new app session,
		// with whatever MFA the original assertion claimed (#337).
		//
		// So it is spent here, the moment it has been read, and whatever the
		// sign-in's outcome: this route is the only reader, and the app
		// session written below is the credential from now on.
		//
		// Spent twice: the browser is told to delete the cookie (same name,
		// domain and path the library set it with), and the SHA-256 of its signed
		// input (header.payload) is recorded so a copy presented later is
		// refused (SpendSAMLHandover). Both happen before the user is looked
		// up, so a refused sign-in spends it too.
		//
		// The error branches below are defensive. CookieSessionProvider's
		// DeleteSession can only fail on a malformed cookie lookup, which
		// RequireAccount has just ruled out by reading it, so it is not
		// reachable today; if a different SessionProvider is ever configured,
		// failing closed is the safe default.
		if err := mw.Session.DeleteSession(w, r); err != nil {
			ssoFault(w, r, "SAML", fmt.Errorf("clearing SAML login cookie: %w", err))
			return
		}

		// Spent on the server too, not only in this browser: a copy taken
		// before this hand-over is refused from now on (#337). Detached, like
		// the session revocations: once the row is written, a client that
		// hangs up must not turn it into a 500 for a cookie that is already
		// spent.
		cp, ok := mw.Session.(samlsp.CookieSessionProvider)
		if !ok {
			ssoFault(w, r, "SAML", errors.New("SAML session provider is not cookie-based"))
			return
		}
		c, err := r.Cookie(cp.Name)
		if err != nil {
			ssoFault(w, r, "SAML", fmt.Errorf("reading SAML login cookie: %w", err))
			return
		}

		// The spend key is the signed input (header.payload), never the
		// signature segment. The verifier decodes the signature leniently, so
		// one token has several spellings that all verify (the unused low bits
		// of the last base64 character can be changed); each would hash
		// differently, and a spent cookie could be replayed by respelling its
		// signature (#337). header.payload is covered by the signature byte for
		// byte and cannot be respelled without breaking verification. Not three
		// segments cannot happen after RequireAccount; fail closed anyway.
		parts := strings.Split(c.Value, ".")
		if len(parts) != 3 {
			ssoFault(w, r, "SAML", errors.New("invalid SAML cookie format"))
			return
		}
		spendKey := strings.Join(parts[:2], ".")

		first, err := s.sessions.SpendSAMLHandover(context.WithoutCancel(r.Context()), spendKey)
		if err != nil {
			ssoFault(w, r, "SAML", err)
			return
		}
		if !first {
			slog.Warn("spent SAML hand-over cookie presented again")
			loginRefused(w, r, "sso_session_used")
			return
		}

		s.handleSAMLSession(w, r)
	})).ServeHTTP(w, r)
}

// handleSAMLSession is the inner handler called by RequireAccount once the
// SAML session is validated. It extracts user attributes, upserts the user
// record, and writes the gorilla app session.
func (s *Server) handleSAMLSession(w http.ResponseWriter, r *http.Request) {
	session := samlsp.SessionFromContext(r.Context())
	if session == nil {
		ssoFault(w, r, "SAML", errors.New("no SAML session"))
		return
	}

	claims, ok := session.(samlsp.JWTSessionClaims)
	if !ok {
		ssoFault(w, r, "SAML", errors.New("unexpected SAML session type"))
		return
	}

	// The provider that signed the assertion has to be the one configured now: it
	// can have been changed since the hand-over token was made.
	provider := auth.SAMLProvider(claims.Attributes)
	if provider == "" || provider != s.samlProviderNow() {
		slog.WarnContext(r.Context(), "SAML sign-in refused: the assertion is from a provider that is no longer configured")
		loginRefused(w, r, "sso_session_used")
		return
	}

	// Trimmed as the user service trims before storing, or the lookups below miss.
	nameID := strings.TrimSpace(claims.Subject)
	email, displayName := samlIdentity(nameID, claims.Attributes)

	// When the person was sent to the provider to prove who they are, the
	// provider has to say it asked them just now, and it has to be the same
	// person. Both are decided BEFORE the user is provisioned or updated: a
	// refused re-authentication writes nothing, and the session the person
	// already holds keeps its content (the browser keeps its cookie).
	authnAt := auth.SAMLAuthnInstant(claims.Attributes)
	reauth := auth.SAMLReauth(claims.Attributes)
	if reauth {
		attr, err := s.adminSvc.ReadSAMLAuthTimeAttribute(r.Context())
		if err != nil {
			ssoFault(w, r, "SAML", err)
			return
		}
		if attr != "" {
			// Instead of AuthnInstant, never as well: missing is no proof.
			authnAt = auth.SAMLAuthTime(claims.Attributes, attr)
		}
		current, _ := s.sessions.Get(r, auth.SessionName)
		held, _ := current.Values[auth.SessionDataKey].(auth.SessionData)
		code, err := reauthRefusal(r.Context(), held.UserID, authnAt, time.Now(), func(ctx context.Context) (user.User, error) {
			return s.users.GetBySAMLSubject(ctx, provider, nameID)
		})
		if err != nil {
			ssoFault(w, r, "SAML", err)
			return
		}
		if code != "" {
			loginRefused(w, r, code)
			return
		}
	}

	allowedDomains, err := s.adminSvc.ReadAllowedEmailDomains(r.Context())
	if err != nil {
		ssoFault(w, r, "SAML", err)
		return
	}
	u, err := s.users.UpsertSAMLUser(r.Context(), provider, nameID, email, displayName, allowedDomains)
	if errors.Is(err, user.ErrSAMLRelinkNeedsProof) {
		// An administrator with a password does not move to a new NameID on the
		// provider's word: nothing was written, and nobody is signed in.
		s.promptSAMLRelink(w, r, u, provider, nameID, displayName)
		return
	}
	if err != nil {
		// Every refusal the upsert can make, not just one: a disabled user, a
		// provider that sent no subject or no email, and the rest answered 500
		// "an internal error occurred" and were logged as a fault on this server
		// when only ErrDomainNotAllowed was mapped. Nothing is wrong with this
		// server in any of those cases; the login was refused, and the person needs
		// to be told which. The table is the OIDC callback's (ssoRefusalCode),
		// redirected rather than JSON because this endpoint is reached by a browser
		// following the identity provider. Anything else is a fault.
		if code, ok := ssoRefusalCode(err, "invalid_assertion"); ok {
			loginRefused(w, r, code)
		} else {
			ssoFault(w, r, "SAML", err)
		}
		return
	}

	// The upsert has accepted the sign-in. The domain list is checked again at
	// conversion, whatever the upsert did for a subject it already knew.
	s.convertCopies(r.Context(), u.ID, email, ticket.ConvertedBySAML)

	// Only a re-authentication gives a proof (C-02). Some providers set
	// AuthnInstant to the time the assertion was issued, so on an ordinary
	// sign-in it does not say when the person was last asked.
	if !reauth {
		authnAt = time.Time{}
	} else if _, provider, _ := s.reauthMethods(r.Context(), u); provider != reauthSSOSAML {
		// /me does not offer this account SAML as a way to confirm.
		authnAt = time.Time{}
	}

	// SAML authentication counts as MFA, except for a role that must use a
	// passkey and was not given a passkey-grade assertion (#616c).
	// Two ways an assertion proves a factor: the Entra attribute, and the
	// authentication context of every statement under the profile the
	// administrator chose (#538). Neither makes the sign-in passkey-grade but
	// the attribute's fido or hwk.
	byContext := auth.SAMLAuthnContextMFA(claims.Attributes, s.adminSvc.SAMLMFAProfile(r.Context()))
	factorProved := auth.SAMLAssertedMFA(claims.Attributes) || byContext
	// What an administrator setting this up needs to see: which classes the
	// provider sent and whether they counted. A method name, not a person, so
	// no email and no subject; DEBUG because it runs on every sign-in.
	slog.DebugContext(r.Context(), "SAML sign-in authentication context",
		"classes", auth.SAMLAuthnContextClasses(claims.Attributes), "factor_proved", factorProved)
	to, err := s.signInSSO(w, r, u, factorProved, auth.SAMLAssertedPasskey(claims.Attributes), authnAt)
	if err != nil {
		ssoFault(w, r, "SAML", err)
		return
	}
	http.Redirect(w, r, to, http.StatusSeeOther)
}

// signInSSO writes the session an identity provider's sign-in leaves and
// returns where to send the browser. Shared by SAML and OIDC.
//
// An SSO sign-in counts as having passed MFA, with one exception: a role that
// must use a passkey (#616c). Unless the provider asserted a passkey-grade
// sign-in (auth/ssofactor.go) that role has a passkey step after the SSO: use
// the key it has registered, or register one. The session is then pending
// (MFAPassed false, PasskeyOwed true) and the browser goes to the login page,
// which only chooses which step to show; the server enforces it regardless.
//
// factorProved is the provider asserting MFA ran; a passkey-grade assertion
// implies it. Either sets FactorVerified, which is what lets the session add
// or replace a factor (#333).
//
// asserted is when the provider says it authenticated the person (the OIDC
// auth_time, the AuthnInstant of a SAML re-authentication), zero if it did not
// say: it becomes
// ProvedAt, never later than now (C-02).
func (s *Server) signInSSO(w http.ResponseWriter, r *http.Request, u user.User, factorProved, passkeyGrade bool, asserted time.Time) (string, error) {
	// A single sign-on sign-in, SAML or OIDC, drops any SAML relink this
	// browser had parked. Otherwise a second step that sign-in owes (a
	// passkey) would rewrite ProvedWith and pass as the local proof the parked
	// value waits for, without the password ever being typed.
	held, _ := s.sessions.Get(r, auth.SessionName)
	delete(held.Values, samlRelinkKey)

	now := time.Now()
	sd := auth.SessionData{
		UserID:         u.ID,
		Role:           u.Role,
		MFAPassed:      true,
		FactorVerified: factorProved || passkeyGrade,
		ProvedWith:     "sso",
		ProvedAt:       auth.SSOProvedAt(asserted, now),
		ProvedBySSO:    true,
	}
	to := "/"

	role := string(u.Role)
	passkeyReq, err := s.passkeyRequiredFor(r.Context(), role)
	if err != nil {
		return "", err
	}
	if passkeyReq {
		passkeys, err := s.passkeyStore.CountForUser(r.Context(), u.ID)
		if err != nil {
			return "", err
		}
		owed := auth.SecondStep(auth.SignInFacts{
			Enforced:        true,
			PasskeyRequired: true,
			PasskeysUsable:  true,
			HasTOTP:         u.MFAEnabled,
			Passkeys:        int(passkeys),
			SSO:             true,
			SSOFactorProved: factorProved || passkeyGrade,
			SSOPasskeyGrade: passkeyGrade,
		})
		if !owed.Passed() {
			sd.MFAPassed = false
			sd.PasskeyOwed = owed.PasskeyOwed()
			sd.PasskeyHeld = owed.PasskeyHeld()
			sd.PendingUntil = auth.PendingDeadline(now, owed.PasskeyEnrol)
			// A session pending for a second factor is stamped now, as the
			// password step stamps it, whatever the provider said about when it
			// last authenticated the person: the enrolment routes ask for a
			// recent proof, and an hour-old provider session (the normal case)
			// must not shut the person out of the only step left to them. It
			// buys nothing else: the session can do nothing but enrol or
			// verify, and once signed in it ages from here like any other.
			sd.ProvedAt = now
			to = "/login?sso_step=" + ssoStepCode(owed)
		}
	}

	// u is the account as the sign-in read it: its epoch is the one the
	// provider's assertion was matched against.
	if err := s.startSession(w, r, sd, u.SessionEpoch); err != nil {
		return "", err
	}
	return to, nil
}

// ssoStepCode names the step the login page shows after an SSO sign-in that
// owes one. The page reads it through an allowlist.
func ssoStepCode(o auth.Owed) string {
	switch {
	case o.Passkey:
		return "passkey"
	case o.TOTP:
		return "verify_then_passkey_enroll"
	default:
		return "passkey_enroll"
	}
}

// firstNonEmpty returns the first non-blank string from the arguments.
func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// writeSession stores session data under a NEWLY MINTED session id.
//
// Rotating the id is the whole point, not an implementation detail. The
// callers that matter are privilege changes — login, MFA verification, SAML
// and OIDC callbacks, signup, password change — and reusing the incoming id
// across one of those is session fixation: an attacker obtains a valid id (any
// account will do, including one they signed up for), plants that cookie in a
// victim's
// browser, and when the victim authenticates, the attacker's own cookie is now
// the victim's authenticated session. Verified end to end before this fix: the
// planted cookie returned the victim's identity from /me.
//
// The stateless cookie store this replaced was immune by accident — the cookie
// WAS the state, so logging in overwrote it with a payload the attacker never
// saw. Moving state server-side removes that accident, so the rotation has to
// be deliberate.
//
// OWASP's Session Management guidance puts it as: renew the session identifier
// on any privilege change.
//
// This is a RE-MINT: the new session carries the security epoch of the session
// it replaces (sd.Epoch is overwritten with it), and the account is not read
// again. So a request authenticated with a session before a recovery, whose
// handler gets here after the recovery has committed, mints a session that is
// dead on arrival: its epoch is older than the account's (see GetSession). A
// sign-in, whose session is justified by a credential just checked, uses
// startSession with the epoch read alongside that credential instead.
//
// A re-mint also keeps the end of the session it replaces. Whoever adds a
// caller picks the writer: only startSession gives a new lifetime.
func (s *Server) writeSession(w http.ResponseWriter, r *http.Request, sd auth.SessionData) error {
	_, err := s.rotateSession(w, r, sd)
	return err
}

// rotateSession is writeSession that also returns the id of the row it wrote.
// The write deletes the row the request came in on, so a caller that goes on to
// write under its session (a passkey add, after takePasskeyChallenge has
// re-minted it) must use this id, not the request's.
func (s *Server) rotateSession(w http.ResponseWriter, r *http.Request, sd auth.SessionData) (string, error) {
	// Ignore the decode error: Get always returns a usable session even when an
	// existing cookie can't be decoded. We're replacing it anyway.
	session, _ := s.sessions.Get(r, auth.SessionName)
	replaced, _ := session.Values[auth.SessionDataKey].(auth.SessionData)
	sd.Epoch = replaced.Epoch
	sd.EndsAt = endOf(replaced, sd.UserID)
	if err := s.mintSession(w, r, session, sd); err != nil {
		return "", err
	}
	return session.ID, nil
}

// startSession is writeSession for a sign-in (password, identity provider,
// signup): the only writer that starts a new lifetime (auth.SessionLifetime).
// epoch is the account's security epoch read in the same statement as the
// credential (the row the password hash came from), never read again
// afterwards: a recovery that commits between the two leaves this session
// stale, as it should. A factor or password change is not a sign-in: it uses
// reissueSession or startFreshSession.
func (s *Server) startSession(w http.ResponseWriter, r *http.Request, sd auth.SessionData, epoch int64) error {
	session, _ := s.sessions.Get(r, auth.SessionName)
	sd.Epoch = epoch
	sd.EndsAt = time.Time{}
	return s.mintSession(w, r, session, sd)
}

// reissueSession is writeSession for the caller's own factor change, which may
// have moved the account's epoch: the session continues under epoch, the one
// the change left. A new epoch is not a new sign-in, so the end stays.
func (s *Server) reissueSession(w http.ResponseWriter, r *http.Request, sd auth.SessionData, epoch int64) error {
	session, _ := s.sessions.Get(r, auth.SessionName)
	replaced, _ := session.Values[auth.SessionDataKey].(auth.SessionData)
	sd.Epoch = epoch
	sd.EndsAt = endOf(replaced, sd.UserID)
	return s.mintSession(w, r, session, sd)
}

// endOf is the end a session for id inherits from the one it replaces. A
// session of somebody else, or of nobody, hands nothing on.
func endOf(replaced auth.SessionData, id uuid.UUID) time.Time {
	if replaced.UserID != id {
		return time.Time{}
	}
	return replaced.EndsAt
}

// startFreshSession is reissueSession for a change that has already ended every
// session of the account, the caller's own row included (an own password change
// does). Nothing of the request's is left to replace, so a row that is gone is
// not a refusal here: the new session is minted under the epoch the change
// produced, and the old row, if it is still there, is deleted. The change itself
// refused a caller whose row was gone before it wrote (userstore's
// passwordChangeMayWrite), so the row the change ended is the one this request
// loaded, and the new id is never the old one.
func (s *Server) startFreshSession(w http.ResponseWriter, r *http.Request, sd auth.SessionData, epoch int64) error {
	session, _ := s.sessions.Get(r, auth.SessionName)
	replaced, _ := session.Values[auth.SessionDataKey].(auth.SessionData)
	if session.ID != "" {
		if _, err := s.sessions.Delete(r.Context(), session.ID); err != nil {
			return fmt.Errorf("rotating session: %w", err)
		}
		session.ID = ""
	}
	sd.Epoch = epoch
	sd.EndsAt = endOf(replaced, sd.UserID)
	return s.mintSession(w, r, session, sd)
}

// mintSession stores sd under a newly minted id, replacing the row the
// request's session had. See writeSession.
//
// A request whose own row is already gone was ended while it was in flight (a
// recovery, a sign-out, a factor change that ended it). Minting for it would
// revive a session the owner ended, so it refuses (errSessionEnded, 401) and
// writes nothing: the row the request had loaded is the one thing a re-mint
// may replace. The check and the replacement are one transaction in the store
// (Rotate), so a factor write that ends the row while this waits for the
// account's lock is seen, not raced.
func (s *Server) mintSession(w http.ResponseWriter, r *http.Request, session *sessions.Session, sd auth.SessionData) error {
	if sd.UserID != uuid.Nil {
		if sd.EndsAt.IsZero() {
			sd.EndsAt = time.Now().Add(auth.SessionLifetime)
		} else if !time.Now().Before(sd.EndsAt) {
			return errSessionEnded
		}
	}
	session.Values[auth.SessionDataKey] = sd

	// Decided afresh on every mint. A request can mint twice (a passkey sign-in
	// takes its challenge, then signs in), and the second must not inherit the
	// first one's few minutes. Rounded up, for the cookie only: the row ends at
	// EndsAt exactly.
	opts := *session.Options
	if sd.UserID != uuid.Nil {
		opts.MaxAge = max(1, int(math.Ceil(time.Until(sd.EndsAt).Seconds())))
	}
	session.Options = &opts

	// A half-signed-in session's row and cookie die with its deadline, so an
	// abandoned one does not sit for the full seven days. The deadline in the
	// payload is what is enforced; this is housekeeping. Rounded up and kept
	// above zero, because MaxAge 0 means "use the default" and below 0 deletes.
	if !sd.MFAPassed && sd.UserID != uuid.Nil && !sd.PendingUntil.IsZero() {
		opts.MaxAge = max(1, int(math.Ceil(time.Until(sd.PendingUntil).Seconds())))
	}

	// A session with no user is the pre-login state. Anyone can create one
	// (GET /auth/oidc/login), so it gets a short row rather than seven days.
	if sd.UserID == uuid.Nil {
		opts.MaxAge = int(auth.PreLoginWindow.Seconds())
	}
	if session.ID == "" {
		return session.Save(r, w)
	}
	rotated, err := s.sessions.Rotate(r, w, session)
	if err != nil {
		return fmt.Errorf("rotating session: %w", err)
	}
	if !rotated {
		return errSessionEnded
	}
	return nil
}

// handleAuthProviders returns the sign-in methods the login page can use now.
//
// "Now" is the point (#421). oidc and saml are true when the provider is
// loaded and a sign-in can start, which is what the login routes themselves
// test; they used to echo the settings, so a provider whose identity server
// never answered still got a button that led to a 503. local is always true,
// as before, because the page still shows the password form; local_admin_only
// says that form is limited to administrators (saml_enabled), the same test
// local login applies.
func (s *Server) handleAuthProviders(w http.ResponseWriter, r *http.Request) {
	type Provider struct {
		Name    string `json:"name"`
		Enabled bool   `json:"enabled"`
	}

	JSON(w, http.StatusOK, struct {
		Providers      []Provider `json:"providers"`
		LocalAdminOnly bool       `json:"local_admin_only"`
		// Passkeys is false when BASE_URL cannot be a relying-party id
		// (#494), so the page does not offer a key it cannot check. Public
		// on purpose: the reason is not, and only goes to administrators.
		Passkeys bool `json:"passkeys"`
		// PasswordReset is true when "Forgot password" can work (#451): the
		// server can send the link. The sign-in page shows the link only then.
		PasswordReset bool `json:"password_reset"`
	}{
		Providers: []Provider{
			{Name: "local", Enabled: true},
			{Name: "saml", Enabled: s.samlReachableNow()},
			{Name: "oidc", Enabled: s.oidcReachableNow()},
		},
		LocalAdminOnly: s.adminSvc.SAMLEnabled(r.Context()),
		Passkeys:       s.passkeysAvailable(),
		PasswordReset:  s.passwordResetAvailable(r.Context()),
	})
}

// loginRateKey derives a fixed-size rate-limit key from a submitted email.
//
// The key is attacker-supplied and every distinct value is retained for the
// length of the window, so using the address itself made live memory a
// function of inbound bandwidth rather than of account count: 1 MiB emails
// cost 1 MiB of heap each for a minute. Hashing bounds it to 32 bytes per
// distinct value regardless of what is sent.
//
// Normalised exactly as the account lookup normalises, so the same account is
// always the same bucket and no casing or padding variant buys a fresh budget.
func loginRateKey(email string) string {
	sum := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(email))))
	return hex.EncodeToString(sum[:])
}
