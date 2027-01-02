package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"
	authmw "github.com/publiciallc/go-help-desk/backend/internal/middleware"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/registration"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// GET /api/v1/auth/signup/status — public; tells the frontend whether to show signup.
//
// open_registration is what Register will do, not the setting: a non-empty
// domain list overrides open registration (registration.Service.Register),
// so the setting alone claimed "anyone may sign up" for an instance that only
// admitted listed domains (#421). restricted_by_domain_list is that override,
// reported so the admin page can say why. Who may sign up is unchanged.
func (s *Server) handleSignupStatus(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	// An unreadable list refuses every address, so it is not "anyone may".
	domains, err := s.adminSvc.ReadAllowedEmailDomains(ctx)
	restricted := err != nil || len(domains) > 0
	saml := s.adminSvc.SAMLEnabled(ctx)
	JSON(w, http.StatusOK, map[string]any{
		// "Require SAML" refuses every signup (signupRefused).
		"enabled":                   s.adminSvc.SelfSignupEnabled(ctx) && !saml,
		"open_registration":         s.adminSvc.OpenRegistrationEnabled(ctx) && !restricted,
		"restricted_by_domain_list": restricted,
		"saml_enabled":              saml,
	})
}

// signupRefused answers and returns true while no account may be made by email
// signup: signup is switched off, or "Require SAML" is on (an account made here
// has only a password, which sign-in would refuse). The signup request and both
// halves of the link ask it, so a link already mailed follows the switches too.
// A read that fails is a 500, not a refusal.
func (s *Server) signupRefused(w http.ResponseWriter, r *http.Request) bool {
	enabled, err := s.adminSvc.ReadSelfSignupEnabled(r.Context())
	if err != nil {
		handleError(w, err)
		return true
	}
	if !enabled {
		Error(w, http.StatusForbidden, "signup_disabled", "self-service signup is not enabled")
		return true
	}
	on, err := s.adminSvc.ReadSAMLEnabled(r.Context())
	if err != nil {
		handleError(w, err)
		return true
	}
	if on {
		Error(w, http.StatusForbidden, "signup_disabled",
			"sign in with single sign-on: this help desk does not take email signups")
	}
	return on
}

// signupAddressRefused answers and returns true when a mailed link's address may
// no longer sign up: the domain list, or open registration when there is no
// list, has changed since the link was sent. A read that fails is a 500.
func (s *Server) signupAddressRefused(w http.ResponseWriter, r *http.Request, email string) bool {
	allowed, err := s.adminSvc.ReadAllowedEmailDomains(r.Context())
	if err != nil {
		handleError(w, err)
		return true
	}
	var openReg bool
	if len(allowed) == 0 { // the switch decides only without a list
		if openReg, err = s.adminSvc.ReadOpenRegistrationEnabled(r.Context()); err != nil {
			handleError(w, err)
			return true
		}
	}
	if registration.CheckDomain(email, allowed, openReg) != nil {
		Error(w, http.StatusUnprocessableEntity, "domain_not_allowed", "your email domain is not permitted")
		return true
	}
	return false
}

