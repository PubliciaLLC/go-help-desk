package server

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/publiciallc/go-help-desk/backend/internal/database"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/connection"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/webauthn"
	authmw "github.com/publiciallc/go-help-desk/backend/internal/middleware"
)

// The passkey surface: register one, list them, remove one, and sign in with
// one. See docs/DESIGN.md → Authentication → Passkeys (WebAuthn).
//
// Registration lives under meRouter's DenyMachineCredentials group and
// OUTSIDE RequireMFA. Both placements are load-bearing. A key or OAuth client
// must not be able to add a way of becoming its owner, and somebody compelled
// to enrol has to be able to finish enrolling — the same reason TOTP
// enrolment sits there, and the mechanism
// TestSoleAdministrator_CanSelfRecoverWithNoSecondFactor pins.

// passkeysAvailable reports whether the ceremony service exists. It is nil
// when BASE_URL cannot be a relying-party id (#494).
func (s *Server) passkeysAvailable() bool { return s.passkeys != nil }

// passkeyRequiredFor is the passkey requirement as it applies right now: the
// role's setting, suspended while passkeys are unavailable (#494). A policy
// nobody can satisfy would lock them out, so TOTP passes again until BASE_URL
// is fixed and the administrator is told (security warnings). This is the one
// place the two are combined.
//
// A read that fails is an error: a sign-in decision refuses on it (500), it is
// not taken as "not required".
func (s *Server) passkeyRequiredFor(ctx context.Context, role string) (bool, error) {
	if !s.passkeysAvailable() {
		return false, nil
	}
	return s.adminSvc.PasskeyRequiredFor(ctx, role)
}

