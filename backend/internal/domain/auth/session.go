package auth

import (
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// SessionLifetime is how long a sign-in lasts.
const SessionLifetime = 7 * 24 * time.Hour

// SessionData is the payload stored in the signed session cookie.
// MFAPassed is false until the user completes the TOTP challenge; requests
// to MFA-protected routes are rejected until it is true.
type SessionData struct {
	UserID    uuid.UUID
	Role      user.Role
	MFAPassed bool

	// FactorVerified says this session proved a second factor: a TOTP code,
	// a passkey, a factor it just enrolled, or an identity provider that
	// asserted MFA. MFAPassed cannot answer that — it is also true when the
	// login owed no second factor at all (the account held none, and the role does not require one),
	// and a session like that must not be able to replace a factor the
	// account has since gained (#333). Only adding or removing a factor reads
	// it; every other route still gates on MFAPassed. Zero for sessions
	// written before it existed, which fails closed: sign in again to change
	// factors.
	FactorVerified bool

	// PasskeyOwed: this sign-in must end with a passkey, so a TOTP code proves
	// a factor here (FactorVerified) but does not pass MFA (#616c).
	//
	// Set only when a sign-in creates the session, from the role's policy at
	// that moment, or by OwingEnrolment and OwingPasskeyAfterCode on a session
	// that already exists (the caller's own factor change or code leaves it
	// owing a key). A policy change alone applies at the next sign-in and
	// revokes nobody. A session
	// saved before this field existed decodes it false. Carried through every
	// rewrite of a pending session (TOTP verify, TOTP enrolment, a password
	// change) and cleared only when a passkey sets MFAPassed.
	PasskeyOwed bool

	// PasskeyHeld narrows PasskeyOwed: the sign-in owed a passkey the account
	// ALREADY had, so it is owed that key and no other way of getting a
	// passkey proved. A session with it set may neither register a passkey nor
	// delete one: a TOTP code, or an identity provider's MFA assertion, would
	// otherwise buy a new authenticator of the caller's own (and so the whole
	// session) without the owner's key ever being used, and deleting the keys
	// first would turn the session into the "no key yet" case. Admin remove-key
	// or Reset MFA is the way back for a lost key.
	//
	// Set with PasskeyOwed, carried with it, cleared with it. Zero on a session
	// that owed no existing key, which keeps the onboarding path (verify TOTP,
	// register a first key) open.
	PasskeyHeld bool

	// MustChangePassword mirrors users.must_change_password as of sign-in
	// (#497). While it is set the session may change the password and do
	// nothing else; see middleware.RequireMFA.
	MustChangePassword bool

	// PasswordChangeNeedsNoFactor: the flag was set AND, at password sign-in,
	// the account owed no second factor. Only this lets the password change
	// skip MFA (middleware.RequireMFAOrPasswordChange). The flag alone is not
	// enough: it can outlive the cleared factors, because an SSO sign-in
	// ignores it and may enrol a new one, and a password alone must not then
	// replace the password of an account that has a factor (#498).
	PasswordChangeNeedsNoFactor bool

	// ProvedWith names the factor the session's holder last proved, for
	// Restricted: "password", "sso", "totp:<fp>" (fp is TOTPFingerprint of the
	// account's secret at that moment), "passkey:<credential id>", or "none"
	// once a proof is withdrawn. Empty for a session saved before it existed,
	// which Restricted trusts at load. Set by the sign-in, verify and
	// enrolment writers and carried on every re-mint; a gob field, so there is
	// no migration.
	ProvedWith string

	// CleanupOnly is Restricted, computed at load by the session store from
	// the account's current factors. It is never trusted from the cookie: the
	// store overwrites it on every load, as it does Role and Epoch.
	CleanupOnly bool

	// ProvedAt is the last moment this session's holder proved who they are:
	// a password, a code or passkey from a factor the account already had, a
	// provider's own sign-in time, or POST /me/reauth (C-02). The routes that
	// make or replace a credential refuse a session whose proof is older than
	// RecentAuthWindow (middleware.RequireRecentAuth).
	//
	// Enrolling a factor never sets it: a TOTP enrolment or a passkey
	// registration carries the earlier value, so a factor added by a borrowed
	// session cannot manufacture a fresh proof. Every other rewrite of a
	// session carries it unchanged.
	//
	// Zero for a session saved before it existed, which fails closed: the
	// holder is asked to confirm it is them.
	ProvedAt time.Time

	// ProvedBySSO: that proof was the identity provider's word, not a password,
	// code or passkey checked here. Set and cleared with ProvedAt, and carried
	// with it. See middleware.RequireLocalProof.
	ProvedBySSO bool

	// Epoch is the account's security epoch this session was minted under:
	// read with the credential at sign-in, and copied from the session being
	// replaced on every re-mint, never read from the account again. A recovery
	// adds one to the account's, and a session whose Epoch is not the
	// account's does not load (the sessions table's account_epoch, which the
	// session store keeps equal to this). Set by the server's session writers
	// only; nothing else assigns it.
	Epoch int64

	// EndsAt is when this session ends whatever is done with it: SessionLifetime
	// after the sign-in that made it. Every re-mint carries it (a proof renewed, a
	// factor or password changed, the epoch moved), so only a new sign-in starts
	// a new lifetime. Zero before anybody has signed in. Set by the server's
	// session writers only.
	EndsAt time.Time

	// ReauthRequested is set on the pre-login session when an SSO sign-in was
	// started as a re-authentication (GET /auth/oidc/login?reauth=1). The
	// callback then requires the provider to say the person authenticated in
	// the last SSOFreshProofWindow, and refuses the sign-in, keeping the
	// session that exists, when it does not.
	ReauthRequested bool

	// OIDCState stores the temporary OAuth2 state value used during login.
	// It is cleared after callback validation.
	OIDCState string

	// PendingMFASecret holds a TOTP secret that has been shown to the user but
	// not yet confirmed with a code from it.
	//
	// It lives here rather than on the user row because writing it to the row
	// destroyed the authenticator the user was still relying on: starting
	// enrolment overwrote MFASecret while MFAEnabled stayed true, so merely
	// opening the rotate-authenticator screen and closing it locked the user
	// out, and an administrator reset was the only way back — for a sole
	// administrator, no way back at all.
	PendingMFASecret string

	// PendingPasskey holds a staged WebAuthn challenge as opaque JSON, for the
	// same reason PendingMFASecret is here: nothing is written to the account
	// until the person has proved they hold the key.
	//
	// Opaque rather than typed, so this package does not take on the WebAuthn
	// library as a dependency. internal/domain/auth is imported by the session
	// store, the middleware and every handler; a credential format does not
	// belong in that blast radius, and the only thing done with this value is
	// handing it back to the package that minted it.
	//
	// It carries its own expiry, checked when the ceremony finishes. A
	// challenge left in a long-lived session is a replay window that stays
	// open as long as the tab does.
	PendingPasskey string

	// OIDCNonce is the nonce sent with the authorization request. The callback
	// requires the ID token to echo it back.
	OIDCNonce string

	// OIDCCodeVerifier is the PKCE code_verifier whose challenge was sent with
	// the authorization request. It is presented at token exchange.
	OIDCCodeVerifier string

	// PendingUntil is the moment a half-signed-in session stops being usable.
	// It is a deadline rather than a start time so the limit is decided once,
	// where the session is born (PendingDeadline), and nothing downstream has to
	// know which kind of pending session it is looking at.
	//
	// Not refreshed on later saves, except that OwingEnrolment and
	// OwingPasskeyAfterCode set it afresh when they leave a session owing a
	// passkey. Zero when MFAPassed is true or the session
	// is pre-login (UserID is nil); zero on a pending session means it was
	// saved before this field existed, and PendingExpired treats that as expired.
	PendingUntil time.Time
}

// SessionName is the session cookie's name.
//
// It was ohd_session until the rename to Go Help Desk. Renaming a cookie logs
// everyone out, because the browser keeps sending the old name and the server
// no longer reads it — so it was done in the same release as the HKDF label
// rename (see sessionkeys.go), which invalidates every session anyway. One
// logout, not two.
const SessionName = "ghd_session"

// SessionDataKey is the key SessionData is stored under inside a session.
//
// Named because the session store reads it too: it lifts the user id out of
// the payload into an indexed column so every session a user holds can be
// revoked without decoding each row. A bare string literal in two packages is
// how those two quietly stop agreeing.
const SessionDataKey = "session"

const (
	// MFACodeWindow is how long a person has to enter a code from a factor
	// they already have, after the password step.
	MFACodeWindow = 5 * time.Minute
	// MFAEnrolWindow is longer because first-time enrolment means installing
	// an app and scanning a code.
	MFAEnrolWindow = 15 * time.Minute
	// PreLoginWindow is how long a session that belongs to nobody yet (the
	// OIDC state, a passkey challenge) lives. GET /auth/oidc/login is anonymous
	// and writes one per hit, so it must not get the full session lifetime; it
	// only has to outlast one trip to the identity provider.
	PreLoginWindow = 10 * time.Minute
	// SAMLRelinkWindow is how long a new NameID waits for the administrator it
	// belongs to to confirm it with their password. Derived, not chosen: the
	// pre-login row lives PreLoginWindow until the password, and the longest
	// second step after it (enrolling a factor) gets MFAEnrolWindow.
	SAMLRelinkWindow = PreLoginWindow + MFAEnrolWindow
)

const (
	// RecentAuthWindow is how old a session's proof of identity may be for the
	// routes that make or replace a credential. A constant, not a setting
	// (C-02): a knob here is a knob an attacker with an admin session turns.
	RecentAuthWindow = 15 * time.Minute

	// LocalProofWindow is how old a proof may be where the person has to give one
	// for the very action (middleware.RequireLocalProof): long enough to send the
	// request again after it, too short to ride on an earlier one.
	LocalProofWindow = 2 * time.Minute
	// SSOFreshProofWindow is how old an identity provider's own authentication
	// time may be when a sign-in was started as a re-authentication. Shorter
	// than RecentAuthWindow because the person has just been sent to the
	// provider to prove it.
	SSOFreshProofWindow = 5 * time.Minute
)

// ProofClockSkew is how far ahead of this server's clock a proof's time may be
// and still count: a provider or a replica whose clock runs a little fast is
// not a reason to refuse a person. Anything further ahead is not a proof.
const ProofClockSkew = time.Minute

// SSOProvedAt is the ProvedAt of an SSO sign-in: the moment the provider says
// it authenticated the person (the OIDC auth_time claim, or the AuthnInstant of
// a SAML re-authentication; an ordinary SAML sign-in passes none), never later than now, and ZERO from a provider that says
// nothing (C-02). A silent sign-in on an old provider session therefore carries
// the old time, and one with no time at all carries none: the session works and
// the routes that need a proof ask for one. Calling "no time" now would let a
// borrowed browser with a live provider session mint a fresh proof by simply
// not asking for re-authentication, on any provider that leaves auth_time out
// of an ordinary ID token (OIDC Core requires it only when max_age was sent).
//
// A caller that has its own reason to call the moment a proof (the password
// step, a session pending enrolment) sets ProvedAt itself and does not ask
// here.
func SSOProvedAt(asserted, now time.Time) time.Time {
	if asserted.IsZero() {
		return time.Time{}
	}
	if asserted.After(now) {
		return now
	}
	return asserted
}

// SSOFresh reports whether a provider's authentication time is recent enough
// to answer a re-authentication: present, at most SSOFreshProofWindow old, and
// not further ahead of now than ProofClockSkew.
func SSOFresh(asserted, now time.Time) bool {
	return !asserted.IsZero() &&
		now.Sub(asserted) <= SSOFreshProofWindow &&
		asserted.Sub(now) <= ProofClockSkew
}

// PendingDeadline is the PendingUntil for a session created now that has
// passed the password but owes a second factor. enrolment is true when the
// factor is yet to be set up rather than entered.
func PendingDeadline(now time.Time, enrolment bool) time.Time {
	if enrolment {
		return now.Add(MFAEnrolWindow)
	}
	return now.Add(MFACodeWindow)
}

// PendingExpired reports whether this is a half-signed-in session (password
// passed, MFA not) whose deadline has passed. A pending session with no
// deadline was saved before PendingUntil existed; with no way to tell how old
// it is, it counts as expired, and its holder signs in again.
func (s SessionData) PendingExpired(now time.Time) bool {
	if s.MFAPassed || s.UserID == uuid.Nil {
		return false
	}
	return s.PendingUntil.IsZero() || now.After(s.PendingUntil)
}

// AccountFactors is what an account holds now, as read at load.
type AccountFactors struct {
	TOTP            bool
	TOTPFingerprint string
	Passkeys        []uuid.UUID
}

// Any reports whether the account holds a second factor of either kind.
func (a AccountFactors) Any() bool {
	return a.TOTP || len(a.Passkeys) > 0
}

// TOTPFingerprint is the value a "totp:" ProvedWith carries: the first 16 hex
// characters of the SHA-256 of the stored secret. It must match the SQL in
// the GetSession query exactly (see totpfingerprint_db_test.go).
func TOTPFingerprint(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:])[:16]
}

