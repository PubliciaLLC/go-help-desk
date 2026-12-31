package registration

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/notification"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// ErrTokenExpired is returned when the verification token has passed its TTL.
var ErrTokenExpired = fmt.Errorf("verification token has expired")

// ErrNotFound is a pending registration that no longer exists: verified,
// replaced by a later signup for the same address, or swept after expiry.
var ErrNotFound = fmt.Errorf("pending registration not found")

// ErrInvalidEmail is returned when the address is not a single bare email
// address. Separate from ErrDomainNotAllowed so the caller can say which of the
// two it was.
var ErrInvalidEmail = fmt.Errorf("invalid email address")

// ErrAlreadyRegistered is a signup for an address that already has an
// account, deleted accounts included — the unique constraint covers those
// too, so a deleted account still owns its address.
//
// Never shown to the person signing up: the endpoint answers the same 202
// either way, so this cannot be used to find out who has an account here. It
// stops the verification email, which is what turned this into a dead end —
// the link arrived, the account could not be created, and the verify page
// said the token was invalid or already used.
//
// Verify returns it too, for a link whose address gained an account after it
// was mailed (#373); the handler answers that like a used link.
var ErrAlreadyRegistered = fmt.Errorf("an account already exists for that address")

// ErrDisplayNameRequired is a verification with no name on it. Refused before
// anything is written, so the link still works (#374).
var ErrDisplayNameRequired = fmt.Errorf("display name is required")

// ErrPasswordTooShort and ErrPasswordTooLong are user.ValidatePassword's
// refusals for a password chosen at verification. Checked before anything
// is written, so the link stays usable and the person can try again.
var (
	ErrPasswordTooShort = user.ErrPasswordTooShort
	ErrPasswordTooLong  = user.ErrPasswordTooLong
)

// ErrDomainNotAllowed is returned when the email domain is not permitted.
var ErrDomainNotAllowed = fmt.Errorf("email domain not allowed")

// ErrOpenRegistrationRequired is returned when self-signup is enabled but no
// domain restriction is set and open registration has not been explicitly enabled.
var ErrOpenRegistrationRequired = fmt.Errorf("open registration must be enabled to allow any email domain")

// userCreator is the subset of user.Service needed by the registration service.
type userCreator interface {
	Create(ctx context.Context, in user.CreateUserInput) (user.User, error)
	// EmailIsTaken so a signup for an address that already has an account can
	// be stopped before the verification email goes out, rather than failing
	// at the end of the flow with a message about the token. Deleted accounts
	// count: the unique constraint covers them, so one still owns its
	// address.
	EmailIsTaken(ctx context.Context, email string) (bool, error)
}

// Service handles the sign-up and email-verification workflow.
type Service struct {
	store  Store
	users  userCreator
	mailer Mailer
	// queue carries the verification email off the request (#348): the
	// notification outbox in production. Required, with no send-at-once
	// default, so wiring that forgets it does not compile (#361).
	queue   notification.Dispatcher
	baseURL string
	// mailBudget, when set, says whether one more link may be mailed to an
	// address. See SetMailBudget.
	mailBudget func(ctx context.Context, email string) (bool, error)
}

// SetMailBudget wires the per-recipient mail budget. Called once at start-up,
// before the service is used.
func (s *Service) SetMailBudget(allow func(ctx context.Context, email string) (bool, error)) {
	s.mailBudget = allow
}

// NewService returns a Service that queues verification email on queue.
func NewService(store Store, users userCreator, mailer Mailer, queue notification.Dispatcher, baseURL string) *Service {
	return &Service{store: store, users: users, mailer: mailer, queue: queue, baseURL: baseURL}
}