// requirePasskeys answers 503 on every route that would use the ceremony
// service while passkeys are unavailable, so none of them can dereference the
// nil service. It runs before the handler's own checks on purpose: nothing
// about the request changes what is true of the instance.
func (s *Server) requirePasskeys(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.passkeysAvailable() {
			Error(w, http.StatusServiceUnavailable, "passkeys_unavailable",
				"passkeys are not available on this instance: BASE_URL must be a domain name (or localhost)")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// accountFor assembles what the ceremonies need to know about a person.
func (s *Server) accountFor(r *http.Request, id uuid.UUID) (webauthn.Account, error) {
	u, err := s.users.GetByID(r.Context(), id)
	if err != nil {
		return webauthn.Account{}, err
	}
	// A service account never signs in, so it never holds a passkey (#420).
	// No session for one can exist; this keeps that from being the only
	// thing between it and a registration.
	if u.ServiceAccount {
		return webauthn.Account{}, user.ErrServiceAccount
	}
	creds, err := s.passkeyStore.ListByUser(r.Context(), id)
	if err != nil {
		return webauthn.Account{}, err
	}
	return webauthn.Account{
		ID:          u.ID,
		Email:       u.Email,
		DisplayName: u.DisplayName,
		Credentials: creds,
	}, nil
}

// stagePasskey puts a challenge in the session, and takes it back out.
//
// Read-and-clear on the way out, always: a challenge is answerable once. Left
// in place it could be replayed for as long as the session lived, which is
// the window the expiry exists to bound and this makes unreachable even
// inside it.
func (s *Server) stagePasskey(w http.ResponseWriter, r *http.Request, staged webauthn.Staged) error {
	enc, err := staged.Encode()
	if err != nil {
		return err
	}
	session, _ := s.sessions.Get(r, auth.SessionName)
	sd, _ := session.Values[auth.SessionDataKey].(auth.SessionData)
	sd.PendingPasskey = enc
	return s.writeSession(w, r, sd)
}

// noChallengeError is "there is nothing staged to answer": the person's
// situation, a 400. It is a type of its own so takePasskeyChallenge can return
// it apart from a fault in the session store, which is the server's (500) and
// used to be reported as this (#421).
type noChallengeError struct{ cause error }

func (e noChallengeError) Error() string { return e.cause.Error() }
func (e noChallengeError) Unwrap() error { return e.cause }

// takePasskeyChallenge returns a noChallengeError when no usable challenge is
// staged, and any other error when the session could not be written.
//
// The session is re-minted without the challenge, so the returned id is the row
// the caller's session now lives on, which is the one a write under it names.
func (s *Server) takePasskeyChallenge(w http.ResponseWriter, r *http.Request) (webauthn.Staged, auth.SessionData, string, error) {
	session, _ := s.sessions.Get(r, auth.SessionName)
	sd, _ := session.Values[auth.SessionDataKey].(auth.SessionData)
	staged, err := webauthn.DecodeStaged(sd.PendingPasskey)
	sd.PendingPasskey = ""
	id, werr := s.rotateSession(w, r, sd)
	if werr != nil {
		return webauthn.Staged{}, sd, "", werr
	}
	if err != nil {
		return webauthn.Staged{}, sd, "", noChallengeError{err}
	}
	return staged, sd, id, nil
}

// passkeyChallengeRefused answers a takePasskeyChallenge error.
func passkeyChallengeRefused(w http.ResponseWriter, err error) {
	var nc noChallengeError
	if errors.As(err, &nc) {
		Error(w, http.StatusBadRequest, "no_challenge", err.Error())
		return
	}
	handleError(w, err)
}

// maxPasskeyBody bounds a finish request. A real attestation or assertion is a
// few KiB; the library reads whatever it is handed.
const maxPasskeyBody = 64 << 10

// capPasskeyBody reads the body under maxPasskeyBody and puts it back for the
// WebAuthn library, which takes the whole *http.Request. Reading it here, and
// not wrapping it, is what lets an oversized body be answered 413 whatever
// error the library would have wrapped around the short read. It reports
// whether the request may go on.
func capPasskeyBody(w http.ResponseWriter, r *http.Request) bool {
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxPasskeyBody))
	var tooBig *http.MaxBytesError
	if errors.As(err, &tooBig) {
		Error(w, http.StatusRequestEntityTooLarge, "too_large", "request body is too large")
		return false
	}
	if err != nil {
		Error(w, http.StatusBadRequest, "bad_request", "could not read the request body")
		return false
	}
	r.Body = io.NopCloser(bytes.NewReader(raw))
	return true
}

// alreadyProtected reports whether this account already has a working second
// factor — a TOTP enrolment or at least one passkey.
//
// It is the question handleMFAEnrollStart asks before letting somebody enrol,
// and the reason is the same: these routes sit outside RequireMFA so that a
// person with NO factor can recover, and that placement means a session
// holding only the password reaches them. Without this check, an attacker who
// knows the password registers their own key on a protected account and now
// holds a second factor. That is not "removing a control", it is passing it.
//
// GenerateMFASecret has enforced this for TOTP since the re-enrolment fix.
// Copying the route placement without copying the guard turned a deliberate
// design into a bypass, which is what an automated review caught here.
func (s *Server) alreadyProtected(r *http.Request, id uuid.UUID) (bool, error) {
	u, err := s.users.GetByID(r.Context(), id)
	if err != nil {
		return false, err
	}
	if u.MFAEnabled {
		return true, nil
	}
	// Counted even while passkeys are unavailable (#494): the key cannot be
	// checked, but ignoring it would let a password alone enrol TOTP on an
	// account that chose a stronger factor.
	n, err := s.passkeyStore.CountForUser(r.Context(), id)
	if err != nil {
		return false, err
	}
	return n > 0, nil
}

