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

	// FactorVerified: this session proved a second factor (TOTP, passkey, a factor
	// just enrolled, or an MFA-asserting identity provider). MFAPassed is also true
	// when none was owed, and such a session must not replace a factor the account has
	// since gained (#333). Only adding or removing a factor reads it. False on old
	// sessions, which fails closed (TestMFA_PasswordAloneCannotReEnrol).
	FactorVerified bool

	// PasskeyOwed: this sign-in must end with a passkey, so a TOTP code proves a
	// factor but does not pass MFA (#616c). Set at session creation from the role's
	// policy, or by OwingEnrolment and OwingPasskeyAfterCode; a policy change alone
	// revokes nobody. Carried through every rewrite of a pending session and cleared
	// only when a passkey sets MFAPassed (TestChangePassword_CarriesPasskeyOwed,
	// TestPasskeyLoginFinish_ClearsPasskeyOwed).
	PasskeyOwed bool

	// PasskeyHeld: the passkey owed is one the account ALREADY had, so the session may
	// neither register nor delete a passkey. Otherwise a TOTP code or IdP assertion
	// would buy a new authenticator without the owner's key. Set, carried and cleared
	// with PasskeyOwed; admin remove-key or Reset MFA is the way back for a lost key
	// (TestOwed_PasskeyHeld).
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

	// ProvedAt is the last time the holder proved who they are (password, existing
	// factor, provider sign-in time, or POST /me/reauth; C-02). RequireRecentAuth
	// refuses credential changes past RecentAuthWindow. Enrolling a factor never sets
	// it, so a borrowed session cannot manufacture a proof; other rewrites carry it.
	// Zero on old sessions, which fails closed (TestProvedAt_EnrolmentNeverRefreshesIt,
	// TestProvedAt_CarriedByEveryRewrite).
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

	// PendingMFASecret is a TOTP secret shown but not yet confirmed. Do not write it to
	// the user row before confirmation: that replaces the working authenticator and an
	// abandoned enrolment locks the user out
	// (TestMFA_AbandonedEnrolmentLeavesTheCurrentAuthenticatorWorking).
	PendingMFASecret string

	// PendingPasskey is a staged WebAuthn challenge as opaque JSON: nothing reaches the
	// account until the key is proved. Opaque so that this widely imported package does
	// not depend on the WebAuthn library. It carries its own expiry, checked at finish,
	// so a long-lived session is not an open replay window
	// (TestStagedChallenge_ExpiresAndDoesNotSlide).
	PendingPasskey string

	// OIDCNonce is the nonce sent with the authorization request. The callback
	// requires the ID token to echo it back.
	OIDCNonce string

	// OIDCCodeVerifier is the PKCE code_verifier whose challenge was sent with
	// the authorization request. It is presented at token exchange.
	OIDCCodeVerifier string

	// PendingUntil is when a half-signed-in session stops working, fixed at creation
	// (PendingDeadline) and not refreshed, except by OwingEnrolment and
	// OwingPasskeyAfterCode. Zero once MFAPassed or before login. Zero on a pending
	// session is treated as expired (TestSessionData_PendingExpired,
	// TestPasskeyRequired_PasswordChangeDoesNotExtendThePendingDeadline).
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
	// OIDC state, for one) lives. GET /auth/oidc/login is anonymous and writes
	// one per hit, so it must not get the full session lifetime; it only has to
	// outlast one trip to the identity provider.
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

// SSOProvedAt is an SSO sign-in's ProvedAt: when the provider says it
// authenticated the person (auth_time, or a SAML re-authentication's
// AuthnInstant), never later than now, and ZERO if it says nothing (C-02). Do not
// default it to now: a borrowed browser with a live provider session would get a
// fresh proof by not asking for re-authentication (TestSSOProvedAt). A caller with
// its own proof sets ProvedAt itself.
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

// ProofLost reports whether the factor a session verified is gone from the account
// (TOTP replaced or removed, passkey deleted). It is Restricted without the
// MFAPassed test, so a half-signed-in session cannot write a factor on a replaced
// proof (see userstore's liveCaller). A session that verified nothing has lost
// nothing (TestProofLost, TestLiveCaller_HalfSignedInWithLostProofIsStale).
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