// Register validates the request, stores a pending registration, and queues
// the verification email. allowedDomains and openReg come from admin settings.
//
// It takes no password (#360) and no display name (#374): both are chosen at
// Verify, by whoever can read the inbox. When signup carried them, a second
// signup for the same address replaced them, and the owner of the address,
// following the newest link, created their account with someone else's
// password, and later still with someone else's name.
func (s *Service) Register(ctx context.Context, email string, allowedDomains []string, openReg bool) error {

	// Validated before anything is stored. isEmailDomainAllowed does not
	// inspect the address when open registration is on — it returns openReg
	// without looking — so without this any string at all was accepted, written
	// to pending_registrations, and became a user account on verification.
	email, err := user.ValidateEmail(email)
	if err != nil {
		return fmt.Errorf("%w: %s", ErrInvalidEmail, err)
	}

	if err := CheckDomain(email, allowedDomains, openReg); err != nil {
		return err
	}

	// Before the row is written, because writing it ends the link already
	// mailed: over the budget that link stays good and nothing is sent. Charged
	// for a taken address too, so the budget says nothing about accounts.
	if s.mailBudget != nil {
		ok, err := s.mailBudget(ctx, email)
		if err != nil {
			return fmt.Errorf("checking the mail budget: %w", err)
		}
		if !ok {
			return nil
		}
	}

	// The same work for an address that already has an account and one that
	// does not, all the way to the response (#348). The address is checked,
	// the pending row written and one event queued in both cases; whether a
	// verification email goes out is decided when it would be sent
	// (SendVerification), off the request. Before this a fresh
	// address also dialled the mail server on the request and a taken one
	// returned at once, so the timing said who had an account even though
	// the 202 did not.
	//
	// A taken address gets a pending row that is never mailed, so its token
	// is never seen and it expires unused. Its account is untouched.
	taken, err := s.users.EmailIsTaken(ctx, email)
	if err != nil {
		return fmt.Errorf("checking the address: %w", err)
	}
	now := time.Now()
	pr := PendingRegistration{
		ID:        uuid.New(),
		Email:     email,
		ExpiresAt: now.Add(tokenTTL),
		CreatedAt: now,
	}
	stored, err := s.store.Upsert(ctx, pr)
	if err != nil {
		return fmt.Errorf("storing pending registration: %w", err)
	}
	if err := s.queue.Dispatch(ctx, notification.Event{
		Type:       notification.EventRegistrationVerify,
		OccurredAt: now,
		Payload:    map[string]any{"pending_id": stored.ID.String()},
	}); err != nil {
		return fmt.Errorf("queueing verification email: %w", err)
	}
	if taken {
		// Returned for the caller's logs; the handler answers 202 either way.
		return ErrAlreadyRegistered
	}
	return nil
}

// SendVerification mails the verification link for a pending registration,
// at send time (#348). It re-reads the row, so the address and token are the
// ones stored now, and sends nothing for a row that is gone or expired or an
// address that has an account — including one created since the signup.
//
// An address that already has an account is refused here and not disclosed
// to the requester: no email goes out, so nobody follows a link and is told
// their token is invalid or already used. Deleted accounts count, as they do
// for the unique constraint.
func (s *Service) SendVerification(ctx context.Context, id uuid.UUID) error {
	pr, err := s.store.GetByID(ctx, id)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if time.Now().After(pr.ExpiresAt) {
		return nil
	}
	taken, err := s.users.EmailIsTaken(ctx, pr.Email)
	if err != nil {
		return fmt.Errorf("checking the address: %w", err)
	}
	if taken {
		return nil
	}
	// The token is made here, when the mail goes, and only its hash is stored
	// (C-17), so a read of the table completes nobody's signup and the outbox
	// never held one. It replaces any earlier link for the address. A failure to
	// mail is returned for the worker to retry, and the retry makes a new token.
	raw, hashed, err := auth.GenerateToken()
	if err != nil {
		return err
	}
	ok, err := s.store.SetTokenHash(ctx, pr.ID, hashed)
	if err != nil {
		return fmt.Errorf("storing verification token: %w", err)
	}
	if !ok {
		// The row expired or went since it was read.
		return nil
	}
	// pr.Email, not what the request typed: the address on the row, read back
	// from the database.
	if err := s.mailer.SendVerificationEmail(ctx, pr.Email, raw, s.baseURL); err != nil {
		return fmt.Errorf("sending verification email: %w", err)
	}
	return nil
}

// Lookup returns the pending registration a verification link names, without
// using the link, so the verification page can show the address before asking
// for a password (#370). ErrNotFound is a link that is unknown, replaced or
// used, and ErrTokenExpired one past its TTL; any other error is a fault, not
// a verdict on the link. So is ErrAlreadyRegistered: the address has gained an
// account since the link was mailed (#421), which Verify would refuse anyway.
// A link that passes can still fail at Verify if the account appears between
// the two calls.
//
// This does not reopen #348. Register, which anyone can call, is untouched and
// answers the same for a taken address; this runs only for the holder of a
// token, and a token for a taken address was never mailed, so its only holder
// is the inbox owner who received it before the account existed.
func (s *Service) Lookup(ctx context.Context, token string) (PendingRegistration, error) {
	pr, err := s.find(ctx, token)
	if err != nil {
		return PendingRegistration{}, err
	}
	if time.Now().After(pr.ExpiresAt) {
		return PendingRegistration{}, ErrTokenExpired
	}
	taken, err := s.users.EmailIsTaken(ctx, pr.Email)
	if err != nil {
		return PendingRegistration{}, fmt.Errorf("checking the address: %w", err)
	}
	if taken {
		return PendingRegistration{}, ErrAlreadyRegistered
	}
	return pr, nil
}

