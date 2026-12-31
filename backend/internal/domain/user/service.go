package user

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/pquerna/otp/totp"
	"golang.org/x/crypto/bcrypt"
	"golang.org/x/net/idna"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
)

// ProductionBcryptCost is the bcrypt cost for new hashes. Releases up to 1.2
// used bcrypt.DefaultCost (10) while the published security page said 12
// (#453). Hashes made at a lower cost are upgraded at the next sign-in, see
// VerifyPassword.
const ProductionBcryptCost = 12

// Service orchestrates user-related business operations.
type Service struct {
	store Store

	// ceiling is the scopes a role's keys may hold; see KeyCeiling.
	ceiling KeyCeiling

	// hashCost is the bcrypt cost for password hashing. Always
	// ProductionBcryptCost in production; see WithBcryptCost.
	hashCost int

	// compare checks a password against a hash. bcrypt.CompareHashAndPassword
	// outside tests, which swap it to count the work a sign-in spends.
	compare func(hash, plain []byte) error

	// signIns and proofs bound how many passwords are checked at once: anyone's at
	// the sign-in form, and a signed-in person's own. See checkTurns.
	signIns, proofs *checkTurns

	// dummyHash makes a miss cost the same as a hit; see compareAgainstDummyHash.
	// Made on first use, not in NewService: at cost 12 it is a quarter of a
	// second, which every construction would pay, tests included.
	dummyOnce sync.Once
	dummyHash []byte

	// expiry says when a hash below hashCost stops being upgraded and starts
	// being refused at sign-in (#453). Nil means never; see WithPasswordExpiry.
	expiry PasswordExpiry

	// ssoReach says what single sign-on admits now; see SetSSOReach.
	ssoReach SSOReach

	// audit records factor- and credential-clearing actions; see WithAuditStore.
	// Nil in most test harnesses, which is fine — writeAuditEntry no-ops without it.
	audit audit.Store

	// log records the best-effort failures the service swallows on purpose
	// (an audit write, a password rehash); see WithLogger, writeAuditEntry and
	// rehashIfBelowTarget. Injected rather than reached for as the global
	// log/slog functions, so this stays an explicit dependency rather than a
	// hidden one.
	log *slog.Logger

	// now is the clock the TOTP checks read; time.Now outside tests (S-21).
	// See SetClock in export_test.go.
	now func() time.Time

	// newPassword makes the password an imported account is given in Generate
	// mode. generatePassword outside tests, which swap it for a known marker to
	// look for it in what the service returns and writes (import_test.go).
	newPassword func() (string, error)
}

// KeyCeiling is the scopes an API key owned by a role may hold: what the role
// could have been issued, as the strings an api_keys row stores. nil or empty
// means the role holds no key at all (a requester).
//
// It is a function handed to NewService because this package cannot import
// auth, which owns the table (auth.KeyCeiling) and imports this one.
type KeyCeiling func(Role) []string

// NewService returns a Service backed by the given Store. ceiling is required:
// SetRole deletes every key of the account that holds a scope outside it, so a
// service without one would either delete every key at every role change or
// delete none and call itself safe, and neither is a thing to discover in
// production.
func NewService(store Store, ceiling KeyCeiling, opts ...Option) *Service {
	if ceiling == nil {
		panic("user.NewService: a key ceiling is required")
	}
	s := &Service{store: store, ceiling: ceiling, hashCost: ProductionBcryptCost, compare: bcrypt.CompareHashAndPassword, log: slog.Default(), now: time.Now, newPassword: generatePassword,
		signIns: newCheckTurns(runtime.GOMAXPROCS(0) / 2), proofs: newCheckTurns(runtime.GOMAXPROCS(0) / 4)}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

// dummyPassword is the plaintext behind the dummy hash. It is a literal in a
// public repository, so no code path may let a comparison against the dummy
// hash decide a sign-in.
const dummyPassword = "dummy password for constant-time misses"

// compareAgainstDummyHash burns the same work a real password check would.
//
// Without it, VerifyPassword returns in microseconds for an address with no
// account and takes the full bcrypt cost for one that has an account — a
// reliable enumeration oracle no matter how carefully the response body and
// status code are kept identical.
func (s *Service) compareAgainstDummyHash(plain string) {
	// At the configured cost, so a failed lookup spends the same time a real
	// comparison would. Generated rather than hard-coded because the cost is
	// configurable and a constant from another cost would time differently,
	// which is the whole thing being avoided.
	s.dummyOnce.Do(func() {
		if h, err := bcrypt.GenerateFromPassword([]byte(dummyPassword), s.hashCost); err == nil {
			s.dummyHash = h
		}
	})
	if len(s.dummyHash) == 0 {
		return
	}
	_ = s.compare(s.dummyHash, []byte(plain))
}

// ErrPasswordResetRequired is what VerifyPasswordForSignIn returns for a
// correct password on a hash made below the current cost, once the grace
// period has ended (#453). The caller tells the person to reset their password.
var ErrPasswordResetRequired = errors.New("password reset required")

// ErrLocalAuthNotAllowed is what VerifyPasswordForSignIn returns for a correct
// password on an account that must sign in by SAML (saml_enabled, not an
// administrator). The caller answers it exactly as a wrong password: a right
// password must not be told apart from a wrong one for an account that cannot
// use it (S-19). The account is returned with it, for the caller's log only.
var ErrLocalAuthNotAllowed = errors.New("password sign-in is not allowed for this account")

// ErrInvalidCredentials is what VerifyPasswordForSignIn returns for a wrong
// password. The account is returned with it, so the caller can name it in its
// log and audit without a second read of the row.
var ErrInvalidCredentials = errors.New("invalid credentials")

// PasswordExpiry supplies the date after which an old hash is refused. The
// admin settings service implements it; this package cannot import that one.
type PasswordExpiry interface {
	// PasswordRehashDeadline reports the end of the grace period, or false
	// when none is recorded, in which case nothing is refused.
	PasswordRehashDeadline(ctx context.Context) (time.Time, bool)
}

// WithPasswordExpiry makes VerifyPasswordForSignIn refuse hashes below the
// current cost once the policy's deadline has passed.
func WithPasswordExpiry(p PasswordExpiry) Option {
	return func(s *Service) { s.expiry = p }
}

// Option configures a Service at construction.
type Option func(*Service)

// WithBcryptCost overrides the bcrypt cost used when hashing passwords.
//
// THIS EXISTS FOR TESTS AND MUST NOT BE USED IN PRODUCTION WIRING. The cost is
// a security parameter: it is what makes an offline attack on a stolen password
// hash expensive, and lowering it weakens every password in the database.
//
// In a test suite it is pure latency and nothing else. The server integration
// tests build ~80 harnesses, each creating several users, and under -race a
// single hash at the default cost takes about a second: the suite spent 140 of
// its 152 seconds hashing passwords nobody asserts anything about.
//
// Costs below bcrypt.MinCost are raised to it, since bcrypt rejects them.
// cmd/server never calls this, and TestNewService_DefaultsToCost12 fails
// if the default ever changes.
func WithBcryptCost(cost int) Option {
	return func(s *Service) {
		if cost < bcrypt.MinCost {
			cost = bcrypt.MinCost
		}
		s.hashCost = cost
	}
}

// WithAuditStore makes ResetMFA and AdminSetPassword record who cleared a
// factor or reset a password. Omitted, both still work; they just leave no
// trail — see #306.
func WithAuditStore(store audit.Store) Option {
	return func(s *Service) {
		s.audit = store
	}
}

// WithLogger overrides where the service reports the best-effort failures it
// swallows (an audit write, a password rehash). Defaults to slog.Default();
// nil is treated the same as omitting the option.
func WithLogger(log *slog.Logger) Option {
	return func(s *Service) {
		if log != nil {
			s.log = log
		}
	}
}

// writeAuditEntry records e if an audit store was configured.
//
// A write failure here is logged and swallowed rather than returned: an
// audit entry does not gate anything the caller is doing (see audit.Store's
// own doc comment), and a factor reset or password reset that already
// applied must not be reported as failed, or retried, because a separate
// logging table had a bad moment. Domain code otherwise does not log; the
// best-effort exceptions (this and rehashIfBelowTarget) have no error to
// return, so they report through the injected *slog.Logger. The exception is
// recorded in docs/code-conventions.md, "Error handling".
func (s *Service) writeAuditEntry(ctx context.Context, e audit.Entry) {
	if s.audit == nil {
		return
	}
	e.ID = uuid.New()
	e.CreatedAt = time.Now()
	if err := s.audit.Create(ctx, e); err != nil {
		s.log.ErrorContext(ctx, "writing audit entry failed",
			"entity_type", e.EntityType, "entity_id", e.EntityID, "action", e.Action, "error", err)
	}
}

// CreateUserInput is the data needed to create a new user.
type CreateUserInput struct {
	Email       string
	DisplayName string
	Role        Role
	Password    string // plain text; hashed by Create; empty if federated-only
	SAMLSubject string // empty if local-only
	OIDCSubject string // empty if not OIDC
	// The provider each subject belongs to; required with one.
	SAMLProvider string
	OIDCProvider string
}

// Create validates and persists a new user, hashing the password if provided.
func (s *Service) Create(ctx context.Context, in CreateUserInput) (User, error) {
	u, err := s.newUser(in)
	if err != nil {
		return User{}, err
	}
	if err := s.store.Create(ctx, u); err != nil {
		if isUniqueViolation(err) {
			return User{}, ErrEmailTaken
		}
		return User{}, fmt.Errorf("creating user: %w", err)
	}
	return u, nil
}

// CreateByAdmin is Create for the administrator's "New user" form. An address
// held only by a deleted account is not a reason to refuse: deleting someone
// means they are gone, and the form has no way to bring the old row back, so
// the old row gives up its address (see releaseAudit) and keeps its id and
// everything that points at it. An address a live account holds is still
// ErrEmailTaken. actorID is the administrator, for the audit entry.
func (s *Service) CreateByAdmin(ctx context.Context, in CreateUserInput, actorID *uuid.UUID) (User, error) {
	u, err := s.newUser(in)
	if err != nil {
		return User{}, err
	}
	released, err := s.store.CreateReleasingDeleted(ctx, u, ReleaseAnyDeleted)
	if err != nil {
		if addressTaken(err) {
			return User{}, ErrEmailTaken
		}
		return User{}, fmt.Errorf("creating user: %w", err)
	}
	s.releaseAudit(ctx, released, u.ID, actorID)
	s.creationAudit(ctx, u, actorID, nil)
	return u, nil
}

// releaseAudit records that a deleted account gave up its address to a new
// one, on both rows. Ids only: neither address nor any subject is written.
// Best effort and detached, like every user audit entry (writeAuditEntry).
func (s *Service) releaseAudit(ctx context.Context, released []uuid.UUID, replacement uuid.UUID, actorID *uuid.UUID) {
	ctx = context.WithoutCancel(ctx)
	for _, id := range released {
		s.writeAuditEntry(ctx, audit.Entry{
			ActorID: actorID, EntityType: "user", EntityID: id, Action: "email_released",
			After: map[string]any{"replaced_by_user_id": replacement.String()},
		})
		s.writeAuditEntry(ctx, audit.Entry{
			ActorID: actorID, EntityType: "user", EntityID: replacement, Action: "replaced_deleted_user",
			After: map[string]any{"previous_user_id": id.String()},
		})
	}
}

// newUser validates in and builds the row, hashing the password if given.
func (s *Service) newUser(in CreateUserInput) (User, error) {
	u := User{
		ID:           uuid.New(),
		Email:        strings.TrimSpace(in.Email), // Validate normalises it
		DisplayName:  strings.TrimSpace(in.DisplayName),
		Role:         in.Role,
		SAMLSubject:  in.SAMLSubject,
		OIDCSubject:  in.OIDCSubject,
		SAMLProvider: in.SAMLProvider,
		OIDCProvider: in.OIDCProvider,
		// What the column's default gives the row, so the create answers
		// (setup, the New user form) say "device" and not "" (#709).
		Theme:     ThemeDevice,
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}
	if err := u.Validate(); err != nil {
		return User{}, err
	}
	if in.Password != "" {
		// The same minimum every other path applies. Admin create and
		// first-run setup accepted one character; a one-character password on
		// an administrator account created during setup is the worst case of
		// the four and was the least guarded.
		if err := ValidatePassword(in.Password); err != nil {
			return User{}, fmt.Errorf("%w: %w", ErrValidation, err)
		}
		hash, err := bcrypt.GenerateFromPassword([]byte(in.Password), s.hashCost)
		if err != nil {
			return User{}, fmt.Errorf("hashing password: %w", err)
		}
		u.PasswordHash = string(hash)
	}
	return u, nil
}

// PasswordProof is what the account holder proved before changing their own
// password: the stored hash the current password was checked against, and the
// security epoch and id of the session the change is made from. The change is
// written only while the account still has both, and that session is still live.
type PasswordProof struct {
	VerifiedHash string
	SessionEpoch int64
	// CallerSession is the id of the session the change is made from. The
	// change is refused unless that row still exists, is not restricted, and
	// is the account's, checked under the account's lock.
	CallerSession string
}

var (
	// ErrCurrentPasswordChanged: the account's password is no longer the one
	// the caller's current password was checked against (an administrator's
	// reset, say, landed while the change was in flight). Nothing changed.
	ErrCurrentPasswordChanged = errors.New("the password changed after it was checked")
	// ErrSessionStale: the session the change was made from is from before a
	// recovery of the account. Nothing changed.
	ErrSessionStale = errors.New("the session was ended by a change to the account")
)

// SetPassword hashes and stores a new password for the given user, the
// account holder's own change, and returns the account's new security epoch:
// every session ends with the change, and the one the caller is given must
// carry it.
//
// from is what the caller proved (see PasswordProof). disconnectApps is the
// person's "Also disconnect connected apps" box: true ends their MCP
// connections in the same statement as the new password, audited with it;
// false leaves them.
func (s *Service) SetPassword(ctx context.Context, userID uuid.UUID, plain string, from PasswordProof, disconnectApps bool) (int64, error) {
	// The fourth path, held to the same minimum as the other three. The
	// handler checks it too; this is the check that cannot be bypassed by a
	// future caller that forgets.
	if err := ValidatePassword(plain); err != nil {
		return 0, fmt.Errorf("%w: %w", ErrValidation, err)
	}
	u, err := s.store.GetByID(ctx, userID)
	if err != nil {
		return 0, err
	}
	if u.ServiceAccount {
		return 0, ErrServiceAccount
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(plain), s.hashCost)
	if err != nil {
		return 0, fmt.Errorf("hashing password: %w", err)
	}
	// Only the hash. This used to write every column back from the copy read
	// above, with a bcrypt hash in between — 45 to 66 milliseconds at the
	// production cost, and the account holder chooses the moment. So demoting
	// a compromised account while its owner was changing their password wrote
	// `admin` back over the demotion, and they signed in again with the new
	// password as an administrator. The same window undid an administrator's
	// MFA reset and reverted a corrected address.
	return s.store.SetPasswordHash(ctx, userID, string(hash), from, disconnectApps)
}

// HashPassword hashes a password at the service's cost, for a caller that has to
// hand the hash to a statement of its own. The password reset spends its link
// and writes the new hash in one statement (#451), so it cannot go through
// SetPassword. It applies no length rule: the caller does, before the link is
// touched.
func (s *Service) HashPassword(plain string) (string, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(plain), s.hashCost)
	if err != nil {
		return "", fmt.Errorf("hashing password: %w", err)
	}
	return string(hash), nil
}

