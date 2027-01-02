package user_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// fixedExpiry is a PasswordExpiry with a deadline chosen by the test.
type fixedExpiry struct {
	deadline time.Time
	ok       bool
}

func (f fixedExpiry) PasswordRehashDeadline(context.Context) (time.Time, bool) {
	return f.deadline, f.ok
}

func pastDeadline() fixedExpiry   { return fixedExpiry{deadline: time.Now().Add(-time.Hour), ok: true} }
func futureDeadline() fixedExpiry { return fixedExpiry{deadline: time.Now().Add(time.Hour), ok: true} }

// seedAdminWithCost is seedWithCost for an administrator.
func seedAdminWithCost(t *testing.T, store *fakeUserStore, email, password string, cost int) user.User {
	t.Helper()
	u := seedWithCost(t, store, email, password, cost)
	u.Role = user.RoleAdmin
	store.seed(u)
	return u
}

func TestVerifyPasswordForSignIn_BeforeDeadlineRehashes(t *testing.T) {
	store := newFakeUserStore()
	u := seedWithCost(t, store, "old@example.com", "correct horse", 4)
	svc := user.NewService(store, testCeiling, user.WithBcryptCost(6), user.WithPasswordExpiry(futureDeadline()))

	_, err := svc.VerifyPasswordForSignIn(context.Background(), user.SignInClient{}, u.Email, "correct horse", false)
	require.NoError(t, err)
	require.Equal(t, 6, storedCost(t, store, u.ID))
}

func TestVerifyPasswordForSignIn_AfterDeadlineRefusesOldHash(t *testing.T) {
	store := newFakeUserStore()
	u := seedWithCost(t, store, "old@example.com", "correct horse", 4)
	svc := user.NewService(store, testCeiling, user.WithBcryptCost(6), user.WithPasswordExpiry(pastDeadline()))

	got, err := svc.VerifyPasswordForSignIn(context.Background(), user.SignInClient{}, u.Email, "correct horse", false)
	require.ErrorIs(t, err, user.ErrPasswordResetRequired)
	require.Equal(t, u.ID, got.ID, "the account is returned with the refusal so the caller can apply its own sign-in rules first")
	require.Zero(t, store.rehashCalls, "a refused sign-in must not quietly upgrade the hash")
	require.Equal(t, 4, storedCost(t, store, u.ID))
}

func TestVerifyPasswordForSignIn_AfterDeadlineWrongPasswordIsStillInvalidCredentials(t *testing.T) {
	store := newFakeUserStore()
	u := seedWithCost(t, store, "old@example.com", "correct horse", 4)
	svc := user.NewService(store, testCeiling, user.WithBcryptCost(6), user.WithPasswordExpiry(pastDeadline()))

	_, err := svc.VerifyPasswordForSignIn(context.Background(), user.SignInClient{}, u.Email, "wrong", false)
	require.Error(t, err)
	require.NotErrorIs(t, err, user.ErrPasswordResetRequired,
		"the reset message is only for someone who knows the password; a guesser must not learn the hash is old")
}

func TestVerifyPasswordForSignIn_AfterDeadlineCurrentCostSignsIn(t *testing.T) {
	store := newFakeUserStore()
	u := seedWithCost(t, store, "new@example.com", "correct horse", 6)
	svc := user.NewService(store, testCeiling, user.WithBcryptCost(6), user.WithPasswordExpiry(pastDeadline()))

	_, err := svc.VerifyPasswordForSignIn(context.Background(), user.SignInClient{}, u.Email, "correct horse", false)
	require.NoError(t, err)
}