// Verify looks up a token, checks expiry, creates the user account with the
// display name and password chosen now (#360, #374), and deletes the pending
// record. Returns the new User so the handler can write a session. A blank
// name, or a password below the minimum or above the maximum, is refused
// before anything is written, so the link still works.
//
// ErrNotFound, ErrTokenExpired and ErrAlreadyRegistered are verdicts on the
// link; any other error is a fault, not a verdict, as for Lookup (#373).
func (s *Service) Verify(ctx context.Context, token, displayName, password string) (user.User, error) {
	pr, err := s.find(ctx, token)
	if err != nil {
		return user.User{}, fmt.Errorf("looking up verification token: %w", err)
	}
	if time.Now().After(pr.ExpiresAt) {
		return user.User{}, ErrTokenExpired
	}
	// user.Create applies both rules; checked here too so the refusal is one
	// the handler can name, rather than a generic validation error.
	displayName = strings.TrimSpace(displayName)
	if displayName == "" {
		return user.User{}, ErrDisplayNameRequired
	}
	if err := user.ValidatePassword(password); err != nil {
		return user.User{}, err
	}

	u, err := s.users.Create(ctx, user.CreateUserInput{
		Email:       pr.Email,
		DisplayName: displayName,
		Role:        user.RoleUser,
		Password:    password,
	})
	// The address gained an account after the link was mailed: a verdict on
	// the link, not a fault (#373). Only the holder of a live link gets this
	// far, and they were mailed this address, so it discloses nothing.
	if errors.Is(err, user.ErrEmailTaken) {
		return user.User{}, ErrAlreadyRegistered
	}
	// A refusal of the input is the caller's answer as it is; only a fault is
	// wrapped with where it came from.
	if errors.Is(err, user.ErrValidation) {
		return user.User{}, err
	}
	if err != nil {
		return user.User{}, fmt.Errorf("creating user: %w", err)
	}

	if err := s.store.Delete(ctx, pr.ID); err != nil {
		// Non-fatal: stale pending rows are harmless but log-worthy.
		_ = err
	}
	return u, nil
}

// find resolves the token a link carried. A hashed link is 64 hex characters
// looked up by its SHA-256, as lower case (the case it was made in; the handler
// accepts either); a UUID is a link mailed before 1.3.0, which is
// looked up in the old column and only on a row that has no hash.
func (s *Service) find(ctx context.Context, token string) (PendingRegistration, error) {
	if id, err := uuid.Parse(token); err == nil {
		// DELETE AFTER 2027-01-31 with the token column.
		return s.store.GetByToken(ctx, id)
	}
	return s.store.GetByTokenHash(ctx, auth.HashToken(strings.ToLower(token)))
}

// CheckDomain is the signup domain rule: nil, ErrDomainNotAllowed, or
// ErrOpenRegistrationRequired. The signup request and both halves of the mailed
// link ask it, so a link follows the list as it is when the link is used.
func CheckDomain(email string, allowed []string, openReg bool) error {
	switch {
	case isEmailDomainAllowed(email, allowed, openReg):
		return nil
	case len(allowed) == 0:
		return ErrOpenRegistrationRequired
	}
	return ErrDomainNotAllowed
}

// isEmailDomainAllowed returns true when the email domain is in allowedDomains,
// or when allowedDomains is empty and openReg is true.
func isEmailDomainAllowed(email string, allowed []string, openReg bool) bool {
	if len(allowed) == 0 {
		return openReg
	}
	parts := strings.SplitN(email, "@", 2)
	if len(parts) != 2 || parts[1] == "" {
		return false
	}
	domain := parts[1]
	for _, d := range allowed {
		if strings.ToLower(strings.TrimSpace(d)) == domain {
			return true
		}
	}
	return false
}