// ErrLastAdmin is the refusal to remove the only administrator, or the only one
// who can sign in.
//
// Disabling, demoting or deleting a sole admin account all answered success,
// and the next request answered 401. Setup does not reopen — that is
// deliberate, and it is what makes this unrecoverable: the instance is left
// with no way in short of editing the database by hand.
var ErrLastAdmin = fmt.Errorf("%w: no other administrator can sign in, so this account cannot be disabled, demoted or deleted; first make sure another administrator has a password or a working single sign-on", ErrValidation)

// Disable, SoftDelete and SetRole each refuse to remove the last active
// administrator, and each decides that in the same statement that writes.
//
// The first version asked a separate question first — count the other
// administrators, then write if there were any — and that lost the race it
// was written for. Measured against a live database: two administrators
// demoting each other, twenty-eight rounds in thirty ended with none. It did
// not even need two people; one administrator sending "remove Bob" and
// "remove me" at the same moment did it in all thirty. The window is the gap
// between the two statements, and the only way to close it is not to have
// one.

// refusalFor turns a guarded write that did not apply into the reason it did
// not.
//
// The three ...UnlessLastAdmin statements report one bit: applied, or not.
// Not-applied has two causes — the guard refused because this is the last
// administrator, or there was no live row to act on at all — and reporting
// both as ErrLastAdmin told an administrator "this is the only
// administrator" (its text then) about an account that had been deleted, which is a lie
// about a different thing. It did that before these statements filtered
// their own target row, too: an id that matched nothing already came back
// that way.
//
// Read on the failure path only. The write has already been refused, so this
// is choosing a message rather than deciding an outcome, and a row deleted
// between the two simply gets the other true answer.
func (s *Service) refusalFor(ctx context.Context, id uuid.UUID) error {
	u, err := s.store.GetByIDAdmin(ctx, id)
	if err != nil {
		return err
	}
	if u.DeletedAt != nil {
		return ErrNotFound
	}
	// SoftDelete refuses a service user (it goes with its OAuth client), and
	// the refusal about administrators would be a lie about it.
	if u.ServiceAccount {
		return ErrServiceAccount
	}
	return ErrLastAdmin
}

// SetRole changes an account's role (a role it already holds is a no-op that
// ends nothing), and in the same statement deletes every
// key of the account that holds a scope the new role may not (all of them for a
// requester), so a demotion cannot leave a credential the person could no
// longer have been given. actorID is who asked, nil for no signed-in person; the
// store writes the api_keys_revoked audit entry in the same transaction.
func (s *Service) SetRole(ctx context.Context, id uuid.UUID, role Role, actorID *uuid.UUID) error {
	if !role.Valid() {
		return fmt.Errorf("%w: invalid role", ErrValidation)
	}
	// Never nil, whatever the ceiling returns: an empty array in the statement
	// means "no key survives", and a NULL one is not an array at all.
	keep := append([]string{}, s.ceiling(role)...)
	canSignIn, err := s.adminsWhoCanSignIn(ctx, id)
	if err != nil {
		return err
	}
	applied, _, err := s.store.SetRoleUnlessLastAdmin(ctx, id, string(role), keep, canSignIn, actorID)
	if err != nil {
		return err
	}
	if !applied {
		// The statement changes only a role that differs. No row for an account
		// that already holds this one (another request may have just set it) is
		// not a refusal: there is nothing to do, and nothing was ended.
		if u, err := s.store.GetByIDAdmin(ctx, id); err == nil && u.DeletedAt == nil && u.Role == role {
			return nil
		}
		return s.refusalFor(ctx, id)
	}
	return nil
}

