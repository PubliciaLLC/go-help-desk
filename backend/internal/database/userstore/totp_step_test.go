package userstore_test

import (
	"context"
	"database/sql"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/pquerna/otp/totp"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/userstore"
	"github.com/publiciallc/go-help-desk/backend/internal/dbgen"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

// S-21: users.totp_last_step, written by AcceptTOTPStep and SetSessionMFA and
// cleared by ClearFactors. See the AcceptTOTPStep query for the conditions.

func lastStepOf(t *testing.T, f *keyFixture, id uuid.UUID) sql.NullInt64 {
	t.Helper()
	var s sql.NullInt64
	require.NoError(t, f.tx.QueryRowContext(f.ctx, `SELECT totp_last_step FROM users WHERE id = $1`, id).Scan(&s))
	return s
}

// The same code cannot be accepted by two requests at once. Each round seeds
// a fresh account and sends two accepts of one step together: exactly one of
// them may win. Run on a real pool, because one transaction serialises the
// statements by construction and would hide the race.
func TestAcceptTOTPStep_OnlyOneOfTwoConcurrentAcceptsWins(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	testutil.UseSecretsKey(t, db.SQL, testAtRestKey())
	defer closeDB()
	ctx := context.Background()
	store := userstore.New(dbgen.New(db.SQL)).WithKey(testAtRestKey())
	const secret = "CONCURRENTSECRET"
	const step = int64(1_900_000_000 / 30)

	for range 20 {
		id := seedUserForClaim(t, store)
		testutil.SetUserTOTP(t, db.SQL, testAtRestKey(), id, secret, true)

		var (
			mu   sync.Mutex
			wins int
			wg   sync.WaitGroup
			gate = make(chan struct{})
		)
		for range 2 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-gate
				ok, err := store.AcceptTOTPStep(ctx, id, secret, step)
				if err != nil {
					t.Error(err)
					return
				}
				if ok {
					mu.Lock()
					wins++
					mu.Unlock()
				}
			}()
		}
		close(gate)
		wg.Wait()
		require.Equal(t, 1, wins, "exactly one accept of one code may win")
		deleteUser(t, db, id)
	}
}

func TestAcceptTOTPStep_RefusesAStepAtOrBeforeTheLast(t *testing.T) {
	f := newKeyFixture(t)
	owner := f.person(user.RoleStaff)
	f.seedAccount(owner, true)
	const n = int64(63_333_333)
	secret := f.totpSecret(owner)

	ok, err := f.store.AcceptTOTPStep(f.ctx, owner.ID, secret, n)
	require.NoError(t, err)
	require.True(t, ok, "the first accept")

	for _, step := range []int64{n, n - 1} {
		ok, err := f.store.AcceptTOTPStep(f.ctx, owner.ID, secret, step)
		require.NoError(t, err)
		require.False(t, ok, "step %d is at or before the last accepted step %d", step, n)
	}
	ok, err = f.store.AcceptTOTPStep(f.ctx, owner.ID, secret, n+1)
	require.NoError(t, err)
	require.True(t, ok, "the next step is accepted")
	require.Equal(t, sql.NullInt64{Int64: n + 1, Valid: true}, lastStepOf(t, f, owner.ID))
}

func TestAcceptTOTPStep_RefusesWhenTheSecretChanged(t *testing.T) {
	f := newKeyFixture(t)
	owner := f.person(user.RoleStaff)
	f.seedAccount(owner, true)
	secret := f.totpSecret(owner)

	ok, err := f.store.AcceptTOTPStep(f.ctx, owner.ID, secret+"-rotated", 100)
	require.NoError(t, err)
	require.False(t, ok, "a code checked against a secret the account no longer holds")
	require.False(t, lastStepOf(t, f, owner.ID).Valid, "the column is unchanged")
}

func TestAcceptTOTPStep_ClearsTheAttemptCount(t *testing.T) {
	f := newKeyFixture(t)
	owner := f.person(user.RoleStaff)
	f.seedAccount(owner, true)
	secret := f.totpSecret(owner)

	for range 2 {
		_, _, err := f.store.ClaimMFAAttempt(f.ctx, owner.ID, user.MFAMaxFailedAttempts, user.MFALockDuration, user.MFAMaxLockDuration)
		require.NoError(t, err)
	}
	_, err := f.tx.Exec(`UPDATE users SET mfa_lock_count = 3 WHERE id = $1`, owner.ID)
	require.NoError(t, err)
	ok, err := f.store.AcceptTOTPStep(f.ctx, owner.ID, secret, 100)
	require.NoError(t, err)
	require.True(t, ok)

	attempts, locked := testutil.UserMFALock(t, f.tx, owner.ID)
	require.Zero(t, attempts)
	require.Nil(t, locked)
	var locks int
	require.NoError(t, f.tx.QueryRow(`SELECT mfa_lock_count FROM users WHERE id = $1`, owner.ID).Scan(&locks))
	require.Zero(t, locks, "the next lock would not start at the first length")
}