// requireFactorOrFirstEnrolment refuses a request that would add or remove a
// way of authenticating, when the caller has only proved the first factor and
// the account already has a second.
//
// Reports whether the caller may go on.
func (s *Server) requireFactorOrFirstEnrolment(w http.ResponseWriter, r *http.Request) bool {
	a := authmw.GetActor(r)
	if a == nil || a.UserID == uuid.Nil {
		Error(w, http.StatusUnauthorized, "unauthorized", "sign in first")
		return false
	}
	// FactorVerified, not MFAPassed: a login that owed no second factor has
	// MFAPassed without having proved anything, and must not be able to
	// replace a factor the account has since gained (#333).
	if a.FactorVerified {
		return true
	}
	protected, err := s.alreadyProtected(r, a.UserID)
	if err != nil {
		handleError(w, err)
		return false
	}
	if protected {
		Error(w, http.StatusForbidden, "mfa_required",
			"this account already has a second factor. Verify with it before adding or removing one, "+
				"or ask an administrator to reset it.")
		return false
	}
	return true
}

// requirePasskeyNotHeld refuses adding or removing a passkey from a sign-in
// that is owed a key the account already has (auth.SessionData.PasskeyHeld).
// Such a session proves itself with that key; any factor it has proved some
// other way does not let it change which keys exist.
//
// Reports whether the caller may go on.
func requirePasskeyNotHeld(w http.ResponseWriter, r *http.Request) bool {
	a := authmw.GetActor(r)
	if a != nil && a.PasskeyHeld {
		Error(w, http.StatusForbidden, "passkey_required",
			"this account must sign in with a passkey it already has. Use it before adding or removing one, "+
				"or ask an administrator to remove the key or reset your sign-in factors.")
		return false
	}
	return true
}

// Bytes, not characters: this is a storage bound rather than a display one.
const maxPasskeyNameBytes = 128

// capPasskeyName bounds the label its owner gave a key.
//
// Capped rather than rejected. The name arrives on the query string of
// register/finish, which runs after the person has already completed the
// ceremony with their key — failing that over a label would be the wrong
// trade. The column is TEXT, so this is about not storing unbounded input,
// not about what will fit.
//
// Truncated on a rune boundary, so a name cut short is still valid UTF-8. A
// mid-rune cut would store a replacement character where somebody's own
// alphabet was, which is a poor way to treat a label they chose.
//
// Found by the pre-merge gate on #302.
func capPasskeyName(name string) string {
	if len(name) <= maxPasskeyNameBytes {
		return name
	}
	cut := name[:maxPasskeyNameBytes]
	for len(cut) > 0 && !utf8.ValidString(cut) {
		cut = cut[:len(cut)-1]
	}
	return cut
}

// POST /api/v1/me/passkeys/register/start
func (s *Server) handlePasskeyRegisterStart(w http.ResponseWriter, r *http.Request) {
	if !s.requireFactorOrFirstEnrolment(w, r) || !requirePasskeyNotHeld(w, r) {
		return
	}
	a := authmw.GetActor(r)
	acct, err := s.accountFor(r, a.UserID)
	if err != nil {
		handleError(w, err)
		return
	}
	creation, staged, err := s.passkeys.BeginRegistration(r.Context(), acct)
	if err != nil {
		handleError(w, err)
		return
	}
	if err := s.stagePasskey(w, r, staged); err != nil {
		handleError(w, err)
		return
	}
	JSON(w, http.StatusOK, creation)
}