// POST /api/v1/auth/signup — submit a new registration request.
func (s *Server) handleSignup(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if s.signupRefused(w, r) {
		return
	}

	// The only endpoint with no account to key on: the account is what is
	// being created. The transport address is the remaining option, and its
	// weaknesses are acceptable here — signup abuse is spam, not credential
	// guessing, and a shared bucket behind a proxy throttles registrations
	// rather than locking anyone out of their own account.
	if !allowOrRefuse(ctx, w, s.loginLimiter, "signup:"+ticket.ClientPrefix(authmw.ClientAddr(r))) {
		return
	}

	var body struct {
		Email string `json:"email"`
		// accepted and ignored since 1.3.0: no password (#360) and no display
		// name (#374) are taken here, both are chosen on the verification
		// page. An older client still sends them, and the documentation
		// promises they are ignored, so they are declared rather than refused.
		Password    json.RawMessage `json:"password"`
		DisplayName json.RawMessage `json:"display_name"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}

	allowedDomains, err := s.adminSvc.ReadAllowedEmailDomains(ctx)
	if err != nil {
		handleError(w, err)
		return
	}
	openReg := s.adminSvc.OpenRegistrationEnabled(ctx)

	err = s.registration.Register(ctx, body.Email, allowedDomains, openReg)
	if err != nil {
		switch {
		case errors.Is(err, registration.ErrAlreadyRegistered):
			// Deliberately the same answer as a successful registration. The
			// person is not told whether the address is taken — that would
			// make this endpoint a way to find out who has an account here —
			// and no verification email is sent, so nobody follows a link
			// that cannot work. Somebody who genuinely has an account and has
			// forgotten will reach for the login page, which is where the
			// answer belongs.
			signupAccepted(w)
		case errors.Is(err, registration.ErrDomainNotAllowed):
			Error(w, http.StatusUnprocessableEntity, "domain_not_allowed", "your email domain is not permitted")
		case errors.Is(err, registration.ErrOpenRegistrationRequired):
			Error(w, http.StatusUnprocessableEntity, "domain_not_allowed", "your email domain is not permitted")
		default:
			handleError(w, err)
		}
		return
	}

	signupAccepted(w)
}

// signupAccepted is the one answer this endpoint gives whether or not the
// address could be registered.
//
// Identical on purpose. Anything that distinguished them would make signing
// up a way to find out who already has an account here.
func signupAccepted(w http.ResponseWriter) {
	JSON(w, http.StatusAccepted, map[string]string{
		"message": "Check your email to complete registration.",
	})
}

// verificationTokenHeader carries the token of a lookup, out of the address and
// so out of every access log on the way.
const verificationTokenHeader = "X-Verification-Token"

// GET /api/v1/auth/verify-email — what a verification link is for, without
// using it (#370): the address, and nothing else. The page shows it,
// gives a password manager the address, and says a dead link is dead before a
// password is typed. The token is the only key, and whoever holds it was
// mailed exactly this address.
func (s *Server) handleLookupVerification(w http.ResponseWriter, r *http.Request) {
	// The same budget as the POST and the other anonymous routes, per address:
	// the token is the only key, so a guess is worth counting.
	if !allowOrRefuse(r.Context(), w, s.loginLimiter, "verify-email:"+ticket.ClientPrefix(authmw.ClientAddr(r))) {
		return
	}
	token := r.Header.Get(verificationTokenHeader)
	if token == "" {
		// Deprecated: how a client written before the header sends it.
		token = r.URL.Query().Get("token")
	}
	if !validLinkToken(token) {
		Error(w, http.StatusUnprocessableEntity, "token_invalid", "invalid verification token")
		return
	}
	if s.signupRefused(w, r) {
		return
	}
	pr, err := s.registration.Lookup(r.Context(), token)
	if isVerificationVerdict(err) {
		verificationRefused(w, err)
		return
	}
	if err != nil {
		handleError(w, err)
		return
	}
	if s.signupAddressRefused(w, r, pr.Email) {
		return
	}
	JSON(w, http.StatusOK, map[string]string{"email": pr.Email})
}

// validLinkToken is the shape of a link's token: 64 hex characters (a link
// mailed since 1.3.0) or a UUID (one mailed before). Anything else cannot be a
// link, and is refused before a lookup.
func validLinkToken(t string) bool {
	if _, err := uuid.Parse(t); err == nil {
		return true
	}
	if len(t) != 64 {
		return false
	}
	for i := 0; i < len(t); i++ {
		c := t[i]
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F') {
			return false
		}
	}
	return true
}

// isVerificationVerdict reports whether err is a verdict on the link: unknown,
// used or replaced, expired, or an address that has gained an account since the
// link was mailed. Only a verdict is a 422; anything else is a fault and a 500,
// on the lookup and the POST alike (#373). One list for both, so they cannot
// drift apart.
func isVerificationVerdict(err error) bool {
	return errors.Is(err, registration.ErrNotFound) || errors.Is(err, registration.ErrTokenExpired) ||
		errors.Is(err, registration.ErrAlreadyRegistered)
}

// verificationRefused answers a verdict on a link (see isVerificationVerdict).
// The lookup and the verification answer a verdict the same way.
func verificationRefused(w http.ResponseWriter, err error) {
	if errors.Is(err, registration.ErrTokenExpired) {
		Error(w, http.StatusUnprocessableEntity, "token_expired", "verification link has expired")
		return
	}
	Error(w, http.StatusUnprocessableEntity, "token_invalid", "invalid or already used verification token")
}

// POST /api/v1/auth/verify-email — exchange a token, and the display name and
// password the account will have, for an active session.
func (s *Server) handleVerifyEmail(w http.ResponseWriter, r *http.Request) {
	if !allowOrRefuse(r.Context(), w, s.loginLimiter, "verify-email:"+ticket.ClientPrefix(authmw.ClientAddr(r))) {
		return
	}
	var body struct {
		Token       string `json:"token"`
		DisplayName string `json:"display_name"`
		Password    string `json:"password"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}

	if !validLinkToken(body.Token) {
		Error(w, http.StatusUnprocessableEntity, "token_invalid", "invalid verification token")
		return
	}

	// Before the link is spent, so it still works if signup is open again in time.
	if s.signupRefused(w, r) {
		return
	}

	// Also before the link is spent, for the same reason. The address is the
	// link's own, so it takes a lookup.
	pr, err := s.registration.Lookup(r.Context(), body.Token)
	if isVerificationVerdict(err) {
		verificationRefused(w, err)
		return
	}
	if err != nil {
		handleError(w, err)
		return
	}
	if s.signupAddressRefused(w, r, pr.Email) {
		return
	}

	// Read before the link is spent. Verify always creates a plain user, so the
	// requirements are read for that role: a failed read is a 500 and the link
	// still works once the store does.
	enforced, err := s.adminSvc.MFARequiredFor(r.Context(), string(user.RoleUser))
	if err != nil {
		handleError(w, err)
		return
	}
	passkeyReq, err := s.passkeyRequiredFor(r.Context(), string(user.RoleUser))
	if err != nil {
		handleError(w, err)
		return
	}
	u, err := s.registration.Verify(r.Context(), body.Token, body.DisplayName, body.Password)
	if err != nil {
		if errors.Is(err, registration.ErrDisplayNameRequired) {
			Error(w, http.StatusBadRequest, "display_name_required", err.Error())
			return
		}
		if errors.Is(err, registration.ErrPasswordTooShort) {
			Error(w, http.StatusBadRequest, "password_too_short", err.Error())
			return
		}
		if errors.Is(err, registration.ErrPasswordTooLong) {
			Error(w, http.StatusBadRequest, "password_too_long", err.Error())
			return
		}
		if isVerificationVerdict(err) {
			verificationRefused(w, err)
			return
		}
		handleError(w, err)
		return
	}

	// A new account has no factor yet, so only an enrolment can be owed: a
	// TOTP authenticator, or a passkey for a role that must use one (#616c).
	owed := auth.SecondStep(auth.SignInFacts{
		Enforced:        enforced,
		PasskeyRequired: passkeyReq,
		PasskeysUsable:  s.passkeysAvailable(),
	})

	now := time.Now()
	sd := auth.SessionData{
		UserID:      u.ID,
		Role:        u.Role,
		MFAPassed:   owed.Passed(),
		PasskeyOwed: owed.PasskeyOwed(),
		PasskeyHeld: owed.PasskeyHeld(),
		ProvedWith:  "password",
		// The person has just chosen the password, so this is a proof (C-02).
		ProvedAt: now,
	}
	if !sd.MFAPassed {
		sd.PendingUntil = auth.PendingDeadline(now, true)
	}

	if err := s.startSession(w, r, sd, u.SessionEpoch); err != nil {
		handleError(w, err)
		return
	}
	// The mint has committed; the address is the one the link proved.
	s.convertCopies(r.Context(), u.ID, u.Email, ticket.ConvertedBySignup)

	JSON(w, http.StatusOK, map[string]any{
		"user":                      u,
		"mfa_enrollment_needed":     owed.Enrol,
		"passkey_enrollment_needed": owed.PasskeyEnrol,
	})
}