// EmailIsTaken reports whether an address already belongs to an account here,
// deleted accounts included.
//
// The deleted ones are the point. GetByEmail hides them, which is right for
// logging in and wrong for "can this be registered": the unique constraint is
// on every row, so a deleted account still owns its address. Checking with
// the login lookup let a signup through, sent a verification email, and then
// failed at the end with a message about the token.
func (s *Service) EmailIsTaken(ctx context.Context, email string) (bool, error) {
	addr, err := ValidateEmail(email)
	if err != nil {
		return false, err
	}
	return s.store.EmailIsTaken(ctx, addr)
}

// UpdateProfile changes an account's address and name, and nothing else.
//
// Update writes the whole row from a struct the caller read earlier, so
// anything that changed in between is written back: a password set moments
// ago stops working, an MFA enrolment is undone, another administrator's role
// change is reverted. A rename should rename.
//
// An address the account already holds is not validated again: one stored
// before addresses had to be ASCII must still be renamable.
func (s *Service) UpdateProfile(ctx context.Context, id uuid.UUID, email, displayName string) error {
	addr := email
	if cur, err := s.store.GetByIDAdmin(ctx, id); err != nil || cur.Email != email {
		addr, err = ValidateEmail(email)
		if err != nil {
			return err
		}
	}
	name, err := ValidateDisplayName(displayName)
	if err != nil {
		return err
	}
	return s.store.UpdateProfile(ctx, id, addr, name)
}

// SetEmailPreferences changes the caller's own staff-email switches (#441).
func (s *Service) SetEmailPreferences(ctx context.Context, id uuid.UUID, p EmailPreferencesPatch) error {
	return s.store.SetEmailPreferences(ctx, id, p)
}

// SetTheme changes the caller's own appearance choice (#709). A value that is
// not one of the three never reaches the store.
func (s *Service) SetTheme(ctx context.Context, id uuid.UUID, t Theme) error {
	if !t.Valid() {
		return ErrInvalidTheme
	}
	return s.store.SetTheme(ctx, id, t)
}

// ValidateDisplayName is the display-name rule UpdateProfile applies, for a
// caller that has to know the answer before it writes anything else (#419).
// It returns the name as it would be stored.
func ValidateDisplayName(displayName string) (string, error) {
	name := strings.TrimSpace(displayName)
	if name == "" {
		return "", fmt.Errorf("%w: display name is required", ErrValidation)
	}
	if err := checkDisplayText(name); err != nil {
		return "", err
	}
	return name, nil
}

// ListStaffNames is the staff directory, the one answer behind GET /staff: staff
// and administrators (disabled ones too, flagged not Assignable, so a suspended
// colleague keeps their name) and anyone who currently holds a ticket (a former
// colleague now in the user role, flagged not Assignable). It names no other
// requester, and no service account.
func (s *Service) ListStaffNames(ctx context.Context) ([]AssignableStaff, error) {
	return s.store.ListAssignableStaff(ctx)
}

// GetByEmail returns the account holding an address.
//
// Exported for the signup flow, which needs to know whether an address is
// already taken BEFORE it sends a verification email — otherwise the person
// follows a link that cannot work and is told their token is invalid. The
// answer is never shown to whoever is signing up; see
// registration.ErrAlreadyRegistered.
func (s *Service) GetByEmail(ctx context.Context, email string) (User, error) {
	addr, err := ValidateEmail(email)
	if err != nil {
		return User{}, err
	}
	return s.store.GetByEmail(ctx, addr)
}

// VerifyPassword looks up a user by email and checks the plain-text password.
// It never refuses on the age of the hash: it is also how a signed-in person
// proves their current password while changing it, and changing it is the cure.
func (s *Service) VerifyPassword(ctx context.Context, email, plain string) (User, error) {
	u, err := s.verifyPassword(ctx, s.proofs, SignInClient{}, email, plain, false, false)
	if err != nil {
		return User{}, err
	}
	return u, nil
}

// VerifyPasswordForSignIn is VerifyPassword for the sign-in form, for the client
// from (see checkTurns). With
// samlEnabled, a non-administrator's correct password returns
// ErrLocalAuthNotAllowed, spending what a wrong password spends (S-19). After
// the grace period a correct password on a hash below the current cost returns
// ErrPasswordResetRequired instead of upgrading the hash (#453), unless the
// account is an administrator. The account is returned with every error it was
// found for (a wrong password, a disabled account, the two above), so the
// caller can name it without reading the row again; it is zero when no account
// holds the address.
func (s *Service) VerifyPasswordForSignIn(ctx context.Context, from SignInClient, email, plain string, samlEnabled bool) (User, error) {
	return s.verifyPassword(ctx, s.signIns, from, email, plain, true, samlEnabled)
}

func (s *Service) verifyPassword(ctx context.Context, turns *checkTurns, from SignInClient, email, plain string, enforceExpiry, samlEnabled bool) (User, error) {
	// Before the account is read, so neither the wait nor the refusal depends on
	// whether the address has one.
	done, err := turns.take(ctx, from)
	if err != nil {
		return User{}, err
	}
	defer done()
	email = strings.ToLower(strings.TrimSpace(email))
	if strings.ContainsRune(email, 0) {
		// Postgres refuses a NUL byte in text, so no account can have this
		// address. It is a miss like any other: the same work, and the same
		// answer, rather than a fault reading the account.
		s.compareAgainstDummyHash(plain)
		return User{}, ErrNotFound
	}
	u, err := s.store.GetByEmail(ctx, email)
	if err != nil {
		// Spend the same work on a miss as on a hit. Returning here without
		// hashing made a nonexistent address answer in microseconds while a
		// real one took the full bcrypt cost, which is a reliable account
		// enumeration oracle regardless of what the response body says.
		s.compareAgainstDummyHash(plain)
		return User{}, fmt.Errorf("looking up user: %w", err)
	}
	if !u.IsActive() {
		s.compareAgainstDummyHash(plain)
		return u, ErrUserDisabled
	}
	if err := s.compare([]byte(u.PasswordHash), []byte(plain)); err != nil {
		s.burnCostDifference(u.PasswordHash, plain)
		return u, ErrInvalidCredentials
	}
	if enforceExpiry && !IsLocalAuthAllowed(u, samlEnabled) {
		// The right password for an account that must use SAML. It is spent like
		// a wrong password on this hash, in place of the rehash or the reset
		// refusal below, so neither the answer nor its timing says the password
		// was right (S-19). VerifyPassword never applies this rule: a signed-in
		// person proving their password is not an anonymous sign-in.
		s.burnCostDifference(u.PasswordHash, plain)
		return u, ErrLocalAuthNotAllowed
	}
	if enforceExpiry && s.resetRequired(ctx, u) {
		// Only reached with the right password, so it tells nobody anything
		// they could not already do. It still spends what a wrong password on
		// this hash spends, in place of the rehash it replaces, so the
		// outcomes on an old hash cost the same (#475).
		s.burnCostDifference(u.PasswordHash, plain)
		return u, ErrPasswordResetRequired
	}
	// The hash the password was checked against, as the row now holds it: a
	// caller that writes only while the row still holds it (the own password
	// change) must not be refused because of the upgrade made here.
	u.PasswordHash = s.rehashIfBelowTarget(ctx, u, plain)
	return u, nil
}

// resetRequired reports whether u's hash is old enough to refuse.
//
// Every administrator is exempt (Erik's rule, after review found that exempting
// only the last one still locked out the others): administrators are the ones
// who can reset everyone else, and with email off there may be no reset link
// to follow. Rehash at sign-in still applies to them.
func (s *Service) resetRequired(ctx context.Context, u User) bool {
	if s.expiry == nil {
		return false
	}
	c, err := bcrypt.Cost([]byte(u.PasswordHash))
	if err != nil || c >= s.hashCost {
		return false
	}
	deadline, ok := s.expiry.PasswordRehashDeadline(ctx)
	if !ok || !time.Now().After(deadline) {
		return false
	}
	return u.Role != RoleAdmin
}

// burnCostDifference tops a failed comparison against a hash made at a lower
// cost up to the work a comparison at s.hashCost takes.
//
// Without it, while accounts are still on cost 10 and unknown addresses pay
// cost 12 (compareAgainstDummyHash), a wrong password for a real account
// answers about four times faster than one for an address with no account,
// which says which addresses have accounts. bcrypt work doubles per cost
// step, so the missing work is 2^d - 1 more comparisons of the same hash,
// where d is the cost difference. Comparing the stored hash again needs no
// dummy hash per stored cost, and is exact by construction.
//
// A hash bcrypt cannot read (an SSO-only account's empty hash, or a malformed
// one) is refused before any hashing. Without a comparison here, a wrong
// password for an SSO-only address answered in microseconds while an unknown
// address took a full one, which said which addresses sign in only through
// SSO (#476). Nothing was spent, so the whole comparison is owed.
func (s *Service) burnCostDifference(stored, plain string) {
	c, err := bcrypt.Cost([]byte(stored))
	if err != nil {
		// The result is discarded and must stay discarded: the dummy
		// password is a literal in a public repository, so honouring this
		// comparison would sign anyone in as an account that has no password.
		// This path only spends time; it never succeeds.
		s.compareAgainstDummyHash(plain)
		return
	}
	if c >= s.hashCost {
		return
	}
	for i := 1<<(s.hashCost-c) - 1; i > 0; i-- {
		_ = s.compare([]byte(stored), []byte(plain))
	}
}

