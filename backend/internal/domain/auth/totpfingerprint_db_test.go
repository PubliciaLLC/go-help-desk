package auth_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/atrest"
	"github.com/publiciallc/go-help-desk/backend/internal/database/userstore"
	"github.com/publiciallc/go-help-desk/backend/internal/dbgen"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

// The fingerprint column is written in Go, from the plaintext, in the same
// statement that seals the secret. Sessions compare it with the fingerprint
// a "totp:" ProvedWith carries, so the two must agree byte for byte.
func TestTOTPFingerprint_ColumnMatchesGo(t *testing.T) {
	db, cleanup := testutil.NewIsolatedDB(t)
	defer cleanup()
	ctx := context.Background()
	key, err := atrest.DeriveKey("fedcba9876543210fedcba9876543210-fingerprint-column")
	require.NoError(t, err)
	testutil.UseSecretsKey(t, db.SQL, key)
	store := userstore.NewWithDB(dbgen.New(db.SQL), db.SQL).WithKey(key)

	secrets := []string{
		"JBSWY3DPEHPK3PXP",
		"ünïcödé secret",
		"a-much-longer-base32-looking-secret-ABCDEFGHIJKLMNOPQRSTUVWXYZ234567",
	}
	for _, secret := range secrets {
		t.Run(secret, func(t *testing.T) {
			id := uuid.New()
			now := time.Now()
			require.NoError(t, store.Create(ctx, user.User{
				ID: id, Email: id.String() + "@test.local", DisplayName: "f", Role: user.RoleUser,
				MFASecret: secret, MFAEnabled: true, CreatedAt: now, UpdatedAt: now,
			}))
			var got string
			require.NoError(t, db.SQL.QueryRow(`SELECT mfa_fp FROM users WHERE id = $1`, id).Scan(&got))
			require.Equal(t, auth.TOTPFingerprint(secret), got)
		})
	}
}
