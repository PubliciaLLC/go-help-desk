package userstore_test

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

const atRestTestSecret = "0123456789abcdef0123456789abcdef-userstore-at-rest"

// testAtRestKey is the key the store tests seal TOTP secrets under.
func testAtRestKey() *atrest.Key {
	k, err := atrest.DeriveKey(atRestTestSecret)
	if err != nil {
		panic(err)
	}
	return k
}

func atRestKey(t *testing.T) *atrest.Key {
	t.Helper()
	k, err := atrest.DeriveKey(atRestTestSecret)
	require.NoError(t, err)
	return k
}

// createAccount makes a plain account with no factor and returns its id.
func createAccount(t *testing.T, store *userstore.Store) uuid.UUID {
	t.Helper()
	id := uuid.New()
	now := time.Now()
	require.NoError(t, store.Create(context.Background(), user.User{
		ID: id, Email: id.String() + "@test.local", DisplayName: "x", Role: user.RoleUser, CreatedAt: now, UpdatedAt: now,
	}))
	return id
}

func storedTOTP(t *testing.T, db *testutil.DB, id uuid.UUID) (secret, fp string) {
	t.Helper()
	require.NoError(t, db.SQL.QueryRow(`SELECT mfa_secret, mfa_fp FROM users WHERE id = $1`, id).Scan(&secret, &fp))
	return secret, fp
}

// A TOTP secret is stored sealed, bound to its account, and its fingerprint is
// still the one over the plaintext: a session proved with the authenticator
// keeps matching after the secret is sealed.
func TestUserStore_MFASecretSealedAndFingerprintOverPlaintext(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	defer closeDB()
	ctx := context.Background()
	key := atRestKey(t)
	store := userstore.NewWithDB(dbgen.New(db.SQL), db.SQL).WithKey(key)
	const secret = "JBSWY3DPEHPK3PXP"

	id := createAccount(t, store)
	require.NoError(t, store.SetMFA(ctx, id, secret, true))
	stored, fp := storedTOTP(t, db, id)
	require.True(t, atrest.IsSealed(stored), "a TOTP secret is never stored in clear")
	require.Equal(t, auth.TOTPFingerprint(secret), fp, "the fingerprint is over the plaintext")
	opened, err := key.Open("users.mfa_secret/"+id.String(), stored)
	require.NoError(t, err, "the location is the account's own id")
	require.Equal(t, secret, opened)

	got, err := store.GetByID(ctx, id)
	require.NoError(t, err)
	require.Equal(t, secret, got.MFASecret, "the store reveals the plaintext")

	// Create takes the same path: a secret given at creation is sealed too.
	created := uuid.New()
	now := time.Now()
	require.NoError(t, store.Create(ctx, user.User{
		ID: created, Email: created.String() + "@test.local", DisplayName: "c", Role: user.RoleUser,
		MFASecret: "CREATEDSECRET", MFAEnabled: true, CreatedAt: now, UpdatedAt: now,
	}))
	stored, fp = storedTOTP(t, db, created)
	require.True(t, atrest.IsSealed(stored))
	require.Equal(t, auth.TOTPFingerprint("CREATEDSECRET"), fp)
}

// Clearing a factor clears its fingerprint with it, and the CHECK refuses a
// secret written without one.
func TestUserStore_ClearsSetFingerprintEmpty(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	defer closeDB()
	ctx := context.Background()
	store := userstore.NewWithDB(dbgen.New(db.SQL), db.SQL).WithKey(atRestKey(t))

	id := createAccount(t, store)
	require.NoError(t, store.SetMFA(ctx, id, "CLEAREDBYRESET", true))
	_, cerr := store.ClearFactors(ctx, id, nil, user.ConnReasonMFAReset)
	require.NoError(t, cerr)
	secret, fp := storedTOTP(t, db, id)
	require.Empty(t, secret)
	require.Empty(t, fp, "ClearFactors clears the fingerprint with the secret")

	other := createAccount(t, store)
	require.NoError(t, store.SetMFA(ctx, other, "DISABLEDBYSET", true))
	require.NoError(t, store.SetMFA(ctx, other, "", false))
	secret, fp = storedTOTP(t, db, other)
	require.Empty(t, secret)
	require.Empty(t, fp, "SetMFA with an empty secret clears the fingerprint")

	_, err := db.SQL.Exec(`UPDATE users SET mfa_secret = 'NOFINGERPRINT' WHERE id = $1`, id)
	require.Error(t, err, "a secret without its fingerprint is refused by the CHECK")
	require.Contains(t, err.Error(), "users_mfa_fp_matches_secret")
}