// rehashIfBelowTarget upgrades a hash made at a lower cost, using the
// password the person has just proved they know (#453).
//
// Best effort, like writeAuditEntry: a failure is logged and the sign-in
// carries on, since the old hash still works and the next sign-in tries again.
// The write is detached from the request so a client that disconnects right
// after the password is accepted cannot leave the upgrade half done, and it is
// conditional on the old hash (RehashPassword) so a password changed during
// the hashing is not overwritten by an upgrade of the previous one.
func (s *Service) rehashIfBelowTarget(ctx context.Context, u User, plain string) string {
	c, err := bcrypt.Cost([]byte(u.PasswordHash))
	if err != nil || c >= s.hashCost {
		return u.PasswordHash
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(plain), s.hashCost)
	if err != nil {
		s.log.ErrorContext(ctx, "rehashing password failed", "user_id", u.ID, "error", err)
		return u.PasswordHash
	}
	// Not ended by the caller hanging up, and not without an end: this holds a
	// turn (checkTurns).
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), rehashWriteTimeout)
	defer cancel()
	stored, err := s.store.RehashPassword(ctx, u.ID, u.PasswordHash, string(hash))
	if err != nil {
		s.log.ErrorContext(ctx, "storing rehashed password failed", "user_id", u.ID, "error", err)
	}
	if !stored {
		return u.PasswordHash
	}
	return string(hash)
}

// ErrMFAAlreadyEnrolled is returned when a caller tries to re-enrol an account
// that already has MFA active, without having proved they still control the
// current authenticator.
//
// This is the guard on a full MFA bypass. Enrolment overwrites the stored TOTP
// secret and hands the new one back, while MFAEnabled stays true — so an
// attacker holding only the victim's PASSWORD could log in with an
// MFA-unverified session, re-enrol, and verify with a code of their own
// making. The enrolment route is deliberately outside RequireMFA so a user
// compelled to enrol can finish; that is correct, and this is where the
// difference between "has not enrolled yet" and "is already protected" has to
// be enforced.
var ErrMFAAlreadyEnrolled = errors.New("MFA is already enabled for this account")

// The two things a person can get wrong when confirming an enrolment (#421).
// Anything else ConfirmMFAEnrollmentChange returns is a fault, not a mistake.
// The message text is what the API has always sent in the 400.
var (
	// ErrMFANotStarted: no secret was staged, so there is nothing to confirm.
	ErrMFANotStarted = errors.New("MFA enrollment not started")
	// ErrMFAInvalidCode: the code does not match the staged secret.
	ErrMFAInvalidCode = errors.New("invalid TOTP code")
)

// ErrMFACodeUsed: the code is right but its time step is at or before the last
// one this account accepted (S-21), or the account's TOTP changed after it was
// read. It is answered as a wrong code and still spends an attempt.
var ErrMFACodeUsed = errors.New("this code has already been used")

// ErrMFANotEnabled: the account has no MFA, so there is no code to check. The
// HTTP boundary answers it as a wrong code, as it always has.
var ErrMFANotEnabled = errors.New("MFA is not enabled")

// ConfirmMFAEnrollmentChange validates a code against a secret the caller
// staged and, only on success, makes that secret the user's.
//
// The secret arrives from the caller's session rather than the user row,
// because writing an unconfirmed secret to the row destroys the authenticator
// the user is still using.
//
// allowReplace says whether this confirm may replace an existing TOTP — true
// only when the caller has proved the current factor, the same fact
// GenerateMFASecret's allowReenroll carries. Without it the write adopts the
// secret only if the account still has no TOTP at the moment of writing, and
// ErrMFAAlreadyEnrolled reports that someone else enrolled first (#338). It
// is the caller's to say, not read off the row: a confirm that reads the row
// after a concurrent one committed would otherwise see a TOTP, call itself a
// rotation and overwrite the winner.
//
// epoch is the security epoch of the session asking. The write is made only
// while the account still has it: ErrSessionStale, nothing written, when a
// recovery of the account landed while the request was in flight.
//
// callerSession is the asking session's id and ends the two boxes. The
// sessions the change ends or restricts are decided by the store, under the
// account's lock (see userstore.SetSessionMFA). The result says what it did.
func (s *Service) ConfirmMFAEnrollmentChange(ctx context.Context, userID uuid.UUID, pendingSecret, code string, allowReplace bool,
	epoch int64, callerSession string, ends FactorChangeEnds) (FactorChangeResult, error) {
	if pendingSecret == "" {
		return FactorChangeResult{}, ErrMFANotStarted
	}
	step, ok := matchTOTPStep(code, pendingSecret, s.now())
	if !ok {
		return FactorChangeResult{}, ErrMFAInvalidCode
	}
	if _, err := s.store.GetByID(ctx, userID); err != nil {
		return FactorChangeResult{}, err
	}
	// Only the secret and the flag: the same reason as SetPassword. This read
	// the row, validated a code, and wrote everything back.
	adopted, res, err := s.store.SetSessionMFA(ctx, userID, pendingSecret, step, epoch, allowReplace, callerSession, ends)
	if err != nil {
		return FactorChangeResult{}, err
	}
	if !adopted {
		return FactorChangeResult{}, ErrMFAAlreadyEnrolled
	}
	return res, nil
}

// GenerateMFASecret mints a secret and its otpauth URL WITHOUT persisting
// anything. The caller stages it until the user proves possession.
//
// allowReenroll must be true to re-enrol an account that already has MFA
// active, and the caller may only pass true once it has established that the
// request comes from someone who already satisfied the existing MFA challenge.
// It is a parameter rather than something derived here because internal/domain
// has no access to the request's session state.
//
// Rotating to a new authenticator while still holding the old one therefore
// stays self-service; an account whose authenticator is lost needs an
// administrator reset, which is the only safe answer — a user who cannot
// produce a current code is indistinguishable from an attacker who never had
// one.
func (s *Service) GenerateMFASecret(ctx context.Context, userID uuid.UUID, issuer string, allowReenroll bool) (secret, qrURL string, err error) {
	u, err := s.store.GetByID(ctx, userID)
	if err != nil {
		return "", "", err
	}
	if u.ServiceAccount {
		return "", "", ErrServiceAccount
	}
	if u.MFAEnabled && !allowReenroll {
		return "", "", ErrMFAAlreadyEnrolled
	}
	key, err := totp.Generate(totp.GenerateOpts{Issuer: issuer, AccountName: u.Email})
	if err != nil {
		return "", "", fmt.Errorf("generating TOTP key: %w", err)
	}
	return key.Secret(), key.URL(), nil
}

// VerifyMFACodeSecret checks a sign-in or step-up TOTP code and returns the
// secret the code was checked against, so the caller can record which factor
// the code proved.
//
// A code is accepted once (S-21): the step it matched is recorded with the
// attempt count cleared, in one statement, by AcceptTOTPStep. A code whose
// step is at or before the last accepted one gets ErrMFACodeUsed. Callers must
// not call ClearMFAFailures after this: it has done that already.
func (s *Service) VerifyMFACodeSecret(ctx context.Context, userID uuid.UUID, code string) (string, error) {
	u, err := s.store.GetByID(ctx, userID)
	if err != nil {
		return "", err
	}
	if !u.MFAEnabled {
		return "", ErrMFANotEnabled
	}
	// An empty secret means there is nothing to check against: an unreadable
	// sealed value reads as unset. A code computed from the empty key is one
	// anyone can compute, so it is refused as a wrong code.
	if u.MFASecret == "" {
		return "", ErrMFAInvalidCode
	}
	step, ok := matchTOTPStep(code, u.MFASecret, s.now())
	if !ok {
		return "", ErrMFAInvalidCode
	}
	accepted, err := s.store.AcceptTOTPStep(ctx, userID, u.MFASecret, step)
	if err != nil {
		return "", fmt.Errorf("accepting TOTP code: %w", err)
	}
	if !accepted {
		return "", ErrMFACodeUsed
	}
	return u.MFASecret, nil
}

// Federated-login refusals. They are sentinels so that the HTTP boundary can
// map them to status codes instead of reporting an internal error.
var (
	// ErrDomainNotAllowed is returned when an email's domain is not in the allowlist.
	ErrDomainNotAllowed = errors.New("email domain not allowed")

	// ErrUserDisabled is returned when the matched account may not authenticate.
	ErrUserDisabled = errors.New("user account is disabled")

	// ErrRoleChanged is returned by the API key insert when the owner's role is
	// no longer the one the key's scopes were checked against: a role change
	// landed between the check and the insert. It is also what a refused insert
	// is told when nothing it can see explains the refusal any more (the owner
	// was disabled for the insert and enabled again before the owner was read
	// back): the account changed under the request. The caller asks again and is
	// judged against the account as it is now.
	ErrRoleChanged = errors.New("the account changed while the key was being created")

	// ErrAccountLinkRefused is returned when an external identity asks to adopt
	// an existing local account that must not be handed over.
	ErrAccountLinkRefused = errors.New("refusing to link external identity to an existing account")

	// ErrSubjectRequired is returned when an external identity arrives without a
	// stable subject claim, which is malformed: the subject is the only
	// immutable key a federated account can be bound to.
	ErrSubjectRequired = errors.New("a federated subject is required")

	// ErrEmailRequired is returned when a federated identity carries no usable
	// email address, so no account can be provisioned for it.
	ErrEmailRequired = errors.New("a usable email address is required")
)