// An account that signed in before the deadline was rehashed then, so it
// never meets the refusal.
func TestVerifyPasswordForSignIn_RehashedAccountIsUnaffectedAfterDeadline(t *testing.T) {
	store := newFakeUserStore()
	u := seedWithCost(t, store, "old@example.com", "correct horse", 4)
	ctx := context.Background()

	before := user.NewService(store, testCeiling, user.WithBcryptCost(6), user.WithPasswordExpiry(futureDeadline()))
	_, err := before.VerifyPasswordForSignIn(ctx, user.SignInClient{}, u.Email, "correct horse", false)
	require.NoError(t, err)

	after := user.NewService(store, testCeiling, user.WithBcryptCost(6), user.WithPasswordExpiry(pastDeadline()))
	_, err = after.VerifyPasswordForSignIn(ctx, user.SignInClient{}, u.Email, "correct horse", false)
	require.NoError(t, err)
}

// Erik changed the rule: every administrator is exempt, not only the last one.
// This replaces the tests for the last-administrator rule, including
// ...AdministratorIsRefusedWhenAnotherExists, which asserted the opposite.
func TestVerifyPasswordForSignIn_AllAdministratorsAreExempt(t *testing.T) {
	store := newFakeUserStore()
	a := seedAdminWithCost(t, store, "a@example.com", "correct horse", 4)
	b := seedAdminWithCost(t, store, "b@example.com", "correct horse", 4)
	svc := user.NewService(store, testCeiling, user.WithBcryptCost(6), user.WithPasswordExpiry(pastDeadline()))

	for _, u := range []user.User{a, b} {
		_, err := svc.VerifyPasswordForSignIn(context.Background(), user.SignInClient{}, u.Email, "correct horse", false)
		require.NoError(t, err, u.Email)
		require.Equal(t, 6, storedCost(t, store, u.ID), "an exempt administrator is rehashed as before")
	}
}

// Staff and requesters are still refused, even when administrators exist.
func TestVerifyPasswordForSignIn_StaffAndRequestersAreStillRefused(t *testing.T) {
	store := newFakeUserStore()
	seedAdminWithCost(t, store, "a@example.com", "correct horse", 4)
	for _, role := range []user.Role{user.RoleStaff, user.RoleUser} {
		u := seedWithCost(t, store, string(role)+"@example.com", "correct horse", 4)
		u.Role = role
		store.seed(u)
		svc := user.NewService(store, testCeiling, user.WithBcryptCost(6), user.WithPasswordExpiry(pastDeadline()))
		_, err := svc.VerifyPasswordForSignIn(context.Background(), user.SignInClient{}, u.Email, "correct horse", false)
		require.ErrorIs(t, err, user.ErrPasswordResetRequired, string(role))
	}
}

// No deadline recorded means no enforcement: failing closed would lock
// everyone out over a missing row.
func TestVerifyPasswordForSignIn_NoDeadlineNoRefusal(t *testing.T) {
	store := newFakeUserStore()
	u := seedWithCost(t, store, "old@example.com", "correct horse", 4)
	for name, svc := range map[string]*user.Service{
		"no policy":       user.NewService(store, testCeiling, user.WithBcryptCost(6)),
		"policy, no date": user.NewService(store, testCeiling, user.WithBcryptCost(6), user.WithPasswordExpiry(fixedExpiry{})),
	} {
		_, err := svc.VerifyPasswordForSignIn(context.Background(), user.SignInClient{}, u.Email, "correct horse", false)
		require.NoError(t, err, name)
	}
}

// VerifyPassword (used to confirm the current password while changing it)
// never refuses: changing the password is the cure.
func TestVerifyPassword_NeverRefusesForExpiry(t *testing.T) {
	store := newFakeUserStore()
	u := seedWithCost(t, store, "old@example.com", "correct horse", 4)
	svc := user.NewService(store, testCeiling, user.WithBcryptCost(6), user.WithPasswordExpiry(pastDeadline()))

	_, err := svc.VerifyPassword(context.Background(), u.Email, "correct horse")
	require.NoError(t, err)
}

