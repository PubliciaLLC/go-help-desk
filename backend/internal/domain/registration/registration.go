// Package registration handles self-service user sign-up with email verification.
package registration

import (
	"context"
	"time"

	"github.com/google/uuid"
)

const tokenTTL = 24 * time.Hour

// PendingRegistration is a not-yet-verified sign-up request.
//
// It holds no password (#360) and no display name (#374). Both are chosen on
// the verification page, so only whoever reads the inbox chooses them; held
// here, a second signup for the same address could replace them with its own.
type PendingRegistration struct {
	ID    uuid.UUID
	Email string
	// Token is the UUID of a link mailed before 1.3.0 (uuid.Nil on every row
	// made since). Nothing writes it any more.
	// DELETE AFTER 2027-01-31 with the token column.
	Token uuid.UUID
	// TokenHash is the SHA-256 of the link's token, set when the mail is sent;
	// "" until then. The raw token exists only in the mail.
	TokenHash string
	ExpiresAt time.Time
	CreatedAt time.Time
}

// Store persists pending registrations.
type Store interface {
	Upsert(ctx context.Context, r PendingRegistration) (PendingRegistration, error)
	// GetByToken finds a row by the legacy UUID token, only while it has no hash.
	// DELETE AFTER 2027-01-31 with the token column.
	GetByToken(ctx context.Context, token uuid.UUID) (PendingRegistration, error)
	// GetByTokenHash returns ErrNotFound when no row has the hash.
	GetByTokenHash(ctx context.Context, hash string) (PendingRegistration, error)
	// SetTokenHash makes hash the row's one live link and reports whether a live
	// row was updated (false: it is gone or expired, and nothing is mailed).
	SetTokenHash(ctx context.Context, id uuid.UUID, hash string) (bool, error)
	// GetByID returns ErrNotFound when no row has the id.
	GetByID(ctx context.Context, id uuid.UUID) (PendingRegistration, error)
	Delete(ctx context.Context, id uuid.UUID) error
}

// Mailer sends transactional email for registration verification.
type Mailer interface {
	SendVerificationEmail(ctx context.Context, to, token, baseURL string) error
}
