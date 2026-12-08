package atreststore

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/atrest"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

// insertTOTP writes an account with a TOTP secret as it was before sealing: the
// secret in clear, and the fingerprint the migration backfilled over it.
func insertTOTP(t *testing.T, db *testutil.DB, id uuid.UUID, secret string) {
	t.Helper()
	_, err := db.SQL.Exec(`INSERT INTO users (id, email, display_name, role, mfa_secret, mfa_enabled, mfa_fp)
		VALUES ($1, $2, 'T', 'user', $3, true, $4)`, id, id.String()+"@test.local", secret, auth.TOTPFingerprint(secret))
	require.NoError(t, err)
}

func storedTOTPSecret(t *testing.T, db *testutil.DB, id uuid.UUID) (secret, fp string) {
	t.Helper()
	require.NoError(t, db.SQL.QueryRow(`SELECT mfa_secret, mfa_fp FROM users WHERE id = $1`, id).Scan(&secret, &fp))
	return secret, fp
}

// A TOTP secret still in clear is sealed at the start, bound to its account,
// and its fingerprint is left as it was.
func TestOpen_SealsTOTPSecretsAtStart(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	defer closeDB()
	ctx := context.Background()
	key := mustKey(t, secretA)
	id := uuid.New()
	insertTOTP(t, db, id, "JBSWY3DPEHPK3PXP")

	rep, err := Open(ctx, db.SQL, key)
	require.NoError(t, err)
	require.Equal(t, 1, rep.Sealed)
	require.Empty(t, rep.Unreadable)

	stored, fp := storedTOTPSecret(t, db, id)
	require.True(t, atrest.IsSealed(stored))
	require.Equal(t, auth.TOTPFingerprint("JBSWY3DPEHPK3PXP"), fp, "the fingerprint is not touched by sealing")
	got, err := key.Open("users.mfa_secret/"+id.String(), stored)
	require.NoError(t, err)
	require.Equal(t, "JBSWY3DPEHPK3PXP", got)

	rep, err = Open(ctx, db.SQL, key)
	require.NoError(t, err)
	require.Equal(t, 0, rep.Sealed, "a second start has nothing left to seal")
}

// A TOTP secret sealed under another key refuses the start, as the settings and
// webhook secrets do, and nothing is written.
func TestOpen_RefusesTOTPSecretSealedUnderAnotherKey(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	defer closeDB()
	ctx := context.Background()
	id := uuid.New()
	other := mustKey(t, secretB)
	sealed, err := other.Seal("users.mfa_secret/"+id.String(), "SEALED-ELSEWHERE")
	require.NoError(t, err)
	insertTOTP(t, db, id, sealed)
	before := snapshot(t, db)

	_, err = Open(ctx, db.SQL, mustKey(t, secretA))
	require.Error(t, err)
	require.Equal(t, before, snapshot(t, db))
}

// A TOTP envelope moved to another account does not open there, and the start
// reports it by location.
func TestOpen_ReportsAMovedTOTPSecretByLocation(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	defer closeDB()
	ctx := context.Background()
	key := mustKey(t, secretA)
	from, to := uuid.New(), uuid.New()
	sealed, err := key.Seal("users.mfa_secret/"+from.String(), "THE-SECRET-OF-THE-FIRST")
	require.NoError(t, err)
	insertTOTP(t, db, to, sealed)

	rep, err := Open(ctx, db.SQL, key)
	require.NoError(t, err)
	require.Equal(t, []string{"users.mfa_secret/" + to.String()}, rep.Unreadable)
}