// The refusal must spend the same bcrypt work as any wrong password, so it
// cannot tell a stranger anything the failure paths do not (#475).
func TestVerifyPasswordForSignIn_RefusalSpendsTheSameWorkAsAWrongPassword(t *testing.T) {
	const target = 6
	store := newFakeUserStore()
	seedWithCost(t, store, "old@example.com", "correct horse", 4)

	svc := user.NewService(store, testCeiling, user.WithBcryptCost(target), user.WithPasswordExpiry(pastDeadline()))
	var work int
	user.SetCompareHook(svc, func(hash, plain []byte) error {
		if c, err := bcrypt.Cost(hash); err == nil {
			work += 1 << c
		}
		return bcrypt.CompareHashAndPassword(hash, plain)
	})

	work = 0
	_, err := svc.VerifyPasswordForSignIn(context.Background(), user.SignInClient{}, "old@example.com", "wrong guess", false)
	require.Error(t, err)
	wrong := work

	work = 0
	_, err = svc.VerifyPasswordForSignIn(context.Background(), user.SignInClient{}, "nobody@example.com", "wrong guess", false)
	require.Error(t, err)
	unknown := work

	work = 0
	_, err = svc.VerifyPasswordForSignIn(context.Background(), user.SignInClient{}, "old@example.com", "correct horse", false)
	require.ErrorIs(t, err, user.ErrPasswordResetRequired)

	require.Equal(t, 1<<target, wrong)
	require.Equal(t, wrong, unknown)
	require.Equal(t, wrong, work, "the refusal must cost what a wrong password costs")
}

// A service account (#490) holds no password, so it can never meet the
// refusal; whatever is typed at it is plain invalid credentials, and the
// forced reset neither affects it nor opens a way in.
func TestVerifyPasswordForSignIn_ServiceAccountIsNeverAffected(t *testing.T) {
	store := newFakeUserStore()
	store.seed(user.User{ID: uuid.New(), Email: "oauth-1@service-account.invalid", DisplayName: "svc", Role: user.RoleStaff, ServiceAccount: true})
	svc := user.NewService(store, testCeiling, user.WithBcryptCost(6), user.WithPasswordExpiry(pastDeadline()))

	for _, pw := range []string{"anything", user.DummyPassword, ""} {
		_, err := svc.VerifyPasswordForSignIn(context.Background(), user.SignInClient{}, "oauth-1@service-account.invalid", pw, false)
		require.Error(t, err)
		require.NotErrorIs(t, err, user.ErrPasswordResetRequired)
	}
}

// Under saml_enabled a non-administrator cannot sign in with a password at
// all, so a right password for them is refused as ErrLocalAuthNotAllowed, which
// the caller answers as a wrong password (S-19). The rule is applied here, in
// the password check, before the hash is rehashed.
func TestVerifyPasswordForSignIn_SAMLRequiredRefusesARightPassword(t *testing.T) {
	store := newFakeUserStore()
	u := seedWithCost(t, store, "old@example.com", "correct horse", 4)
	svc := user.NewService(store, testCeiling, user.WithBcryptCost(6), user.WithPasswordExpiry(futureDeadline()))

	got, err := svc.VerifyPasswordForSignIn(context.Background(), user.SignInClient{}, u.Email, "correct horse", true)
	require.ErrorIs(t, err, user.ErrLocalAuthNotAllowed)
	require.Equal(t, u.ID, got.ID, "the account is returned with the refusal, for the caller's log")
	require.Zero(t, store.rehashCalls, "a refused sign-in must not rehash the hash")
	require.Equal(t, 4, storedCost(t, store, u.ID))
}