// Sealed secrets moved between accounts do not open: each account reads as
// having no secret, and its MFA stays on with nothing to verify against.
func TestUserStore_SwappedMFASecretsFailClosed(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	defer closeDB()
	ctx := context.Background()
	store := userstore.NewWithDB(dbgen.New(db.SQL), db.SQL).WithKey(atRestKey(t))

	a, b := createAccount(t, store), createAccount(t, store)
	require.NoError(t, store.SetMFA(ctx, a, "SECRET-OF-A", true))
	require.NoError(t, store.SetMFA(ctx, b, "SECRET-OF-B", true))
	sa, _ := storedTOTP(t, db, a)
	sb, _ := storedTOTP(t, db, b)
	_, err := db.SQL.Exec(`UPDATE users SET mfa_secret = CASE WHEN id = $1 THEN $3 ELSE $2 END WHERE id IN ($1, $4)`,
		a, sa, sb, b)
	require.NoError(t, err)

	for _, id := range []uuid.UUID{a, b} {
		got, err := store.GetByID(ctx, id)
		require.NoError(t, err)
		require.Empty(t, got.MFASecret, "a secret that does not open under its own account reads as unset")
		require.True(t, got.MFAEnabled, "the factor stays on, so verification fails closed")
	}
}

// Without a key the store cannot write a secret, and a sealed one reads as
// unset: nothing is written in clear by accident.
func TestUserStore_NoKeyRefusesToSealAndReadsSealedAsUnset(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	defer closeDB()
	ctx := context.Background()
	keyed := userstore.NewWithDB(dbgen.New(db.SQL), db.SQL).WithKey(atRestKey(t))
	bare := userstore.NewWithDB(dbgen.New(db.SQL), db.SQL)

	id := createAccount(t, keyed)
	require.NoError(t, keyed.SetMFA(ctx, id, "KEYED-SECRET", true))

	require.Error(t, bare.SetMFA(ctx, id, "NO-KEY", true))
	stored, _ := storedTOTP(t, db, id)
	require.True(t, atrest.IsSealed(stored), "a refused write leaves the sealed secret alone")

	got, err := bare.GetByID(ctx, id)
	require.NoError(t, err)
	require.Empty(t, got.MFASecret)
}

// SetSessionMFA is the only production writer of a TOTP secret (enrolment and
// replacement both go through it). Each branch must seal the secret and keep
// the fingerprint over the plaintext.
func TestUserStore_SetSessionMFASealsBothBranches(t *testing.T) {
	const first, next = "FIRST-ENROLLED-SECRET", "REPLACEMENT-SECRET"
	cases := []struct {
		name    string
		replace bool
		seed    bool
		secret  string
	}{
		{name: "first enrolment", replace: false, seed: false, secret: first},
		{name: "replacement", replace: true, seed: true, secret: next},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newKeyFixture(t)
			owner := f.person(user.RoleStaff)
			fp := f.seedAccount(owner, tc.seed)
			var caller string
			if tc.replace {
				caller = f.sessionOf(owner, verified(owner, "totp:"+fp))
			} else {
				caller = f.sessionOf(owner, auth.SessionData{UserID: owner.ID, Role: owner.Role, MFAPassed: true, ProvedWith: "password"})
			}
			epoch := f.epochOf(owner)

			adopted, _, err := f.store.SetSessionMFA(f.ctx, owner.ID, tc.secret, 0, epoch, tc.replace, caller, user.FactorChangeEnds{})
			require.NoError(t, err)
			require.True(t, adopted)

			var stored, storedFP string
			require.NoError(t, f.tx.QueryRowContext(f.ctx, `SELECT mfa_secret, mfa_fp FROM users WHERE id = $1`, owner.ID).Scan(&stored, &storedFP))
			require.True(t, atrest.IsSealed(stored), "the secret is never stored in clear")
			require.NotEqual(t, tc.secret, stored)
			opened, err := testAtRestKey().Open("users.mfa_secret/"+owner.ID.String(), stored)
			require.NoError(t, err, "the value opens under the account's own location")
			require.Equal(t, tc.secret, opened)
			require.Equal(t, auth.TOTPFingerprint(tc.secret), storedFP, "the fingerprint is over the plaintext")
		})
	}
}
