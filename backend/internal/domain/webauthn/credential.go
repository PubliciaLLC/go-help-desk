// Package webauthn holds the credentials a person registers to sign in with a
// passkey or a hardware security key.
//
// Storage and retrieval only, at this stage. The registration and assertion
// ceremonies are not here and will not be hand-written when they arrive: they
// belong to github.com/go-webauthn/webauthn, because being exactly right about
// them is the whole value of the feature. See docs/DESIGN.md → Authentication
// → Passkeys (WebAuthn).
package webauthn

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
)

// Credential is one registered authenticator.
type Credential struct {
	ID     uuid.UUID `json:"id"`
	UserID uuid.UUID `json:"-"`

	// CredentialID is what the authenticator generated, raw bytes. Unique
	// across the instance, enforced by the schema rather than by a check
	// here: see the column comment in migration 000029.
	CredentialID []byte `json:"-"`

	// PublicKey is verification material, COSE-encoded. Not a secret — the
	// point of the feature is that losing this table does not let an attacker
	// authenticate as anybody, which is not true of a TOTP secret.
	PublicKey []byte `json:"-"`

	// SignCount is the last counter the authenticator reported, and the
	// reference a later assertion has to beat. Most authenticators report zero
	// forever, which is accepted; any other counter that fails to advance is
	// refused as a suspected clone (#616b).
	SignCount int64 `json:"-"`

	// Transports is fed back on the sign-in challenge as
	// allowCredentials[].transports, so the browser can skip authenticators
	// that cannot satisfy the request. It is not kept for a future screen.
	Transports []string `json:"transports"`

	// AAGUID names the authenticator model. Nothing reads it yet; it is free
	// at registration and unrecoverable afterwards.
	AAGUID []byte `json:"-"`

	// BackupEligible and BackupState say whether this credential is synced
	// across devices rather than bound to one authenticator. They are the
	// only way an administrator can tell a hardware key from an iCloud or
	// Google passkey after the fact, which is the distinction the design's
	// phishing-resistance claim turns on.
	BackupEligible bool `json:"backup_eligible"`
	BackupState    bool `json:"backup_state"`

	// Name is what its owner called it, and may be empty. An unnamed
	// credential is described by its transports and its age rather than by
	// its AAGUID, which would leak the model into a label.
	Name string `json:"name"`

	CreatedAt  time.Time  `json:"created_at"`
	LastUsedAt *time.Time `json:"last_used_at"`
}

// Synced reports whether this credential lives in a cloud keychain rather than
// on one authenticator.
//
// Both flags, not just BackupState: eligible-but-not-backed-up is a credential
// that CAN be synced and currently is not, which is not the same as one that
// never can be. An administrator asking "is our second factor hardware-backed"
// is asking about the first.
func (c Credential) Synced() bool { return c.BackupEligible }

// ErrCredentialExists is a credential id already registered on this instance.
//
// The schema decides this, not a lookup here: the unique index is what makes
// it true under concurrency, and a read-then-insert has a window between the
// read and the insert whatever the read said.
var ErrCredentialExists = errors.New("this credential is already registered")

// ErrAlreadyProtected is a first-factor write refused because the account
// already holds a second factor, a TOTP enrolment or a passkey.
var ErrAlreadyProtected = errors.New("this account already has a second factor")

// ErrSessionStale is a session's write refused because the session is from
// before a recovery of the account (its security epoch moved). Nothing was
// written.
var ErrSessionStale = errors.New("the session was ended by a change to the account")

// ErrNotFound is a credential that does not exist, or does not belong to the
// user asking about it. Deliberately one error for both: telling a caller
// that somebody else's credential id is real is an answer they were not
// entitled to.
var ErrNotFound = errors.New("credential not found")

// Store is persistence for registered credentials.
type Store interface {
	Create(ctx context.Context, c Credential) error
	ListByUser(ctx context.Context, userID uuid.UUID) ([]Credential, error)
	// GetByCredentialID is the sign-in lookup: an assertion carries the
	// credential id and nothing else.
	GetByCredentialID(ctx context.Context, credentialID []byte) (Credential, error)
	// CreateFromSession is Create for a session of the security epoch given:
	// it writes only while the account still has that epoch, and only while
	// callerSession is still a session that may make the change (not ended, and
	// not restricted by the factors the account holds). It reports
	// ErrSessionStale otherwise (a recovery, or an ended or restricted session,
	// landed while the request was in flight). firstOnly is a session that has not proved a second factor: it
	// writes only if the account holds none, and reports ErrAlreadyProtected
	// otherwise. See the store for how the writers of a factor are ordered
	// (#617). The count is the sessions the write ended: a first factor ends the
	// other sessions that did not prove a second step; any other write ends none.
	CreateFromSession(ctx context.Context, c Credential, epoch int64, callerSession string, firstOnly bool) (sessionsEnded int, err error)
	// CountForUser answers whether this account has a passkey, which is what
	// lets one satisfy the instance's MFA requirement.
	CountForUser(ctx context.Context, userID uuid.UUID) (int64, error)
	// Touch records a successful assertion. Called off the authentication
	// path: a sign-in must not wait on it or fail because of it.
	Touch(ctx context.Context, id uuid.UUID, signCount int64) error
	// Delete removes one credential, scoped to its owner in the statement.
	// Reports ErrNotFound when the id is not this user's.
	Delete(ctx context.Context, id, userID uuid.UUID) error
}