// POST /api/v1/me/passkeys/register/finish
//
// Query: name, and disconnect_apps (the owner's apps box). Adding a key ends no
// session, so disconnect_other_sessions is refused here, and both flags are
// read BEFORE the challenge is taken, and so is the name, which must be valid
// UTF-8 with no NUL: a refused request leaves the ceremony answerable.
func (s *Server) handlePasskeyRegisterFinish(w http.ResponseWriter, r *http.Request) {
	if !s.requireFactorOrFirstEnrolment(w, r) || !requirePasskeyNotHeld(w, r) {
		return
	}
	a := authmw.GetActor(r)
	if r.URL.Query().Has("disconnect_other_sessions") {
		Error(w, http.StatusBadRequest, "bad_request",
			"adding a passkey ends no other sessions: the sessions box applies only to replacing your authenticator app or removing a passkey")
		return
	}
	disconnectApps, err := boolQuery(r.URL.Query(), "disconnect_apps")
	if err != nil {
		Error(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	// The apps box needs the connection service. Checked here, before the
	// challenge is taken and before the key is written, so a server without it
	// refuses the whole request and nothing is half done.
	if disconnectApps && s.connections == nil {
		handleError(w, errors.New("the server has no connection service"))
		return
	}
	if rawName := r.URL.Query().Get("name"); !database.StorableText(rawName) {
		handleError(w, fmt.Errorf("%w: the passkey name must be valid UTF-8 with no NUL character", user.ErrValidation))
		return
	}
	if !capPasskeyBody(w, r) {
		return
	}
	staged, sd, sid, err := s.takePasskeyChallenge(w, r)
	if err != nil {
		passkeyChallengeRefused(w, err)
		return
	}
	acct, err := s.accountFor(r, a.UserID)
	if err != nil {
		handleError(w, err)
		return
	}
	name := capPasskeyName(r.URL.Query().Get("name"))

	cred, err := s.passkeys.FinishRegistration(r.Context(), acct, staged, r)
	if err != nil {
		passkeyCeremonyError(w, err)
		return
	}
	cred.Name = name
	// Written under a lock on the user row, and only while the account still
	// has the security epoch of this session: a recovery that landed after the
	// request was authenticated refuses it (401 session_ended, nothing
	// written), or the key would outlive the recovery its session did not.
	//
	// A session that has not proved a factor may only write the account's
	// FIRST one, decided under that lock (#617). The check at the top of this
	// handler is a fast refusal; this is the one that holds when two requests
	// pass it together. A session that proved one is replacing or adding on
	// purpose and has no such condition to meet.
	ended, err := s.passkeyStore.CreateFromSession(r.Context(), cred, sd.Epoch, sid, !a.FactorVerified)
	if err != nil {
		if errors.Is(err, webauthn.ErrAlreadyProtected) {
			Error(w, http.StatusForbidden, "mfa_required",
				"this account already has a second factor. Verify with it before adding or removing one, "+
					"or ask an administrator to reset it.")
			return
		}
		if errors.Is(err, webauthn.ErrCredentialExists) {
			Error(w, http.StatusConflict, "credential_exists",
				"that key is already registered")
			return
		}
		handleError(w, err)
		return
	}

	// Registering a passkey just proved possession of a working second
	// factor by completing the WebAuthn ceremony — the same fact MFAPassed
	// records for TOTP in handleMFAEnrollConfirm. Without this, somebody
	// compelled to enrol (requireFactorOrFirstEnrolment let them in with no
	// factor at all, precisely so they COULD reach this route) registers a
	// passkey and is still refused by RequireMFA until they separately run
	// the sign-in ceremony against the key they hold, seconds after proving
	// it. See #307 item 3.
	//
	// Unconditional, matching TOTP's own handling: when the caller already
	// held the flag (re-registering a replacement key on an
	// already-protected account — the only other way past the guard above),
	// this is a no-op, true stays true.
	// The row id is the one thing the store does not hand back, so it is read
	// by the credential id the write has just made unique. The key is already
	// registered, so a failed read does not fail the request. The session then
	// keeps the ProvedWith it had, which is not the key: a session that proved
	// nothing before this registration stays restricted at its next load, until
	// the person verifies with the key they have just made (failing closed).
	priorProof := sd.ProvedWith
	saved, lookupErr := s.passkeyStore.GetByCredentialID(r.Context(), cred.CredentialID)
	sd = markPasskeyRegistrationSatisfiesMFA(sd, saved.ID)
	if lookupErr != nil {
		sd.ProvedWith = priorProof
	}
	// The session is re-minted before the apps box runs, so the caller is never
	// left restricted by a key it has just proved and then refused a session
	// for. The apps box is the only thing a new key may end, and it runs in its
	// own transaction after the key is stored: if that fails the answer is 500,
	// the key stays, and the connections are not disconnected. The sessions a
	// first key ends (those that proved no factor) are ended by the write
	// itself, in its transaction (CreateFromSession); no other session is.
	if err := s.writeSession(w, r, sd); err != nil {
		handleError(w, err)
		return
	}
	if disconnectApps {
		if err := s.disconnectAppsForFactor(r.Context(), a.UserID); err != nil {
			handleError(w, err)
			return
		}
	}
	JSON(w, http.StatusOK, passkeyRegisterAnswer{SessionsEnded: ended})
}

// markPasskeyRegistrationSatisfiesMFA flips MFAPassed, leaving every other
// field untouched. id is the new credential's row id, recorded as the factor
// the session proved.
//
// Split out from handlePasskeyRegisterFinish so this one-line fact is
// verifiable without a real WebAuthn ceremony, which this suite has no
// infrastructure to perform end to end (tracked separately in #307's
// "could not verify" list) — the bug this fixes was never about the
// cryptography, only about the handler forgetting to touch the session
// after the ceremony and the store write both already succeeded.
func markPasskeyRegistrationSatisfiesMFA(sd auth.SessionData, id uuid.UUID) auth.SessionData {
	sd.MFAPassed = true
	sd.FactorVerified = true
	sd.ProvedWith = "passkey:" + id.String()
	// A passkey is what a passkey-required sign-in was owed (#616c).
	sd.PasskeyOwed = false
	sd.PasskeyHeld = false
	return sd
}

// disconnectAppsForFactor is the owner's "Also disconnect connected apps" box on
// a factor change that ends no session. The connections go with the owner as
// the actor, reason owner_factor_change.
func (s *Server) disconnectAppsForFactor(ctx context.Context, userID uuid.UUID) error {
	if s.connections == nil {
		return errors.New("the server has no connection service")
	}
	// Detached: the factor is already written, so a client that hangs up must
	// not leave the connections behind.
	_, err := s.connections.RevokeAllForFactorChange(context.WithoutCancel(ctx), userID)
	return err
}

// passkeyRegisterAnswer is what a first or later passkey answers: the other
// sessions the key ended (S1 design, section 7).
type passkeyRegisterAnswer struct {
	SessionsEnded int `json:"sessions_ended"`
}

// factorChangeAnswer is what a change to the owner's factors answers (S1 API).
// Replaced is set only by the TOTP confirm, which is the one change that can
// replace an authenticator.
type factorChangeAnswer struct {
	Replaced         *bool `json:"replaced,omitempty"`
	SessionsEnded    int   `json:"sessions_ended"`
	CallerRestricted bool  `json:"caller_restricted"`
	// The enrolment a removal of the account's last factor leaves the caller
	// owing, named as the sign-in answer names them. Omitted when nothing is owed.
	MFAEnrollmentNeeded     bool `json:"mfa_enrollment_needed,omitempty"`
	PasskeyEnrollmentNeeded bool `json:"passkey_enrollment_needed,omitempty"`
	// Set for a single sign-on caller whose removal left the role without a
	// factor: the caller owes nothing now, and its next password sign-in will.
	SecondStepAtNextSignIn bool `json:"second_step_at_next_sign_in,omitempty"`
}

// boolQuery reads an optional boolean from a query string: absent is false, and
// a value that is not a boolean is an error (400 to the caller).
func boolQuery(q url.Values, name string) (bool, error) {
	if !q.Has(name) {
		return false, nil
	}
	v, err := strconv.ParseBool(q.Get(name))
	if err != nil {
		return false, fmt.Errorf("%s must be true or false", name)
	}
	return v, nil
}

// factorChangeEnds reads the owner's two boxes from a query string. It reports
// whether to go on; on false it has answered 400.
func factorChangeEnds(w http.ResponseWriter, r *http.Request) (user.FactorChangeEnds, bool) {
	q := r.URL.Query()
	sessions, err := boolQuery(q, "disconnect_other_sessions")
	if err != nil {
		Error(w, http.StatusBadRequest, "bad_request", err.Error())
		return user.FactorChangeEnds{}, false
	}
	apps, err := boolQuery(q, "disconnect_apps")
	if err != nil {
		Error(w, http.StatusBadRequest, "bad_request", err.Error())
		return user.FactorChangeEnds{}, false
	}
	return user.FactorChangeEnds{OtherSessions: sessions, Apps: apps}, true
}

// errSessionEnded: the session a request was authenticated with was ended by
// a recovery while the request was in flight. Answered as a 401, as the next
// request from it would be.
var errSessionEnded = errors.New("the session was ended while the request was in flight")

// passkeyLoginSession is the session an assertion from a passkey the account
// already had leaves behind. The assertion is a proof of who the person is
// (C-02), unlike registering a key, which carries the earlier one. used is the
// credential that answered; the session records it as the factor proved.
func passkeyLoginSession(sd auth.SessionData, a *authmw.Actor, now time.Time, used uuid.UUID) auth.SessionData {
	sd.UserID = a.UserID
	sd.Role = a.Role
	sd.MFAPassed = true
	sd.FactorVerified = true
	sd.ProvedWith = "passkey:" + used.String()
	sd.PasskeyOwed = false
	sd.PasskeyHeld = false
	sd.ProvedAt, sd.ProvedBySSO = now, false
	return sd
}

// GET /api/v1/me/passkeys
func (s *Server) handleListPasskeys(w http.ResponseWriter, r *http.Request) {
	a := authmw.GetActor(r)
	creds, err := s.passkeyStore.ListByUser(r.Context(), a.UserID)
	if err != nil {
		handleError(w, err)
		return
	}
	JSON(w, http.StatusOK, creds)
}

// DELETE /api/v1/me/passkeys/{id}
//
// Query: disconnect_other_sessions and disconnect_apps (the owner's boxes).
// Answers 200 with what the removal did (S1 case 3, 4, 4b and 5).
func (s *Server) handleDeletePasskey(w http.ResponseWriter, r *http.Request) {
	// Removing a factor is the same class of act as adding one. A session
	// holding only the password must not be able to strip the second factor
	// off an account and leave it protected by the password alone.
	if !s.requireFactorOrFirstEnrolment(w, r) || !requirePasskeyNotHeld(w, r) {
		return
	}
	a := authmw.GetActor(r)
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		Error(w, http.StatusBadRequest, "bad_request", "invalid credential id")
		return
	}
	ends, ok := factorChangeEnds(w, r)
	if !ok {
		return
	}
	// Scoped to the owner in the statement, not by a check here: an id is not
	// an authorisation, and "not yours" and "does not exist" deliberately
	// answer the same way. What the removal ends or restricts is decided by the
	// store under the account's lock, from what each session proved; the
	// caller's own session is re-minted only when it has to change (below).
	//
	// The two refusals that keep the account protected are decided by the
	// role's policy as it applies right now: the same MFA and passkey
	// requirements sign-in checks.
	session, _ := s.sessions.Get(r, auth.SessionName)
	sd, _ := session.Values[auth.SessionDataKey].(auth.SessionData)
	role := string(a.Role)
	mfaReq, err := s.adminSvc.MFARequiredFor(r.Context(), role)
	if err != nil {
		handleError(w, err)
		return
	}
	passkeyReq, err := s.passkeyRequiredFor(r.Context(), role)
	if err != nil {
		handleError(w, err)
		return
	}
	res, err := s.users.RemoveOwnPasskey(r.Context(), a.UserID, id, session.ID, sd.Epoch, mfaReq, passkeyReq, ends)
	if err != nil {
		switch {
		case errors.Is(err, webauthn.ErrNotFound):
			Error(w, http.StatusNotFound, "not_found", "no such passkey on this account")
		case errors.Is(err, user.ErrLastPasskeyRequired):
			Error(w, http.StatusConflict, "last_passkey_required",
				"Your role requires a passkey. Add another passkey before removing this one.")
		default:
			handleError(w, err)
		}
		return
	}
	// The caller is handed a new session when its own session has to change.
	// The store has already replaced the caller's row in two cases, so the new
	// session is minted with startFreshSession:
	//   - the account's last factor went under a role that requires one: the
	//     caller owes an enrolment (EnrolRequired), and can do nothing else until
	//     it enrols or the window closes;
	//   - the caller was restricted: it is re-minted as "none", so the load rule
	//     restricts it until it verifies.
	// The epoch moved (the sessions box): the caller is re-minted under it.
	// Otherwise its cookie is left alone.
	answer := factorChangeAnswer{
		SessionsEnded:          res.SessionsEnded,
		CallerRestricted:       res.CallerRestricted,
		SecondStepAtNextSignIn: res.SecondStepAtNextSignIn,
	}
	switch {
	case res.EnrolRequired:
		answer.MFAEnrollmentNeeded = !passkeyReq
		answer.PasskeyEnrollmentNeeded = passkeyReq
		if err := s.startFreshSession(w, r, sd.OwingEnrolment(passkeyReq, time.Now()), res.Epoch); err != nil {
			handleError(w, err)
			return
		}
	case res.CallerRestricted:
		sd.ProvedWith = "none"
		if err := s.startFreshSession(w, r, sd, res.Epoch); err != nil {
			handleError(w, err)
			return
		}
	case ends.OtherSessions:
		if err := s.reissueSession(w, r, sd, res.Epoch); err != nil {
			handleError(w, err)
			return
		}
	}
	JSON(w, http.StatusOK, answer)
}

// passkeyCeremonyError maps a refused ceremony.
//
// The library's own reason is deliberately not returned. It describes the
// exchange — a challenge mismatch, an origin mismatch, a signature that did
// not verify — and none of that is something the person holding the key can
// act on. It is worth logging and not worth showing.
func passkeyCeremonyError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, webauthn.ErrChallengeExpired):
		Error(w, http.StatusBadRequest, "challenge_expired", webauthn.ErrChallengeExpired.Error())
	case errors.Is(err, webauthn.ErrNoCredentials):
		Error(w, http.StatusBadRequest, "no_passkey", webauthn.ErrNoCredentials.Error())
	case errors.Is(err, webauthn.ErrRegistrationRefused):
		Error(w, http.StatusBadRequest, "registration_refused", webauthn.ErrRegistrationRefused.Error())
	case errors.Is(err, webauthn.ErrAssertionRefused):
		Error(w, http.StatusUnauthorized, "assertion_refused", webauthn.ErrAssertionRefused.Error())
	default:
		handleError(w, err)
	}
}