// ProvedLocally is whether a session's proof was made with this help desk's own
// credentials (the password, an authenticator code, a passkey) and not by an
// identity provider's word or by nothing. It is what a SAML relink confirmation
// requires of the session it is made from.
func ProvedLocally(sd SessionData) bool {
	p := sd.ProvedWith
	return p == "password" || strings.HasPrefix(p, "totp:") || strings.HasPrefix(p, "passkey:")
}

// Restricted reports whether a signed-in session must be confined to the
// cleanup screen: the account holds a factor the session did not prove now.
// Only a session that passed MFA is ever restricted; an account with no
// factor restricts nothing, and an SSO sign-in is trusted as the identity
// provider's own proof. The instance's MFA setting plays no part (World B).
func Restricted(sd SessionData, a AccountFactors) bool {
	switch {
	case !a.Any(), !sd.MFAPassed, sd.ProvedWith == "sso":
		return false
	case !sd.FactorVerified:
		return true
	}
	return ProofLost(sd, a)
}

// ProofLost reports whether a session's factor proof is one the account no
// longer holds: the TOTP it verified has been replaced or removed, or the
// passkey it used is gone. It is the staleness half of Restricted, without the
// MFAPassed test: a session that has not finished its second step is not
// restricted by the load rule, but it must not write a factor on a proof the
// account has replaced (see userstore's liveCaller). A session that verified
// nothing, an SSO sign-in, a legacy session, and any account with no factor,
// has no proof lost.
func ProofLost(sd SessionData, a AccountFactors) bool {
	p := sd.ProvedWith
	switch {
	case !a.Any(), !sd.FactorVerified, p == "sso", p == "":
		return false // p == "": legacy, trusted at load
	case strings.HasPrefix(p, "passkey:"):
		id, err := uuid.Parse(strings.TrimPrefix(p, "passkey:"))
		return err != nil || !slices.Contains(a.Passkeys, id)
	case strings.HasPrefix(p, "totp:"):
		// An empty fingerprint on a TOTP account matches "totp:" literally. That
		// is unreachable (the SQL hash of an enabled secret is never empty), and
		// it is pinned by the "totp, empty fingerprint..." rows of TestRestricted
		// in restricted_test.go.
		return !a.TOTP || strings.TrimPrefix(p, "totp:") != a.TOTPFingerprint
	default:
		return true // "none", and anything unknown
	}
}