// IsEmailDomainAllowed returns true when the email domain matches one of the
// allowed domains, or when the allowed list is empty (unrestricted).
//
// The domain is the one of the address as it will be stored, which is
// ValidateEmail's answer: "<a@x.com>" is judged by x.com, not by "x.com>". An
// address ValidateEmail will not store (a display name, a second address, a
// quoted local part that needs its quotes) keeps the judgement it always had,
// the text after the first at sign, because OIDC runs this on every login and
// an existing account must not be locked out over its IdP's spelling (#389).
// A new account with such an address is refused when it is created.
//
// Only ever a gate: nothing here can admit an address whose domain is not on
// the list.
func IsEmailDomainAllowed(email string, allowed []string) bool {
	if len(allowed) == 0 {
		return true
	}
	domain, ok := emailDomain(email)
	if !ok {
		return false
	}
	for _, d := range allowed {
		if strings.ToLower(strings.TrimSpace(d)) == domain {
			return true
		}
	}
	return false
}

// emailDomain is the lower-cased domain of email, and false when there is none.
func emailDomain(email string) (string, bool) {
	if addr, err := ValidateEmail(email); err == nil {
		email = addr
	}
	parts := strings.SplitN(asciiLower(strings.TrimSpace(email)), "@", 2)
	if len(parts) != 2 || parts[1] == "" {
		return "", false
	}
	return ASCIIDomain(parts[1]), true
}

// ASCIIDomain is the form a domain is compared in: the xn-- form of an
// internationalised one, which is how the allowed-domains list holds it (#620).
// Without it an existing account at bücher.de could never match, so OIDC refused
// it on every sign-in.
//
// A domain that does not convert, or whose conversion is plain ASCII, is returned
// as it was and so still fails closed. The second case is UTS-46 mapping, such as
// fullwidth letters, folding a different spelling onto an ASCII domain: that
// was refused before and stays refused, so this only ever widens matching for
// real xn-- domains.
func ASCIIDomain(domain string) string {
	ascii := true
	for i := 0; i < len(domain); i++ {
		if domain[i] >= 0x80 {
			ascii = false
			break
		}
	}
	if ascii {
		return domain
	}
	converted, err := idna.Lookup.ToASCII(domain)
	if err != nil || !strings.Contains(converted, "xn--") {
		return domain
	}
	return converted
}

// GetBySAMLSubject returns the live account bound to a SAML NameID, or
// ErrNotFound. Like GetByOIDCSubject it reads nothing else, so a caller can ask
// who a sign-in would be before UpsertSAMLUser provisions or updates anything.
func (s *Service) GetBySAMLSubject(ctx context.Context, provider, subject string) (User, error) {
	return s.store.GetBySAMLSubject(ctx, provider, strings.TrimSpace(subject))
}

// GetByOIDCSubject returns the live account bound to an OIDC subject, or
// ErrNotFound. It reads and writes nothing else, so a caller can ask who a
// sign-in would be before UpsertOIDCUser provisions or adopts anything.
func (s *Service) GetByOIDCSubject(ctx context.Context, provider, subject string) (User, error) {
	return s.store.GetByOIDCSubject(ctx, provider, strings.TrimSpace(subject))
}

// UpsertOIDCUser creates or updates a user record from an OIDC identity.
//
// The issuer (provider) and the "sub" claim together are the primary key: a sub is
// immutable, and unique only within its provider. An account linked at another
// provider is refused until an administrator clears that link (linkRefusal).
// Email is only a secondary lookup key, used to link an account that
// already exists locally the first time its owner logs in through the IdP, and
// only when that account may be linked (see linkRefusal, the rule SAML asks too).
// An address a deleted OIDC-created account holds is a new person's
// (recreatesAfterDelete, also SAML's rule): the old row's address and subject
// are retired and a fresh account is created.
//
// Callers must pass an empty email when the IdP has not verified it: an
// unverified address is not evidence of who owns it. An empty email is never
// used to look anything up, and never overwrites a stored address.
//
// allowedDomains is asked of a known subject on every sign-in, judged against
// the address the account will hold: what the provider now sends, or, when it
// vouches for none, the one stored (as UpsertSAMLUser does). The callback judges
// the address it was sent before this runs, which is what covers a subject that
// is new.
func (s *Service) UpsertOIDCUser(
	ctx context.Context,
	provider string,
	oidcSubject string,
	email string,
	displayName string,
	allowedDomains []string,
) (User, error) {
	oidcSubject = strings.TrimSpace(oidcSubject)
	email = strings.TrimSpace(email) // ValidateEmail normalises it
	displayName = strings.TrimSpace(displayName)

	// An identity with no subject cannot be bound to an account. The subject
	// lookup would miss (the query ignores empty subjects), so without this
	// guard every such login would re-run the email path and store a user whose
	// OIDCSubject is empty, leaving the "already bound to another subject"
	// check permanently disarmed for that account.
	if oidcSubject == "" {
		return User{}, ErrSubjectRequired
	}
	// Still changing underneath after three passes: the address is not ours to
	// take, which is what the person is told (as for SAML). This is also what a
	// subject the index already holds on a deleted row comes to.
	return retryLostRace(ErrEmailTaken, func() (User, error) {
		return s.upsertOIDCOnce(ctx, provider, oidcSubject, email, displayName, allowedDomains)
	})
}

func (s *Service) upsertOIDCOnce(ctx context.Context, provider, oidcSubject, email, displayName string, allowedDomains []string) (User, error) {
	u, err := s.store.GetByOIDCSubject(ctx, provider, oidcSubject)
	switch {
	case err == nil:
		// Known identity: the profile is synced from the claims we were given.
		return s.syncKnownIdentity(ctx, u, email, displayName, allowedDomains)
	case !errors.Is(err, ErrNotFound):
		// A store failure is not a missing row: falling through here would
		// create a second account for an identity that already has one.
		return User{}, fmt.Errorf("looking up user by OIDC subject: %w", err)
	}

	if email == "" {
		// No subject match and no address to provision from.
		return User{}, ErrEmailRequired
	}
	// Looked up by the parsed address, the form every account is stored in. The
	// raw claim missed the account when the provider wrapped it in brackets or
	// needless quotes (<a@x>, "a"@x), and the login then created a second
	// account or failed email_taken (#401). An address that does not parse is the
	// same refusal Create would give.
	addr, err := ValidateEmail(email)
	if err != nil {
		return User{}, err
	}
	// Whoever holds the address, ignoring case and whatever state the row is in:
	// a legacy row from before addresses were lower-cased is the same person, and
	// a deleted account keeps its address. The lookup SAML uses.
	holder, err := s.store.GetByEmailAnyState(ctx, addr)
	switch {
	case err == nil && recreatesAfterDelete(holder, idpOIDC):
		// A deleted account OIDC created: it is gone, and this is a new person.
		// Create below retires the old row's address and subject (the rule SAML
		// asks too).
	case err == nil:
		if holder.OIDCProvider == provider && holder.OIDCSubject == oidcSubject && holder.DeletedAt == nil {
			// The subject lookup above missed and the account has it now: this
			// person's other request linked it in between. Decide again; the
			// next pass finds it by its subject. A deleted row that holds it is
			// not that (the lookup hides deleted rows, and nothing will change),
			// so it goes to linkRefusal: the address is taken.
			return User{}, errLostRace
		}
		if err := linkRefusal(holder, idpOIDC, oidcSubject); err != nil {
			return User{}, err
		}
		// The subject and, if the provider sent one, the name. Nothing else.
		//
		// This used to write the whole row from the read above, so an
		// administrator's password reset, disable or promotion landing between the
		// two was written back. The rule was read from that same stale copy, so an
		// account promoted in the window was adopted as an administrator, which is
		// the one account type adoption never takes. The statement asks it again at
		// the write, with the address too; linkRefusal stays because it is what
		// says which rule refused.
		//
		// A deleted account that holds the subject (the same person, deleted and
		// back with an address a live local account holds) is retired in the same
		// write, as the create path retires it, and audited the same way below.
		applied, released, err := s.store.AdoptOIDCSubject(ctx, holder.ID, holder.Email, provider, oidcSubject, displayName)
		if err != nil {
			return User{}, fmt.Errorf("linking OIDC subject to user: %w", err)
		}
		if !applied {
			return User{}, errLostRace
		}
		holder.OIDCProvider, holder.OIDCSubject = provider, oidcSubject
		if displayName != "" {
			holder.DisplayName = displayName
		}
		holder.UpdatedAt = time.Now()
		s.writeLinkAudit(ctx, idpOIDC, holder, false)
		s.releaseAudit(ctx, released, holder.ID, &holder.ID)
		return holder, nil
	case !errors.Is(err, ErrNotFound):
		return User{}, fmt.Errorf("looking up user by email: %w", err)
	}
	// The domain list was asked of this address by the callback, which is what
	// covers a subject that is new (see above); a deleted account's address is
	// retired in the same transaction that creates the new one.
	u, err = s.newUser(CreateUserInput{
		Email:        addr,
		DisplayName:  displayName,
		Role:         RoleUser,
		OIDCSubject:  oidcSubject,
		OIDCProvider: provider,
	})
	if err != nil {
		return User{}, err
	}
	released, err := s.store.CreateReleasingDeleted(ctx, u, idpOIDC.releaseScope())
	if err != nil {
		if addressTaken(err) {
			// Someone took the address between the lookup and the insert; most
			// often the same person's other request.
			return User{}, errLostRace
		}
		return User{}, fmt.Errorf("creating user: %w", err)
	}
	s.releaseAudit(ctx, released, u.ID, &u.ID)
	return u, nil
}