// POST /api/v1/auth/local/passkey/start
//
// The second factor half. The password has already been accepted, so the
// session names the account and this only has to prove the key.
func (s *Server) handlePasskeyLoginStart(w http.ResponseWriter, r *http.Request) {
	a := authmw.GetActor(r)
	if a == nil || a.UserID == uuid.Nil {
		Error(w, http.StatusUnauthorized, "unauthorized", "sign in with your password first")
		return
	}

	acct, err := s.accountFor(r, a.UserID)
	if err != nil {
		handleError(w, err)
		return
	}
	assertion, staged, err := s.passkeys.BeginLogin(r.Context(), acct)
	if err != nil {
		passkeyCeremonyError(w, err)
		return
	}
	if err := s.stagePasskey(w, r, staged); err != nil {
		handleError(w, err)
		return
	}
	JSON(w, http.StatusOK, assertion)
}

// refuseSuspectedClone answers a sign-in whose key's counter did not advance:
// the sign-in is refused, the account's sessions end, and an administrator can
// see it in the audit log (#616b).
//
// Every session, this one included, and every MCP connection, in one
// transaction (reason passkey_suspect, no actor: the server decided). Whoever
// holds the other copy of the key may well have a session already, and may
// have approved a connection from it; the person at this one has not proved
// anything. Detached from the request, as the other post-write steps are, so a
// client that hangs up cannot leave the sessions alive. The counter is NOT
// written (the library leaves it alone and Touch is never called), so the
// stored value stays the one the clone has to beat.
func (s *Server) refuseSuspectedClone(w http.ResponseWriter, r *http.Request, userID, passkeyID uuid.UUID) {
	ctx := context.WithoutCancel(r.Context())
	s.users.RecordPasskeyCloneSuspected(ctx, userID, passkeyID)
	if _, err := s.endSessionsAndConnections(ctx, nil, userID, connection.ReasonPasskeySuspect, nil); err != nil {
		handleError(w, fmt.Errorf("ending sessions and connections after a suspected cloned key: %w", err))
		return
	}
	Error(w, http.StatusUnauthorized, "passkey_suspect",
		"that key's signature counter did not advance, which can mean it has been copied. "+
			"You have been signed out. Sign in another way, or ask an administrator to remove the key.")
}

