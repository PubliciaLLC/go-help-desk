package userstore

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/publiciallc/go-help-desk/backend/internal/atrest"
	"github.com/publiciallc/go-help-desk/backend/internal/database"
	"github.com/publiciallc/go-help-desk/backend/internal/dbgen"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
)

// mfaLocation is the associated data a TOTP secret is sealed with: the account
// it belongs to, so a value moved to another account does not open.
func mfaLocation(id uuid.UUID) string { return "users.mfa_secret/" + id.String() }

// sealMFA returns what the row stores for a TOTP secret and its fingerprint,
// sealed for the transaction q runs in (database.SealSecret). The fingerprint
// is taken over the plaintext, so sessions keep matching the proof they carried,
// and it is written in the same statement as the sealed secret. An empty secret
// is stored as empty, with no fingerprint. With no key, or under a key the check
// row does not name, a secret is refused, never written in clear or wrongly.
func sealMFA(ctx context.Context, q *dbgen.Queries, k *atrest.Key, id uuid.UUID, secret string) (stored, fp string, err error) {
	if secret == "" {
		return "", "", nil
	}
	sealed, err := database.SealSecret(ctx, q, k, mfaLocation(id), secret)
	if err != nil {
		return "", "", fmt.Errorf("sealing TOTP secret of user %s: %w", id, err)
	}
	return sealed, auth.TOTPFingerprint(secret), nil
}

// revealMFA returns the TOTP secret of the account. A value that does not open
// reads as unset: verification then has no secret to check a code against, so
// it fails closed, and the factor stays on for the administrator to see.
func revealMFA(k *atrest.Key, id uuid.UUID, stored string) string {
	plain, err := atrest.Reveal(k, mfaLocation(id), stored)
	if err != nil {
		return ""
	}
	return plain
}
