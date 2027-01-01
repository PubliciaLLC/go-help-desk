package user

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
)

// ErrNotFound is the sentinel every Store wraps when a lookup finds no row.
// It lives here, not in the store package, because internal/domain must not
// import internal/database: the service needs to tell "no such record" apart
// from "the store failed", and this is the only shared vocabulary for it.
var ErrNotFound = errors.New("not found")

// Store is the persistence interface for users.
// Implementations live in internal/database/userstore.
type Store interface {
	// MFA attempt tracking. Durable rather than in memory, because a counter
	// that a restart clears is not a limit on a six-digit secret.
	// Each lock is twice as long as the last, from lockFor up to maxLock.
	ClaimMFAAttempt(ctx context.Context, id uuid.UUID, maxAttempts int, lockFor, maxLock time.Duration) (attempts int, lockedUntil *time.Time, err error)
	RecordMFAFailure(ctx context.Context, id uuid.UUID, maxAttempts int, lockFor time.Duration) (attempts int, lockedUntil *time.Time, err error)
	ClearMFAFailures(ctx context.Context, id uuid.UUID) error
	// AcceptTOTPStep records step as the last TOTP step the account accepted
	// and clears the attempt count, in one statement, only while the account
	// still holds secret and step is after the last one recorded (S-21). It
	// reports whether it did; false means the code was used already, or the
	// secret changed after it was read.
	AcceptTOTPStep(ctx context.Context, id uuid.UUID, secret string, step int64) (bool, error)
	GetMFALock(ctx context.Context, id uuid.UUID) (attempts int, lockedUntil *time.Time, err error)

	// CountAll counts every row, including disabled and soft-deleted
	// accounts. Count, which excludes them, is the wrong question for
	// "has this instance ever been set up".
	CountAll(ctx context.Context) (int64, error)
	// ListAssignableStaff is the id-and-name list staff need to assign work.
	ListAssignableStaff(ctx context.Context) ([]AssignableStaff, error)
	// UpdateProfile writes only the address and the name, so an edit cannot
	// silently revert a role, a password or an MFA enrolment that changed
	// while the request was in flight.
	UpdateProfile(ctx context.Context, id uuid.UUID, email, displayName string) error
	// SetEmailPreferences writes only the switches the patch names, for the
	// same reason UpdateProfile is narrow (#441).
	SetEmailPreferences(ctx context.Context, id uuid.UUID, p EmailPreferencesPatch) error
	// SetTheme writes only the appearance choice (#709), for the same reason,
	// and leaves updated_at alone. No live row is ErrNotFound.
	SetTheme(ctx context.Context, id uuid.UUID, t Theme) error
	// SetPasswordHash, SetMFA and SyncFederated each write the one thing they
	// name. The whole-row Update below carries a copy of every column, so a
	// caller that reads, thinks, and then writes puts back whatever changed
	// while it was thinking — and for a password change, the thinking is a
	// bcrypt hash the account holder chose the moment of.
	//
	// disconnectApps ends the account's MCP connections in the same
	// statement, and writes the connections_revoked entry (the owner is the
	// actor) in the same transaction; false touches none of them.
	//
	// The write happens only while the account still holds from.VerifiedHash
	// and from.SessionEpoch: ErrCurrentPasswordChanged or ErrSessionStale
	// (nothing changed) when one moved, ErrNotFound for a deleted account. It
	// returns the account's new security epoch.
	SetPasswordHash(ctx context.Context, id uuid.UUID, hash string, from PasswordProof, disconnectApps bool) (int64, error)
	// RehashPassword replaces oldHash with newHash only while oldHash is still
	// the stored hash, and reports whether it did. False means the password
	// changed meanwhile, which is not an error (#453).
	RehashPassword(ctx context.Context, id uuid.UUID, oldHash, newHash string) (bool, error)
	// CountBelowCost counts the accounts that would have to reset their
	// password when the grace period ends: enabled, not an administrator, not
	// a service account, with a bcrypt hash made below cost.
	CountBelowCost(ctx context.Context, cost int) (int, error)
	// FactorHoldersByRole counts the accounts that hold an authenticator app or
	// a passkey, by role, with every role present.
	FactorHoldersByRole(ctx context.Context) (map[Role]int, error)
	// SetMFA writes the TOTP columns as given, with no condition. Not for a
	// session's write: that is SetSessionMFA.
	SetMFA(ctx context.Context, id uuid.UUID, secret string, enabled bool) error
	// SetSessionMFA is a session's TOTP write: refused with ErrSessionStale
	// (nothing written) once the account's security epoch is no longer the
	// session's epoch. replace says the session proved a factor and may
	// replace a TOTP; otherwise the secret is adopted only if the account
	// holds no second factor when the row is written, neither a TOTP (#338)
	// nor a passkey (#617). It reports whether the secret was written. step is
	// the TOTP step the confirming code matched (S-21), written with the secret.
	//
	// callerSession and ends are the owner's change (see FactorChangeEnds): the
	// caller's proof decides which sessions end or are restricted, under the
	// lock. The replacement's sessions are decided here, not by the caller.
	SetSessionMFA(ctx context.Context, id uuid.UUID, secret string, step int64, epoch int64, replace bool, callerSession string, ends FactorChangeEnds) (bool, FactorChangeResult, error)
	// EnableMFAIfStillEnrolled turns the flag on using the secret already on
	// the row, so a caller that read, validated a code, and then wrote does
	// not carry a copy of the secret across that gap. False means there was
	// no secret left to enable.
	EnableMFAIfStillEnrolled(ctx context.Context, id uuid.UUID) (bool, error)
	SyncFederated(ctx context.Context, id uuid.UUID, email, displayName string) error
	// AdoptOIDCSubject binds an OIDC subject to a live, enabled local account
	// that still holds email (ignoring case), is not an administrator or a
	// service account and has no SAML or OIDC subject, and reports whether it
	// applied. The takeover rule lives in the statement, so an account promoted,
	// disabled or re-addressed between the lookup and the write is not adopted on
	// the strength of the older read. It means what LinkSAMLSubject means: one
	// table of rows is run against both. A deleted account that holds the
	// subject is retired in the same transaction (as CreateReleasingDeleted
	// does) and its id returned; a live holder is ErrAccountLinkRefused.
	AdoptOIDCSubject(ctx context.Context, id uuid.UUID, email, provider, subject, displayName string) (applied bool, released []uuid.UUID, err error)
	// ClearSSOBinding clears the SAML and OIDC subjects of a live account and
	// says which were there. False means it did not apply: no such live account,
	// or an administrator with no password, whose binding is their only way in.
	ClearSSOBinding(ctx context.Context, id uuid.UUID) (ClearedBinding, bool, error)
	// EmailIsTaken covers deleted rows too, because the unique constraint
	// does. GetByEmail is the login lookup and hides them.
	EmailIsTaken(ctx context.Context, email string) (bool, error)
	// CountOtherActiveAdmins counts the administrators left if this one
	// stopped being one, so the last of them cannot be removed.
	// These three do their check and their write in one statement, so two of
	// them racing cannot both decide they are allowed. Each reports whether
	// it applied. Counting first and writing second lost that race: measured,
	// one administrator sending "remove Bob" and "remove me" together left
	// the instance with no administrator every time.
	//
	// canSignIn is the administrators who have a way in: removing one of them
	// is refused unless another of them remains.
	//
	// Each also ends the account's MCP connections, in the same statement
	// and transaction, and writes a connections_revoked entry when any went.
	//
	// Each also deletes, in the same transaction, the API keys the change takes
	// away, and reports how many (0 when it did not apply): every key for a
	// disable or a delete, and for a role change every key holding a scope not
	// in keepScopes (all of them when keepScopes is empty). When any went, the
	// store writes the account's api_keys_revoked audit entry in that same
	// transaction, with actorID (nil: no signed-in person), so the entry and the
	// change stand or fall together: an entry that cannot be written fails the
	// change.
	DisableUnlessLastAdmin(ctx context.Context, id uuid.UUID, canSignIn []uuid.UUID, actorID *uuid.UUID) (applied bool, keysRevoked int64, err error)
	SoftDeleteUnlessLastAdmin(ctx context.Context, id uuid.UUID, canSignIn []uuid.UUID, actorID *uuid.UUID) (applied bool, keysRevoked int64, err error)
	SetRoleUnlessLastAdmin(ctx context.Context, id uuid.UUID, role string, keepScopes []string, canSignIn []uuid.UUID, actorID *uuid.UUID) (applied bool, keysRevoked int64, err error)
	// SetDomainExemption sets the allowed-domain exemption of a live
	// administrator and writes its audit entry in the same transaction. False
	// means nothing applied: not a live administrator, or already that value.
	SetDomainExemption(ctx context.Context, id uuid.UUID, exempt bool, actorID *uuid.UUID) (applied bool, err error)

	// GetByEmailAnyState is the row holding this address, ignoring case, live
	// or deleted, person or service account (ErrNotFound when none does). When
	// legacy rows differ only in case it picks one deterministically: live,
	// then the exact lower-case address, then not SAML-created, then oldest.
	// GetByEmail is the login lookup and hides the ones that must not sign in.
	GetByEmailAnyState(ctx context.Context, email string) (User, error)
	// RelinkSAMLSubject replaces the SAML subject of a live, enabled account
	// that SAML created, and returns it. False means the row no longer meets
	// that rule (deleted, disabled or changed meanwhile). An empty displayName
	// leaves the stored name alone.
	RelinkSAMLSubject(ctx context.Context, id uuid.UUID, provider, subject, displayName string) (User, bool, error)
	// RelinkSAMLSubjectFrom is RelinkSAMLSubject that also requires the account
	// to hold oldSubject now, and no other account to hold subject: the write
	// an administrator's confirmed relink makes. False means a row no longer
	// meets that rule; nothing was written.
	RelinkSAMLSubjectFrom(ctx context.Context, id uuid.UUID, provider, oldSubject, subject, displayName string) (User, bool, error)
	// LinkSAMLSubject binds a SAML subject to a live, enabled local account that
	// still holds email (ignoring case), is not an administrator or a service
	// account and has no SAML or OIDC subject, and returns it. False means the
	// row no longer meets that rule. An empty displayName leaves the stored
	// name alone.
	LinkSAMLSubject(ctx context.Context, id uuid.UUID, email, provider, subject, displayName string) (User, bool, error)
	// CreateReleasingDeleted creates u after freeing u's address from a
	// deleted row that holds it, in one transaction: the old row's address
	// becomes deleted-<id>@invalid and its SAML and OIDC subjects are cleared, so the row,
	// and whatever points at it, stays. scope limits what may be freed by
	// address to the rows one provider created. A deleted row that holds u's
	// OIDC subject is freed too, whatever its address: the subject is unique
	// across every row, deleted ones included, so a person whose address
	// changed since they were deleted would otherwise never sign in again. It
	// returns the ids of the rows it freed, none when there were none, and a
	// unique-violation error or ErrEmailTaken when a live row holds the address
	// (or another create got there first).
	CreateReleasingDeleted(ctx context.Context, u User, scope ReleaseScope) (released []uuid.UUID, err error)

	Create(ctx context.Context, u User) error
	GetByID(ctx context.Context, id uuid.UUID) (User, error)
	// GetByIDs is GetByID for many ids in one statement. An id with no live
	// account is left out of the result, not an error.
	GetByIDs(ctx context.Context, ids []uuid.UUID) ([]User, error)
	GetByIDAdmin(ctx context.Context, id uuid.UUID) (User, error)
	GetByEmail(ctx context.Context, email string) (User, error)
	GetBySAMLSubject(ctx context.Context, provider, subject string) (User, error)
	GetByOIDCSubject(ctx context.Context, provider, subject string) (User, error)
	// NameSAMLProvider gives the links recorded under a metadata source the
	// entity ID that source holds (SAMLMetadataSource).
	NameSAMLProvider(ctx context.Context, source, entityID string) error
	// ClearSSOLinks clears the links of protocol made at provider, except those of
	// administrators with no password, which it returns, and writes the audit
	// entries in the same transaction.
	ClearSSOLinks(ctx context.Context, protocol, provider string, actorID *uuid.UUID) (ClearedLinks, error)
	// ListSSOLinksNotKept is whose link of protocol at from would stay there if
	// from were renamed to, because to already has the subject.
	ListSSOLinksNotKept(ctx context.Context, protocol, from, to string) ([]uuid.UUID, error)
	// ListSSOLinks counts the linked people by protocol and provider.
	ListSSOLinks(ctx context.Context) ([]SSOLinks, error)
	// Update, SoftDelete and Disable below do NOT delete the account's API keys
	// (C-03), and Update writes the role without doing so either. They are not
	// the way to change a role, delete an account or disable one: those are
	// SetRoleUnlessLastAdmin, SoftDeleteUnlessLastAdmin and
	// DisableUnlessLastAdmin, which also hold the last-administrator guard. Do
	// not call these three for that, however convenient they look.
	Update(ctx context.Context, u User) error
	SoftDelete(ctx context.Context, id uuid.UUID) error
	Restore(ctx context.Context, id uuid.UUID) error
	Disable(ctx context.Context, id uuid.UUID) error
	Enable(ctx context.Context, id uuid.UUID) error
	List(ctx context.Context, limit, offset int) ([]User, error)
	// SearchAdmin is the paged admin list: one page of the accounts matching
	// role ("" = any) and q (a substring of email or display name, "" = all),
	// and how many match in total.
	// serviceAccount filters on the service-account flag: nil = both, true = only
	// service users, false = only people. disabled does the same for the
	// disabled flag: nil = both, true = only disabled, false = only enabled.
	SearchAdmin(ctx context.Context, role, q string, serviceAccount, disabled *bool, limit, offset int) ([]User, int64, error)
	// LookupRequesters is the requester picker's search (#444): at most ten
	// accounts that a ticket can be filed for (not disabled, deleted or a
	// service account) whose email or display name contains q, in one read,
	// ordered by display name then id.
	LookupRequesters(ctx context.Context, q string) ([]User, error)
	// LookupRequesterByID is the same lookup for one id: ErrNotFound for an
	// account that does not exist and for one LookupRequesters leaves out.
	LookupRequesterByID(ctx context.Context, id uuid.UUID) (User, error)
	// LookupRequesterByEmail is the same rule for a typed address, compared
	// ignoring case: ErrNotFound for an address with no account and for one
	// whose account LookupRequesters leaves out.
	LookupRequesterByEmail(ctx context.Context, email string) (User, error)
	// ListActiveAdmins returns every administrator who is neither disabled nor
	// soft-deleted, in full — not a count, unlike CountOtherActiveAdmins. The
	// SSO-settings guard (#300) has to know WHICH administrators would still
	// have a way to authenticate after a change, not merely how many remain.
	ListActiveAdmins(ctx context.Context) ([]User, error)
	Count(ctx context.Context) (int64, error)
	// ClearFactors removes the authenticator AND every passkey, and ends every
	// session, in one statement; it reports how many passkeys went. All or
	// nothing, and ErrNotFound for an id that matches no user.
	//
	// ClearFactors and AdminSetPassword also end the account's MCP connections
	//, in that statement, and write the connections_revoked entry with
	// actorID (nil: no signed-in person) in the same transaction. reason is the
	// entry's connection_reason (ConnReasonMFAReset, ConnReasonUnlocked).
	ClearFactors(ctx context.Context, id uuid.UUID, actorID *uuid.UUID, reason string) (passkeysRemoved int, err error)
	//
	// AdminSetPassword with revokeKeys also deletes every API key the account
	// owns, in the same transaction (after the statement holds the account's
	// row, so a key whose insert was waiting on it is seen and deleted), with
	// the api_keys_revoked entry: the reset and the revocation are all or
	// nothing.
	AdminSetPassword(ctx context.Context, id uuid.UUID, hash string, actorID *uuid.UUID, revokeKeys bool) error
	// RemovePasskey is an administrator removing one of a person's passkeys, a
	// recovery: it ends every session the person holds and every MCP
	// connection with its unspent approvals, moves the account's security epoch
	// on, and writes the connections_revoked entry naming actorID, all in one
	// transaction. The credential is matched on its owner; one that is not this
	// user's is webauthn.ErrNotFound, and nothing ends. The owner's own removal
	// is RemoveOwnPasskey, which ends only the sessions its rules name.
	RemovePasskey(ctx context.Context, userID, passkeyID uuid.UUID, actorID *uuid.UUID) error
	// RemoveOwnPasskey is the owner removing one of their passkeys: the rules
	// and the lock are in userstore.RemoveOwnPasskey.
	RemoveOwnPasskey(ctx context.Context, userID, passkeyID uuid.UUID, callerSession string, epoch int64,
		roleRequiresMFA, roleRequiresPasskey bool, ends FactorChangeEnds) (FactorChangeResult, error)
	// EndRestrictedSessions ends every restricted session of the account (see
	// userstore.EndRestrictedSessions). ErrNoSecondFactor, nothing ended, when
	// the account holds no factor; ErrAppsBoxNeedsVerifiedCaller, nothing ended,
	// when apps is set and the caller's own session is restricted.
	EndRestrictedSessions(ctx context.Context, userID uuid.UUID, callerSession string, apps bool) (EndUnverifiedResult, error)
}

// ReleaseScope is which deleted rows holding an address a create may free.
type ReleaseScope string

const (
	// ReleaseAnyDeleted frees any deleted row: an administrator creating an
	// account, which cannot bring the old one back.
	ReleaseAnyDeleted ReleaseScope = ""
	// ReleaseSAMLCreated frees a deleted row that has a SAML subject: the
	// SAML sign-in of the person who was deleted.
	ReleaseSAMLCreated ReleaseScope = "saml"
	// ReleaseOIDCCreated frees a deleted row that has an OIDC subject.
	ReleaseOIDCCreated ReleaseScope = "oidc"
)