// The refusal must spend what a wrong password spends, so a right password for
// a SAML-only account takes the same time as a wrong one or an unknown address.
func TestVerifyPasswordForSignIn_SAMLRefusalSpendsTheSameWorkAsAWrongPassword(t *testing.T) {
	const target = 6
	store := newFakeUserStore()
	seedWithCost(t, store, "old@example.com", "correct horse", 4)

	svc := user.NewService(store, testCeiling, user.WithBcryptCost(target), user.WithPasswordExpiry(futureDeadline()))
	var work int
	user.SetCompareHook(svc, func(hash, plain []byte) error {
		if c, err := bcrypt.Cost(hash); err == nil {
			work += 1 << c
		}
		return bcrypt.CompareHashAndPassword(hash, plain)
	})

	work = 0
	_, err := svc.VerifyPasswordForSignIn(context.Background(), user.SignInClient{}, "old@example.com", "wrong guess", true)
	require.Error(t, err)
	wrong := work

	work = 0
	_, err = svc.VerifyPasswordForSignIn(context.Background(), user.SignInClient{}, "nobody@example.com", "wrong guess", true)
	require.Error(t, err)
	unknown := work

	work = 0
	_, err = svc.VerifyPasswordForSignIn(context.Background(), user.SignInClient{}, "old@example.com", "correct horse", true)
	require.ErrorIs(t, err, user.ErrLocalAuthNotAllowed)

	require.Equal(t, 1<<target, wrong)
	require.Equal(t, wrong, unknown)
	require.Equal(t, wrong, work, "the SAML refusal must cost what a wrong password costs")
}

// The SAML refusal comes before the reset refusal: a non-administrator under
// SAML is never told to reset a password they cannot use.
func TestVerifyPasswordForSignIn_SAMLRefusalComesBeforeTheResetRefusal(t *testing.T) {
	store := newFakeUserStore()
	seedWithCost(t, store, "old@example.com", "correct horse", 4)
	svc := user.NewService(store, testCeiling, user.WithBcryptCost(6), user.WithPasswordExpiry(pastDeadline()))

	_, err := svc.VerifyPasswordForSignIn(context.Background(), user.SignInClient{}, "old@example.com", "correct horse", true)
	require.ErrorIs(t, err, user.ErrLocalAuthNotAllowed)
	require.NotErrorIs(t, err, user.ErrPasswordResetRequired)
}

// Administrators keep signing in by password under SAML (MaySignInWithoutSAML).
func TestVerifyPasswordForSignIn_SAMLRequiredAdministratorSignsIn(t *testing.T) {
	store := newFakeUserStore()
	seedAdminWithCost(t, store, "admin@example.com", "correct horse", 4)
	svc := user.NewService(store, testCeiling, user.WithBcryptCost(6), user.WithPasswordExpiry(futureDeadline()))

	_, err := svc.VerifyPasswordForSignIn(context.Background(), user.SignInClient{}, "admin@example.com", "correct horse", true)
	require.NoError(t, err)
}

// VerifyPassword (password change, step-up) never applies the SAML rule: it is
// not an anonymous sign-in.
func TestVerifyPassword_NeverAppliesTheSAMLRule(t *testing.T) {
	store := newFakeUserStore()
	seedWithCost(t, store, "staff@example.com", "correct horse", 6)
	svc := user.NewService(store, testCeiling, user.WithBcryptCost(6))

	_, err := svc.VerifyPassword(context.Background(), "staff@example.com", "correct horse")
	require.NoError(t, err)
}

// A store that faults on every address lookup, and records that one was made.
type faultingLookupStore struct {
	*fakeUserStore
	looked bool
}

func (f *faultingLookupStore) GetByEmail(context.Context, string) (user.User, error) {
	f.looked = true
	return user.User{}, errors.New("store fault")
}

// An address with a NUL byte cannot be an account, so it is a miss (ErrNotFound)
// and never a fault reading the account, and the store is not asked for it.
func TestVerifyPasswordForSignIn_NULInAddressIsAMissNotAFault(t *testing.T) {
	store := &faultingLookupStore{fakeUserStore: newFakeUserStore()}
	svc := user.NewService(store, testCeiling, user.WithBcryptCost(6))

	_, err := svc.VerifyPasswordForSignIn(context.Background(), user.SignInClient{}, "staff\x00@example.com", "correct horse", false)
	require.ErrorIs(t, err, user.ErrNotFound)
	require.False(t, store.looked, "the store is not asked for an address it cannot hold")
}
