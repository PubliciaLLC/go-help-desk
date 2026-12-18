package user

import "errors"

// FactorChangeEnds is the owner's two optional boxes on a change to their own
// factors: "Sign out my other sessions" and "Also disconnect connected apps".
// Both are unticked by default; a change honours only what is ticked.
type FactorChangeEnds struct {
	OtherSessions bool
	Apps          bool
}

// FactorChangeResult is what an owner's factor change did to the account's
// sessions and connections.
//
// Epoch is the account's security epoch afterwards. It moves only when
// OtherSessions ended every other session, and the caller's session must then
// be re-minted under it.
//
// SessionsEnded counts session rows deleted. CallerRestricted says the asking
// session must be re-minted as "none" and sent to the cleanup screen.
type FactorChangeResult struct {
	// Replaced says the change replaced an authenticator the account already had.
	Replaced         bool
	Epoch            int64
	SessionsEnded    int
	CallerRestricted bool
	// EnrolRequired says the removal took the account's last factor under a
	// role that requires one, and the caller (not SSO) owes an enrolment. The
	// caller's own row is gone; the handler mints it a new session owing one.
	EnrolRequired bool
	// SecondStepAtNextSignIn says the removal took the account's last factor
	// under a role that requires one, and the caller is SSO, so it owes nothing
	// now: its next password sign-in will ask for a second step.
	SecondStepAtNextSignIn bool
	ConnectionsRevoked     int64
}

// EndUnverifiedResult is what ending the restricted sessions did. SessionsEnded
// counts every session deleted, the caller's included when it was restricted;
// CallerEnded says the caller's own session was one of them.
type EndUnverifiedResult struct {
	SessionsEnded      int
	CallerEnded        bool
	ConnectionsRevoked int64
}

// The refusals of a removal that would leave the account weaker than its role
// allows. Each is decided under the account's row lock, and nothing changes
// when one is returned.
var (
	// ErrLastPasskeyRequired: the role requires a passkey and this removal
	// would leave the account with none.
	ErrLastPasskeyRequired = errors.New("the role requires a passkey")
	// ErrNoSecondFactor: the account holds no second factor, so there is no
	// restriction to end sessions over (EndRestrictedSessions).
	ErrNoSecondFactor = errors.New("the account has no second factor")
	// ErrAppsBoxNeedsVerifiedCaller: end-unverified was asked to disconnect the
	// account's apps by a session that is itself restricted. Nothing ends.
	ErrAppsBoxNeedsVerifiedCaller = errors.New("a session that has not proved a current factor cannot disconnect apps")
)
