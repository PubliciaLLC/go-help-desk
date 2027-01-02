package user_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

func issueFixture(t *testing.T) (*fakeUserStore, *user.Service, user.User) {
	t.Helper()
	store := newFakeUserStore()
	u := user.User{ID: uuid.New(), Email: "new@example.com", Role: user.RoleUser, FirstPasswordAllowed: true}
	store.seed(u)
	return store, user.NewService(store, testCeiling, user.WithBcryptCost(4)), u
}

// The password is mailed, then stored: the hash is of what was mailed and the
// expiry is the one the mail gave, 14 days on, in UTC, to the minute (#876).
func TestIssueTemporaryPassword_MailsThenStoresTheSameThing(t *testing.T) {
	store, svc, u := issueFixture(t)
	var password string
	var expires time.Time
	before := time.Now()
	require.NoError(t, svc.IssueTemporaryPassword(context.Background(), u, func(_ context.Context, p string, at time.Time) error {
		require.Empty(t, store.byID[u.ID].PasswordHash, "nothing is stored before the mail has gone")
		password, expires = p, at
		return nil
	}))
	got := store.byID[u.ID]
	require.Len(t, password, user.GeneratedPasswordLength)
	require.NoError(t, bcrypt.CompareHashAndPassword([]byte(got.PasswordHash), []byte(password)))
	require.True(t, got.MustChangePassword)
	require.False(t, got.FirstPasswordAllowed)
	require.Equal(t, expires, *got.TemporaryPasswordExpiresAt)
	require.Equal(t, time.UTC, expires.Location())
	require.Zero(t, expires.Second())
	require.Zero(t, expires.Nanosecond())
	require.WithinDuration(t, before.Add(14*24*time.Hour), expires, 2*time.Minute)

	require.Len(t, store.issued, 1)
	e := store.issued[0]
	require.Equal(t, "temporary_password_issued", e.Action)
	require.Equal(t, u.ID, e.EntityID)
	require.Nil(t, e.ActorID)
	for _, v := range e.After {
		require.NotContains(t, v, password)
	}
}

// Every attempt is a new password.
func TestIssueTemporaryPassword_ANewPasswordEachTime(t *testing.T) {
	store, svc, u := issueFixture(t)
	var seen []string
	for range 2 {
		store.seed(u) // still waiting, as after a send whose write failed
		require.NoError(t, svc.IssueTemporaryPassword(context.Background(), u, func(_ context.Context, p string, _ time.Time) error {
			seen = append(seen, p)
			return nil
		}))
	}
	require.NotEqual(t, seen[0], seen[1])
}

// A send that fails stores nothing, and its error cannot carry the password: a
// relay may quote the message back. What the error is stays testable.
func TestIssueTemporaryPassword_AFailedSendStoresNothingAndHidesThePassword(t *testing.T) {
	store, svc, u := issueFixture(t)
	relay := errors.New("554 refused")
	var password string
	err := svc.IssueTemporaryPassword(context.Background(), u, func(_ context.Context, p string, _ time.Time) error {
		password = p
		return errors.Join(relay, errors.New("message was: "+p))
	})
	require.ErrorIs(t, err, relay)
	require.NotContains(t, err.Error(), password)
	require.Nil(t, errors.Unwrap(err), "unwrapping would give the unredacted text back")
	require.Empty(t, store.byID[u.ID].PasswordHash)
	require.Empty(t, store.issued)
}

// The account moved on while the mail was being sent: the caller is told, so
// that it reads the account again.
func TestIssueTemporaryPassword_AnAccountThatChangedIsAnError(t *testing.T) {
	store, svc, u := issueFixture(t)
	err := svc.IssueTemporaryPassword(context.Background(), u, func(context.Context, string, time.Time) error {
		changed := store.byID[u.ID]
		changed.FirstPasswordAllowed = false
		store.seed(changed)
		return nil
	})
	require.Error(t, err)
	require.Empty(t, store.byID[u.ID].PasswordHash)
}

func seedTemporary(t *testing.T, store *fakeUserStore, role user.Role, expires time.Time) user.User {
	t.Helper()
	u := seedWithCost(t, store, strings.ToLower(uuid.NewString())+"@example.com", "temporary-pass", 4)
	u.Role, u.MustChangePassword, u.TemporaryPasswordExpiresAt = role, true, &expires
	store.seed(u)
	return u
}

// After the expiry the right password is refused, for administrators too (the
// console's unlock is their way back). A wrong one learns nothing.
func TestVerifyPasswordForSignIn_TemporaryPasswordExpiry(t *testing.T) {
	for _, role := range []user.Role{user.RoleUser, user.RoleStaff, user.RoleAdmin} {
		t.Run(string(role), func(t *testing.T) {
			store := newFakeUserStore()
			svc := user.NewService(store, testCeiling, user.WithBcryptCost(4))
			live := seedTemporary(t, store, role, time.Now().Add(time.Hour))
			dead := seedTemporary(t, store, role, time.Now().Add(-time.Second))
			ctx := context.Background()

			got, err := svc.VerifyPasswordForSignIn(ctx, user.SignInClient{}, live.Email, "temporary-pass", false)
			require.NoError(t, err)
			require.True(t, got.MustChangePassword)

			got, err = svc.VerifyPasswordForSignIn(ctx, user.SignInClient{}, dead.Email, "temporary-pass", false)
			require.ErrorIs(t, err, user.ErrTemporaryPasswordExpired)
			require.Equal(t, dead.ID, got.ID, "the caller mails the link to this account")

			_, err = svc.VerifyPasswordForSignIn(ctx, user.SignInClient{}, dead.Email, "wrong", false)
			require.ErrorIs(t, err, user.ErrInvalidCredentials)

			// A signed-in person proving the password they are about to change
			// is not signing in.
			_, err = svc.VerifyPassword(ctx, dead.Email, "temporary-pass")
			require.NoError(t, err)
		})
	}
}

// The SAML rule is answered first, as for an old hash (S-19).
func TestVerifyPasswordForSignIn_SAMLRefusalComesBeforeTemporaryExpiry(t *testing.T) {
	store := newFakeUserStore()
	svc := user.NewService(store, testCeiling, user.WithBcryptCost(4))
	dead := seedTemporary(t, store, user.RoleUser, time.Now().Add(-time.Hour))
	_, err := svc.VerifyPasswordForSignIn(context.Background(), user.SignInClient{}, dead.Email, "temporary-pass", true)
	require.ErrorIs(t, err, user.ErrLocalAuthNotAllowed)
}
