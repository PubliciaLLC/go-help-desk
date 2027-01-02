package testutil

// Writes and reads of a users row that a test needs to set a scene and that
// nothing in the server does this way. They are not store methods on purpose:
// none of them holds the last-administrator guard, deletes API keys or ends
// connections, so production code must not be able to reach them.

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/publiciallc/go-help-desk/backend/internal/atrest"
	"github.com/publiciallc/go-help-desk/backend/internal/dbgen"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
)

// SoftDeleteUser marks the account deleted, and nothing else.
func SoftDeleteUser(t testing.TB, db dbgen.DBTX, id uuid.UUID) {
	t.Helper()
	execOne(t, db, `UPDATE users SET deleted_at = now() WHERE id = $1`, id)
}

// RestoreUser undoes a delete.
func RestoreUser(t testing.TB, db dbgen.DBTX, id uuid.UUID) {
	t.Helper()
	execOne(t, db, `UPDATE users SET deleted_at = NULL, updated_at = now() WHERE id = $1`, id)
}

// DisableUser marks the account disabled, and nothing else.
func DisableUser(t testing.TB, db dbgen.DBTX, id uuid.UUID) {
	t.Helper()
	execOne(t, db, `UPDATE users SET disabled = TRUE, updated_at = now() WHERE id = $1`, id)
}

// SetUserTOTP writes an authenticator onto the account as the store would:
// sealed to the account, with the fingerprint taken over the plaintext.
func SetUserTOTP(t testing.TB, db dbgen.DBTX, key *atrest.Key, id uuid.UUID, secret string, enabled bool) {
	t.Helper()
	sealed, err := key.Seal("users.mfa_secret/"+id.String(), secret)
	if err != nil {
		t.Fatalf("sealing TOTP secret: %v", err)
	}
	execOne(t, db, `UPDATE users SET mfa_secret = $2, mfa_enabled = $3, mfa_fp = $4, totp_last_step = NULL,
		updated_at = now() WHERE id = $1`, id, sealed, enabled, auth.TOTPFingerprint(secret))
}

// UserMFALock is the account's failed second-factor count and lock.
func UserMFALock(t testing.TB, db dbgen.DBTX, id uuid.UUID) (attempts int, lockedUntil *time.Time) {
	t.Helper()
	var until sql.NullTime
	if err := db.QueryRowContext(context.Background(),
		`SELECT mfa_failed_attempts, mfa_locked_until FROM users WHERE id = $1`, id).Scan(&attempts, &until); err != nil {
		t.Fatalf("reading MFA lock: %v", err)
	}
	if until.Valid {
		lockedUntil = &until.Time
	}
	return attempts, lockedUntil
}