// UpsertSAMLUser finds or provisions the account for a SAML assertion. The
// order, and why, is DESIGN.md's "First sign-in provisioning and account
// matching": by subject; else by address among accounts SAML created (live:
// relink the subject; deleted: retire the old row's address and create anew);
// a live local account that may be linked is linked (step 5, linkRefusal); else
// create; any other holder of the address is refused.
//
// provider is the entity ID of the identity provider that signed the assertion; a
// subject is looked up only among the links made with it.
//
// allowedDomains is asked on every sign-in, as the OIDC callback asks it.
func (s *Service) UpsertSAMLUser(ctx context.Context, provider, samlSubject, email, displayName string, allowedDomains []string) (User, error) {
	// Still changing underneath after three passes: the address is not ours to
	// take, which is what the person is told.
	return retryLostRace(ErrEmailTaken, func() (User, error) {
		return s.upsertSAMLOnce(ctx, provider, samlSubject, email, displayName, allowedDomains)
	})
}

// linkLocalAccount binds samlSubject to the live local account that holds the
// assertion's address (DESIGN: SAML, step 5), if linkRefusal allows it: not an
// administrator (they keep password and OIDC sign-in under Require SAML), not an
// account that federates through OIDC, and so on. The domain allowlist applies,
// as it does to a new account. Credentials, sessions and the role are untouched.
func (s *Service) linkLocalAccount(ctx context.Context, holder User, provider, samlSubject, displayName string, allowedDomains []string) (User, error) {
	if err := linkRefusal(holder, idpSAML, samlSubject); err != nil {
		return User{}, err
	}
	if !AdmitsDomain(holder, holder.Email, allowedDomains) {
		return User{}, ErrDomainNotAllowed
	}
	linked, ok, err := s.store.LinkSAMLSubject(ctx, holder.ID, holder.Email, provider, samlSubject, displayName)
	if err != nil {
		return User{}, err
	}
	if !ok {
		return User{}, errLostRace
	}
	s.writeLinkAudit(ctx, idpSAML, linked, false)
	return linked, nil
}

func (s *Service) upsertSAMLOnce(ctx context.Context, provider, samlSubject, email, displayName string, allowedDomains []string) (User, error) {
	samlSubject = strings.TrimSpace(samlSubject)
	email = strings.TrimSpace(email) // ValidateEmail normalises it
	displayName = strings.TrimSpace(displayName)

	// An assertion with no NameID cannot be bound to an account. The subject
	// lookup would miss, because the unique index on saml_subject is partial and
	// ignores the empty sentinel every local account carries, so without this
	// guard each such login falls to the create path and mints another
	// empty-subject account.
	if samlSubject == "" {
		return User{}, ErrSubjectRequired
	}

	u, err := s.store.GetBySAMLSubject(ctx, provider, samlSubject)
	switch {
	case err == nil:
		// Known identity: the profile is synced from the attributes we were given.
		return s.syncKnownIdentity(ctx, u, email, displayName, allowedDomains)
	case !errors.Is(err, ErrNotFound):
		// A store failure is not a missing row: falling through here would
		// create a second account for an identity that already has one.
		return User{}, fmt.Errorf("looking up user by SAML subject: %w", err)
	}

	// No account has this subject. Who holds the address decides what happens.
	// An address that does not parse (the NameID stands in for a missing email
	// attribute) holds nothing; the create below refuses it.
	if addr, addrErr := ValidateEmail(email); addrErr == nil {
		holder, err := s.store.GetByEmailAnyState(ctx, addr)
		switch {
		case err == nil:
			switch {
			case recreatesAfterDelete(holder, idpSAML):
				// A deleted account SAML created: it is gone. Fall through to
				// create the new one, which retires the old row's address (the
				// rule OIDC asks too).
			case holder.SAMLSubject == "":
				// A local account: linkRefusal says whether its owner's first SAML
				// sign-in may take it (step 5). A service account and a deleted
				// local account are refused there, and keep their address.
				return s.linkLocalAccount(ctx, holder, provider, samlSubject, displayName, allowedDomains)
			case holder.DeletedAt == nil:
				// The same person under a NameID the account does not know: an IdP
				// that sends a different one each time, or an account made before
				// persistent was requested.
				if holder.Disabled {
					return User{}, ErrUserDisabled
				}
				if !AdmitsDomain(holder, addr, allowedDomains) {
					return User{}, ErrDomainNotAllowed
				}
				if holder.SAMLProvider != provider {
					// Not a new NameID: another provider. An administrator clears
					// the old link first.
					return User{}, fmt.Errorf("%w: the account is linked at another identity provider", ErrAccountLinkRefused)
				}
				if relinkNeedsLocalProof(holder) {
					// Nothing is written and nobody is signed in: the server parks
					// the new NameID and the administrator confirms it with their
					// password (ConfirmSAMLRelink). Only the prompt is audited.
					s.writeRelinkPromptAudit(ctx, holder)
					return holder, ErrSAMLRelinkNeedsProof
				}
				relinked, ok, err := s.store.RelinkSAMLSubject(ctx, holder.ID, provider, samlSubject, displayName)
				if err != nil {
					return User{}, err
				}
				if !ok {
					return User{}, errLostRace
				}
				s.writeLinkAudit(ctx, idpSAML, relinked, true)
				return relinked, nil
			default:
				// A deleted service account: not a person, and keeps its address.
				return User{}, ErrEmailTaken
			}
		case !errors.Is(err, ErrNotFound):
			return User{}, fmt.Errorf("looking up user by email: %w", err)
		}
	}

	// New user. The address is validated first: an IdP that sends no address
	// attribute leaves the NameID standing in for it, and "that is not an
	// address" must not be reported as "your domain is not allowed". Then the
	// domain restriction, before creating.
	u, err = s.newUser(CreateUserInput{
		Email:        email,
		DisplayName:  displayName,
		Role:         RoleUser,
		SAMLSubject:  samlSubject,
		SAMLProvider: provider,
	})
	if err != nil {
		return User{}, err
	}
	if !AdmitsDomain(u, u.Email, allowedDomains) {
		return User{}, ErrDomainNotAllowed
	}
	released, err := s.store.CreateReleasingDeleted(ctx, u, idpSAML.releaseScope())
	if err != nil {
		if addressTaken(err) {
			// Someone took the address between the lookup and the insert;
			// most often the same person's other request.
			return User{}, errLostRace
		}
		return User{}, fmt.Errorf("creating user: %w", err)
	}
	s.releaseAudit(ctx, released, u.ID, &u.ID)
	return u, nil
}

// AccountsOnOldPasswordHash is how many accounts are still on a password hash
// made below ProductionBcryptCost and would have to reset it once the grace
// period ends (#453). Administrators are exempt and not counted.
func (s *Service) AccountsOnOldPasswordHash(ctx context.Context) (int, error) {
	n, err := s.store.CountBelowCost(ctx, s.hashCost)
	if err != nil {
		return 0, fmt.Errorf("counting old password hashes: %w", err)
	}
	return n, nil
}

// FactorHoldersByRole is how many accounts hold an authenticator app or a
// passkey, by role (see Store.FactorHoldersByRole).
func (s *Service) FactorHoldersByRole(ctx context.Context) (map[Role]int, error) {
	m, err := s.store.FactorHoldersByRole(ctx)
	if err != nil {
		return nil, fmt.Errorf("counting factor holders: %w", err)
	}
	return m, nil
}

// HasUsers returns true when at least one user record exists, in the sense
// that decides whether first-run setup is still open.
//
// Every row, not every usable account. Counting only live accounts made the
// setup route reopen the moment the last one was disabled or soft-deleted —
// and an administrator can do that to their own, sole, admin account, because
// nothing stops them. The route then answered {"needed": true} to anyone on
// the internet, and a POST handed them an administrator over the existing
// data: every ticket, every customer, every attachment. Proven against the
// real server.
//
// Nothing hard-deletes a user, so a row count is a durable record that this
// instance was set up once.
func (s *Service) HasUsers(ctx context.Context) (bool, error) {
	n, err := s.store.CountAll(ctx)
	if err != nil {
		return false, fmt.Errorf("counting users: %w", err)
	}
	return n > 0, nil
}

// GetByID returns the user with the given ID.
func (s *Service) GetByID(ctx context.Context, id uuid.UUID) (User, error) {
	return s.store.GetByID(ctx, id)
}

// GetByIDs returns the live accounts among ids in one query; ids with no live
// account are absent from the result.
func (s *Service) GetByIDs(ctx context.Context, ids []uuid.UUID) ([]User, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	return s.store.GetByIDs(ctx, ids)
}