// POST /api/v1/auth/local/passkey/finish
func (s *Server) handlePasskeyLoginFinish(w http.ResponseWriter, r *http.Request) {
	a := authmw.GetActor(r)
	if a == nil || a.UserID == uuid.Nil {
		Error(w, http.StatusUnauthorized, "unauthorized", "sign in with your password first")
		return
	}

	if !capPasskeyBody(w, r) {
		return
	}
	staged, sd, _, err := s.takePasskeyChallenge(w, r)
	if err != nil {
		passkeyChallengeRefused(w, err)
		return
	}
	acct, err := s.accountFor(r, a.UserID)
	if err != nil {
		handleError(w, err)
		return
	}
	used, err := s.passkeys.FinishLogin(r.Context(), acct, staged, r)
	if errors.Is(err, webauthn.ErrCloneSuspected) {
		slog.WarnContext(r.Context(), "passkey signature counter did not advance; refusing the sign-in",
			"user_id", a.UserID, "passkey_id", used.ID, "stored", used.SignCount)
		s.refuseSuspectedClone(w, r, a.UserID, used.ID)
		return
	}
	if err != nil {
		passkeyCeremonyError(w, err)
		return
	}

	// Recorded off the response path, and started only as the handler returns:
	// the write must not overlap this handler's own queries on a connection
	// they share.
	defer s.recordPasskeyUse(r.Context(), used.ID, used.SignCount)

	if err := s.writeSession(w, r, passkeyLoginSession(sd, a, time.Now(), used.ID)); err != nil {
		handleError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// backgroundWriteTimeout bounds a write that does not end with its request (a
// key's last use, a failed sign-in's audit entry, a new ticket's field values),
// so a hung database cannot hold a goroutine (or a test's
// WaitBackgroundForTest) forever.
const backgroundWriteTimeout = 10 * time.Second

// recordPasskeyUse notes a sign-in's last use of its key in the background. A
// sign-in must not wait on a timestamp or fail because of one. The same shape
// webhook dispatch uses. s.bg lets a test wait for it (WaitBackgroundForTest).
func (s *Server) recordPasskeyUse(ctx context.Context, id uuid.UUID, count int64) {
	s.bg.Add(1)
	go func() {
		defer s.bg.Done()
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), backgroundWriteTimeout)
		defer cancel()
		if err := s.passkeyStore.Touch(ctx, id, count); err != nil {
			slog.Warn("recording passkey use failed", "credential", id, "error", err)
		}
	}()
}