func TestClearFactors_ForgetsTheLastTOTPStep(t *testing.T) {
	f := newKeyFixture(t)
	owner := f.person(user.RoleStaff)
	f.seedAccount(owner, true)
	ok, err := f.store.AcceptTOTPStep(f.ctx, owner.ID, f.totpSecret(owner), 100)
	require.NoError(t, err)
	require.True(t, ok)

	_, err = f.store.ClearFactors(f.ctx, owner.ID, nil, user.ConnReasonMFAReset)
	require.NoError(t, err)
	require.False(t, lastStepOf(t, f, owner.ID).Valid, "a reset forgets the step")
}

// The step a confirmed enrolment matched is written with the secret, both for
// a first factor and for a replacement.
func TestSetSessionMFA_RecordsTheConfirmedStep(t *testing.T) {
	t.Run("first factor", func(t *testing.T) {
		f := newKeyFixture(t)
		owner := f.person(user.RoleStaff)
		caller := f.sessionOf(owner, auth.SessionData{UserID: owner.ID, Role: owner.Role, MFAPassed: true, ProvedWith: "password"})
		adopted, _, err := f.store.SetSessionMFA(f.ctx, owner.ID, "FIRST-SECRET", 100, f.epochOf(owner), false, caller, user.FactorChangeEnds{})
		require.NoError(t, err)
		require.True(t, adopted)
		require.Equal(t, sql.NullInt64{Int64: 100, Valid: true}, lastStepOf(t, f, owner.ID))
	})
	t.Run("replacement", func(t *testing.T) {
		f := newKeyFixture(t)
		owner := f.person(user.RoleStaff)
		fp := f.seedAccount(owner, true)
		caller := f.sessionOf(owner, verified(owner, "totp:"+fp))
		adopted, _, err := f.store.SetSessionMFA(f.ctx, owner.ID, "NEW-TOTP-SECRET", 200, f.epochOf(owner), true, caller, user.FactorChangeEnds{})
		require.NoError(t, err)
		require.True(t, adopted)
		require.Equal(t, sql.NullInt64{Int64: 200, Valid: true}, lastStepOf(t, f, owner.ID))
	})
}

// A sealed secret is compared by its fingerprint, not by the stored value: the
// column holds ciphertext, and the service checks a code against the plaintext
// that GetByID reveals. A code proved with the sealed secret is accepted once,
// and its replay is refused.
func TestVerifyMFACodeSecret_SealedSecretAcceptsOnceAndRefusesReplay(t *testing.T) {
	f := newKeyFixture(t)
	owner := f.person(user.RoleStaff)
	key, err := totp.Generate(totp.GenerateOpts{Issuer: "go-help-desk", AccountName: "sealed@test.local"})
	require.NoError(t, err)
	secret := key.Secret()
	testutil.SetUserTOTP(t, f.tx, testAtRestKey(), owner.ID, secret, true)

	var stored string
	require.NoError(t, f.tx.QueryRowContext(f.ctx, `SELECT mfa_secret FROM users WHERE id = $1`, owner.ID).Scan(&stored))
	require.NotEqual(t, secret, stored, "the column holds the sealed value, not the secret")

	got, err := f.store.GetByID(f.ctx, owner.ID)
	require.NoError(t, err)
	require.Equal(t, secret, got.MFASecret, "the store reveals the plaintext the code is checked against")

	code, err := totp.GenerateCode(secret, time.Now())
	require.NoError(t, err)
	revealed, err := f.svc.VerifyMFACodeSecret(f.ctx, owner.ID, code)
	require.NoError(t, err, "the first use of a code proved with a sealed secret is accepted")
	require.Equal(t, secret, revealed)

	_, err = f.svc.VerifyMFACodeSecret(f.ctx, owner.ID, code)
	require.ErrorIs(t, err, user.ErrMFACodeUsed, "the replay of the same code is refused")
}
