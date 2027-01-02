package user

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"

	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
)

// GeneratedPasswordLength is well past the minimum (MinPasswordLength) and well
// under the bcrypt limit (MaxPasswordLength). 24 characters from a 57-character
// alphabet is about 140 bits.
const GeneratedPasswordLength = 24

// generatedAlphabet leaves out 0 O 1 l I: a generated password is read off a
// terminal or a mail and typed once, and a character that can be misread is a
// lockout all over again.
const generatedAlphabet = "23456789abcdefghijkmnopqrstuvwxyzABCDEFGHJKLMNPQRSTUVWXYZ"

// TemporaryPasswordLifetime is how long an emailed password works (#876).
const TemporaryPasswordLifetime = 14 * 24 * time.Hour

// GeneratePassword draws GeneratedPasswordLength characters with crypto/rand.
// big.Int rather than a modulo of random bytes, which would favour the first
// few letters.
func GeneratePassword() (string, error) {
	limit := big.NewInt(int64(len(generatedAlphabet)))
	b := make([]byte, GeneratedPasswordLength)
	for i := range b {
		n, err := rand.Int(rand.Reader, limit)
		if err != nil {
			return "", fmt.Errorf("generating a password: %w", err)
		}
		b[i] = generatedAlphabet[n.Int64()]
	}
	return string(b), nil
}

// IssueTemporaryPassword gives an account that is waiting for its first
// password (FirstPasswordAllowed) one the person is sent: it generates it,
// hands it to send, and only then stores its hash, to be changed at the first
// sign-in and refused after TemporaryPasswordLifetime. The plaintext exists
// only for this call.
//
// Sent before stored, so that a password is never in force that nobody was
// told. The other half can happen: the mail goes and the write does not. The
// caller tries again, which mails a new password, and the mail says to use the
// newest.
//
// The security epoch does not move: the account had no password, so there is
// no session or link to end.
func (s *Service) IssueTemporaryPassword(ctx context.Context, u User, send func(ctx context.Context, password string, expiresAt time.Time) error) error {
	password, err := GeneratePassword()
	if err != nil {
		return err
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), s.hashCost)
	if err != nil {
		return fmt.Errorf("hashing password: %w", err)
	}
	// To the minute, which is what the mail prints: the row and the mail say
	// the same instant.
	expiresAt := time.Now().Add(TemporaryPasswordLifetime).UTC().Truncate(time.Minute)
	if err := send(ctx, password, expiresAt); err != nil {
		return hidePassword(err, password)
	}
	// The mail has gone: a caller that has run out of time must not leave its
	// password dead.
	stored, err := s.store.SetTemporaryPassword(context.WithoutCancel(ctx), u.ID, u.Email, string(hash), expiresAt, audit.Entry{
		ID: uuid.New(), EntityType: "user", EntityID: u.ID, Action: "temporary_password_issued",
		After: map[string]any{"expires_at": expiresAt.Format(time.RFC3339)}, CreatedAt: time.Now(),
	})
	if err != nil {
		return fmt.Errorf("storing the temporary password: %w", err)
	}
	if !stored {
		return errors.New("the account changed while its temporary password was being sent")
	}
	return nil
}

// hidePassword is err with password cut out of its text: a relay may quote the
// message it refused, and an error is logged and kept on the queued row.
// errors.Is still answers for err; there is no Unwrap, which would give the
// text back.
func hidePassword(err error, password string) error {
	return &redactedError{text: strings.ReplaceAll(err.Error(), password, "[password]"), err: err}
}

type redactedError struct {
	text string
	err  error
}

func (e *redactedError) Error() string        { return e.text }
func (e *redactedError) Is(target error) bool { return errors.Is(e.err, target) }