// List returns a paginated list of users.
func (s *Service) List(ctx context.Context, limit, offset int) ([]User, error) {
	return s.store.List(ctx, limit, offset)
}

// SoftDelete marks a user as deleted without removing their data, and deletes
// their API keys in the same statement. actorID is who asked, nil for no
// signed-in person.
func (s *Service) SoftDelete(ctx context.Context, id uuid.UUID, actorID *uuid.UUID) error {
	canSignIn, err := s.adminsWhoCanSignIn(ctx, id)
	if err != nil {
		return err
	}
	applied, _, err := s.store.SoftDeleteUnlessLastAdmin(ctx, id, canSignIn, actorID)
	if err != nil {
		return err
	}
	if !applied {
		return s.refusalFor(ctx, id)
	}
	return nil
}

// GetByIDAdmin returns the user with the given ID, including disabled users.
func (s *Service) GetByIDAdmin(ctx context.Context, id uuid.UUID) (User, error) {
	return s.store.GetByIDAdmin(ctx, id)
}

// SearchAdmin returns one page of users, disabled ones included, filtered by
// role ("" = any) and a case-insensitive substring of email or display name,
// plus the total number that match. serviceAccount and disabled nil mean both.
// The caller validates role.
func (s *Service) SearchAdmin(ctx context.Context, role, q string, serviceAccount, disabled *bool, limit, offset int) ([]User, int64, error) {
	return s.store.SearchAdmin(ctx, role, q, serviceAccount, disabled, limit, offset)
}

// LookupRequesters returns up to ten accounts a ticket can be filed for whose
// name or address contains q (case-insensitive), by display name. Disabled,
// deleted and service accounts are not found. The caller sets any minimum on q.
func (s *Service) LookupRequesters(ctx context.Context, q string) ([]User, error) {
	return s.store.LookupRequesters(ctx, q)
}

// LookupRequesterByID returns one account by id under LookupRequesters' rules:
// ErrNotFound for an unknown id and for a disabled, deleted or service account
// alike, so the answer does not say which ids are real.
func (s *Service) LookupRequesterByID(ctx context.Context, id uuid.UUID) (User, error) {
	return s.store.LookupRequesterByID(ctx, id)
}

// LookupRequesterByEmail is LookupRequesterByID for a typed address: the
// account a ticket filed for that address belongs to, ErrNotFound when the
// address has none and when its account is deleted, disabled or a service
// account, so a caller cannot tell which of those it was. A ticket filed on
// behalf of such an address is filed as a guest's (H3.12).
func (s *Service) LookupRequesterByEmail(ctx context.Context, email string) (User, error) {
	return s.store.LookupRequesterByEmail(ctx, email)
}

// ListActiveAdmins returns every administrator who is neither disabled nor
// soft-deleted. See StrandedAdmins.
func (s *Service) ListActiveAdmins(ctx context.Context) ([]User, error) {
	return s.store.ListActiveAdmins(ctx)
}

// Disable marks a user account as disabled without deleting it, unless it is
// the last active administrator, and deletes its API keys in the same
// statement: Enable restores the account, never the keys. See the comment above
// refusalFor for why the guard is in the statement rather than in front of it.
// actorID is who asked, nil for no signed-in person.
func (s *Service) Disable(ctx context.Context, id uuid.UUID, actorID *uuid.UUID) error {
	canSignIn, err := s.adminsWhoCanSignIn(ctx, id)
	if err != nil {
		return err
	}
	applied, _, err := s.store.DisableUnlessLastAdmin(ctx, id, canSignIn, actorID)
	if err != nil {
		return err
	}
	if !applied {
		return s.refusalFor(ctx, id)
	}
	return nil
}

// Enable re-activates a disabled user account.
func (s *Service) Enable(ctx context.Context, id uuid.UUID) error {
	return s.store.Enable(ctx, id)
}

// ResetMFA clears every second factor the user holds, the authenticator and
// every passkey, ends their sessions, and records who did it. Passkeys too:
// clearing only the TOTP columns left a passkey-only account locked out by the
// key the administrator was asked to reset (#307). actorID is nil for a reset with no signed-in actor — the
// reset-factors CLI, which writes its own, differently-shaped entry instead
// of calling this, because "nobody was signed in" and "an administrator did
// it through the web" are different facts worth telling apart; see #306.
func (s *Service) ResetMFA(ctx context.Context, id uuid.UUID, actorID *uuid.UUID) error {
	// Detached from the caller: the caller disconnecting right after the
	// clear commits must not decide whether it leaves a trace. #306's own
	// framing names this exact actor — "the exact action an attacker...
	// would want unrecorded" — and without this, they could get it by simply
	// hanging up: pgx reports context canceled even after an autocommit
	// UPDATE has already landed, which both skips writeAuditEntry below and,
	// separately, answers the caller 500 for a reset that already happened.
	// Same shape as handler_passkeys.go's detached Touch call.
	ctx = context.WithoutCancel(ctx)
	if err := s.refuseServiceAccount(ctx, id); err != nil {
		return err
	}
	passkeys, err := s.store.ClearFactors(ctx, id, actorID, ConnReasonMFAReset)
	if err != nil {
		return err
	}
	s.writeAuditEntry(ctx, audit.Entry{
		ActorID:    actorID,
		EntityType: "user",
		EntityID:   id,
		Action:     "mfa_reset",
		After: map[string]any{
			"totp_cleared":     true,
			"passkeys_removed": passkeys,
			"sessions_revoked": true,
		},
	})
	return nil
}

// AdminRemovePasskey removes one of another user's passkeys, ends all of that
// user's sessions and, as a recovery, their MCP connections (in the same
// statement, audited in the same transaction), and records who did it (#615). It returns
// webauthn.ErrNotFound for a credential that is not the user's.
//
// Not transactional with its audit entry, on purpose and for the reasons
// ResetMFA gives: whoever can remove a key already holds the capability, so
// the entry is visibility and not a control. Detached from the caller for the
// same reason as ResetMFA too, so hanging up after the removal commits cannot
// suppress the entry or turn a done removal into a reported failure. The key's
// label is never written, only its id.
//
// The caller refuses an administrator's own account before getting here. That
// is the route's rule (D2), not this method's.
func (s *Service) AdminRemovePasskey(ctx context.Context, userID, passkeyID uuid.UUID, actorID *uuid.UUID) error {
	ctx = context.WithoutCancel(ctx)
	if err := s.store.RemovePasskey(ctx, userID, passkeyID, actorID); err != nil {
		return err
	}
	s.writeAuditEntry(ctx, audit.Entry{
		ActorID:    actorID,
		EntityType: "user",
		EntityID:   userID,
		Action:     "passkey_removed_by_admin",
		After: map[string]any{
			"passkey_id":       passkeyID.String(),
			"sessions_revoked": true,
		},
	})
	return nil
}

// RemoveOwnPasskey removes one of the caller's own passkeys, deciding under the
// account's lock which sessions and connections go with it (see
// userstore.RemoveOwnPasskey for the rules and the refusals). callerSession and
// epoch are the asking session's. The audit entry is written by the store, in
// the same transaction. It returns webauthn.ErrNotFound for a credential that is
// not theirs, ErrSessionStale for a session that has ended, and
// ErrLastPasskeyRequired for a refused removal.
func (s *Service) RemoveOwnPasskey(ctx context.Context, userID, passkeyID uuid.UUID, callerSession string, epoch int64,
	roleRequiresMFA, roleRequiresPasskey bool, ends FactorChangeEnds) (FactorChangeResult, error) {
	ctx = context.WithoutCancel(ctx)
	return s.store.RemoveOwnPasskey(ctx, userID, passkeyID, callerSession, epoch, roleRequiresMFA, roleRequiresPasskey, ends)
}

// EndRestrictedSessions ends every session of the account that is restricted
// now, the caller's included when it is (userstore.EndRestrictedSessions for the
// rules). apps disconnects the connections in the same transaction.
// ErrNoSecondFactor when the account holds no factor;
// ErrAppsBoxNeedsVerifiedCaller, nothing ended, when apps is set and the caller
// is itself restricted.
func (s *Service) EndRestrictedSessions(ctx context.Context, userID uuid.UUID, callerSession string, apps bool) (EndUnverifiedResult, error) {
	ctx = context.WithoutCancel(ctx)
	return s.store.EndRestrictedSessions(ctx, userID, callerSession, apps)
}

// RecordPasskeyCloneSuspected writes the audit entry for a passkey sign-in
// that was refused because the key's signature counter did not advance (#616b).
//
// No actor: nobody has proved who is at the other end. The account is named
// as the entity, and the key by its id, never its label. Best effort and
// detached, for the reasons writeAuditEntry and ResetMFA give: the refusal has
// already happened, and the person at the other end must not be able to
// suppress the entry by hanging up.
func (s *Service) RecordPasskeyCloneSuspected(ctx context.Context, userID, passkeyID uuid.UUID) {
	s.writeAuditEntry(context.WithoutCancel(ctx), audit.Entry{
		EntityType: "user",
		EntityID:   userID,
		Action:     "passkey_clone_suspected",
		After:      map[string]any{"passkey_id": passkeyID.String()},
	})
}