// ProvesFactor reports whether a session's proof names a factor the account
// still holds: a passkey by id, or the TOTP secret's current fingerprint. A
// session that did not verify a factor proves none, whatever ProvedWith says;
// "password", "sso", "none" and anything unknown prove nothing here. This is
// the per-session test the ending rule applies to every other session of the
// account after a first factor, a replacement or a removal.
func ProvesFactor(sd SessionData, a AccountFactors) bool {
	if !sd.FactorVerified {
		return false
	}
	p := sd.ProvedWith
	switch {
	case strings.HasPrefix(p, "passkey:"):
		id, err := uuid.Parse(strings.TrimPrefix(p, "passkey:"))
		return err == nil && slices.Contains(a.Passkeys, id)
	case strings.HasPrefix(p, "totp:"):
		return a.TOTP && strings.TrimPrefix(p, "totp:") == a.TOTPFingerprint
	default:
		return false
	}
}

// OwingEnrolment returns the session a caller is left with when its own write
// removed the account's last factor and the account must enrol one again: the
// password was proved, no factor was, and the person has the enrolment window
// to add one. passkey selects which factor is owed. The window never outlasts
// the proof it rests on (the sign-in's rule, see PendingDeadline's caller), so
// the enrol routes' RequireRecentAuth still holds throughout it.
func (s SessionData) OwingEnrolment(passkey bool, now time.Time) SessionData {
	s.MFAPassed = false
	s.FactorVerified = false
	s.PasskeyOwed = passkey
	s.PasskeyHeld = false
	s.ProvedWith = "none"
	s.PendingMFASecret = ""
	s.PendingPasskey = ""
	s.PendingUntil = now.Add(MFAEnrolWindow)
	if proofEnd := s.ProvedAt.Add(RecentAuthWindow); proofEnd.Before(s.PendingUntil) {
		s.PendingUntil = proofEnd
	}
	return s
}

// OwingPasskeyAfterCode is the session a correct code leaves behind for a
// restricted session whose role requires a passkey and whose account holds
// none: the state a password-and-code sign-in in that role reaches. The code
// is kept as the proved factor (FactorVerified, ProvedWith, ProvedAt), MFA is
// not passed, and a first passkey is owed within the enrolment window, which
// never outlasts the proof.
func (s SessionData) OwingPasskeyAfterCode(now time.Time) SessionData {
	s.MFAPassed = false
	s.PasskeyOwed = true
	s.PasskeyHeld = false
	s.PendingPasskey = ""
	s.PendingUntil = now.Add(MFAEnrolWindow)
	if proofEnd := s.ProvedAt.Add(RecentAuthWindow); proofEnd.Before(s.PendingUntil) {
		s.PendingUntil = proofEnd
	}
	return s
}