// refuseServiceAccount answers ErrServiceAccount when id is a service account,
// before an administrator's reset does any work for it. The database would
// refuse the password write anyway (users_service_account_inert); this is so
// the caller gets a reason, and a reset of nothing is not recorded as done.
//
// A failed lookup is not this check's to report: the write that follows reports
// a missing row or an outage in its own words, and a lookup that fails here
// would have failed there.
func (s *Service) refuseServiceAccount(ctx context.Context, id uuid.UUID) error {
	if u, err := s.store.GetByIDAdmin(ctx, id); err == nil && u.ServiceAccount {
		return ErrServiceAccount
	}
	return nil
}

// AdminSetPassword is AdminResetPassword that leaves the account's API keys.
func (s *Service) AdminSetPassword(ctx context.Context, id uuid.UUID, plain string, actorID *uuid.UUID) error {
	return s.AdminResetPassword(ctx, id, plain, actorID, false)
}

// AdminResetPassword hashes and stores a new password without requiring the
// old one, and records who did it. See ResetMFA on actorID. revokeKeys also
// revokes every API key the account owns, in the same transaction as the
// password (see Store.AdminSetPassword).
func (s *Service) AdminResetPassword(ctx context.Context, id uuid.UUID, plain string, actorID *uuid.UUID, revokeKeys bool) error {
	// See ResetMFA: detached so a disconnect after the store write commits
	// can't suppress the audit entry or turn a completed reset into a false
	// 500. Validation and hashing below don't touch I/O, so detaching this
	// early costs nothing.
	ctx = context.WithoutCancel(ctx)
	if err := s.refuseServiceAccount(ctx, id); err != nil {
		return err
	}
	if err := CheckNewPassword(plain); err != nil {
		return err
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(plain), s.hashCost)
	if err != nil {
		return fmt.Errorf("hashing password: %w", err)
	}
	if err := s.store.AdminSetPassword(ctx, id, string(hash), actorID, revokeKeys); err != nil {
		return err
	}
	s.writeAuditEntry(ctx, audit.Entry{
		ActorID:    actorID,
		EntityType: "user",
		EntityID:   id,
		Action:     "password_reset_by_admin",
	})
	return nil
}

// MFA attempt policy.
//
// Deliberately not configurable: an operator raising the ceiling would be
// weakening a control without knowing it, and no legitimate workflow needs
// more than a handful of code entries. NIST SP 800-63B caps consecutive failed
// attempts per account; RFC 4226 section 7.3 requires throttling for exactly
// this reason, since a six-digit code is guessable at roughly 3e-6 per attempt
// and pquerna/otp accepts a +/-1 window, so three codes are live at once.
const (
	MFAMaxFailedAttempts = 5
	// The first lock. Each further one, with no correct code in between, lasts
	// twice as long, up to MFAMaxLockDuration: 15, 30, then 60 minutes.
	MFALockDuration = 15 * time.Minute
	// The limit is short on purpose. Whoever knows the password can cause a
	// lock, so this is also the longest the owner waits once that stops.
	MFAMaxLockDuration = time.Hour
)

// MinPasswordLength is the shortest password this application will store,
// wherever it is set.
//
// One number, because it was three: self-service change required eight, and
// admin create, admin reset and first-run setup each required one character —
// an administrator could create an account with the password "a", and did not
// have to be trying to. A minimum that applies on one of four paths is not a
// minimum.
const MinPasswordLength = 8

// MaxPasswordLength is the longest password this application will store, in
// BYTES, not characters: bcrypt reads at most 72 bytes and
// bcrypt.GenerateFromPassword refuses anything longer. An accented letter is
// two bytes and most other non-Latin characters three or four, so a
// 25-character passphrase in Chinese is already over. Login does not apply
// it: see VerifyPassword.
const MaxPasswordLength = 72

// ErrPasswordTooShort and ErrPasswordTooLong are ValidatePassword's refusals.
// Bare, not wrapped in ErrValidation, so the signup verification handler can
// show the message as is; Create, SetPassword and AdminSetPassword wrap them
// in ErrValidation, which keeps their message ("invalid input: password must
// be at least 8 characters") and their 400 exactly what it was.
var (
	ErrPasswordTooShort = fmt.Errorf("password must be at least %d characters", MinPasswordLength)
	ErrPasswordTooLong  = fmt.Errorf("password must be at most %d bytes; accented and non-Latin characters count as 2 to 4 bytes each", MaxPasswordLength)
)

// CheckNewPassword is what an administrator's password reset requires of the
// new password, as an error handleError answers 400 to. AdminSetPassword
// applies it, and the handler asks it first so a bad body is refused before
// anything else about the request is looked at (#419).
func CheckNewPassword(plain string) error {
	if strings.TrimSpace(plain) == "" {
		return fmt.Errorf("%w: password is required", ErrValidation)
	}
	// Reset was the loosest of the four paths: it refused only a blank
	// password, so an administrator could reset an account to "b".
	if err := ValidatePassword(plain); err != nil {
		return fmt.Errorf("%w: %w", ErrValidation, err)
	}
	return nil
}

// ValidatePassword is the length rule every path that sets a password applies.
// One function, because the minimum alone was once four different rules.
func ValidatePassword(plain string) error {
	if len(plain) < MinPasswordLength {
		return ErrPasswordTooShort
	}
	if len(plain) > MaxPasswordLength {
		return ErrPasswordTooLong
	}
	return nil
}

// ErrMFALocked reports that an account has spent its TOTP attempts.
var ErrMFALocked = errors.New("too many incorrect codes; try again later")

// MFALockedError is ErrMFALocked carrying how long the lock has left, which is
// what a caller puts in Retry-After.
type MFALockedError struct{ RetryAfter time.Duration }

func (e *MFALockedError) Error() string        { return ErrMFALocked.Error() }
func (e *MFALockedError) Is(target error) bool { return target == ErrMFALocked }

// mfaLocked builds that error. The end of the lock is the database's clock and
// "now" is ours, so the answer is capped at the longest lock in case the two
// disagree. With no end to read, that length is the safe answer.
func mfaLocked(until *time.Time) error {
	left := MFAMaxLockDuration
	if until != nil {
		left = min(left, time.Until(*until))
	}
	return &MFALockedError{RetryAfter: left}
}

// ClaimMFAAttempt spends one of the account's TOTP attempts and reports
// ErrMFALocked (as an *MFALockedError) when there are none left.
//
// Called BEFORE the code is checked, and that ordering is the control. The
// previous shape was CheckMFALock, then VerifyMFACode, then RecordMFAFailure:
// three statements with a window between the first and the last, so every
// request that started before the first UPDATE landed read "not locked" and
// went on to verify a guess. Measured against the real server: forty parallel
// wrong codes, thirty-six verified, limit five. An attacker who already holds
// the password — the exact case MFA exists for — got a few hundred guesses per
// fifteen-minute window instead of five.
//
// Counting before verifying means a correct code also costs an attempt. It
// does not matter: success clears the counter, so a legitimate user never
// meets the limit, and the alternative is a window an attacker can drive a
// bus through.
//
// The lock is time-based rather than administrator-cleared on purpose: it
// expires on its own, so a user locked out by a wrong code gets back in
// without needing anyone, and an administrator is not drawn into clearing MFA
// — which would leave the account open to whoever already knows the password
// until the legitimate user re-enrols.
func (s *Service) ClaimMFAAttempt(ctx context.Context, id uuid.UUID) error {
	attempts, lockedUntil, err := s.store.ClaimMFAAttempt(ctx, id, MFAMaxFailedAttempts, MFALockDuration, MFAMaxLockDuration)
	if err != nil {
		return err
	}
	// Strictly greater than: the attempt that spends the last of the budget
	// is still allowed to verify — it is the fifth of five, not the sixth —
	// and it is the one that sets the lock for everything after it.
	if attempts > MFAMaxFailedAttempts {
		return mfaLocked(lockedUntil)
	}
	if lockedUntil != nil && attempts >= MFAMaxFailedAttempts && time.Now().After(*lockedUntil) {
		// Cannot happen: the statement clears an expired lock and resets the
		// count in the same breath. Here so that a future edit to that SQL
		// which breaks the reset fails closed rather than open.
		return mfaLocked(lockedUntil)
	}
	return nil
}

// ClearMFAFailures forgets prior failures after a correct code, per NIST SP
// 800-63B.
func (s *Service) ClearMFAFailures(ctx context.Context, id uuid.UUID) error {
	return s.store.ClearMFAFailures(ctx, id)
}

// ErrEmailTaken is another account already holding this address.
//
// Named so the handler can answer 409 rather than 500. An administrator
// typing an address that already exists is an ordinary mistake, and "an
// internal error occurred" is both wrong and unhelpful — the one thing they
// need to know is that the address is taken.
//
// It covers a deleted account too, because the unique constraint does: the
// row stays and keeps its address. That is worth knowing when re-hiring
// somebody, and it is why the message says so.
var ErrEmailTaken = errors.New("that email address is already in use, possibly by a deleted account")

// isUniqueViolation reports whether a store error is Postgres refusing a
// duplicate row. Matched on the SQLSTATE rather than the message, which is
// localised and names tables this layer should not be reading.
func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

// addressTaken is whether a create failed because a live account holds the
// address: the unique index, or the store's own check for a holder whose
// address differs only in case.
func addressTaken(err error) bool {
	return isUniqueViolation(err) || errors.Is(err, ErrEmailTaken)
}
