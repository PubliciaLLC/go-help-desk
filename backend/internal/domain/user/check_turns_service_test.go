package user_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// With every sign-in turn taken, the sign-in form answers ErrBusy for an address
// with an account and one without, reading neither, and a signed-in person can
// still prove their password.
func TestVerifyPassword_SignInsDoNotTakeTheSignedInTurns(t *testing.T) {
	store := newFakeUserStore()
	u := seedWithCost(t, store, "ada@example.com", "correct horse", 4)
	svc := user.NewService(store, testCeiling, user.WithBcryptCost(4))
	free := svc.HoldSignInTurns()

	for _, email := range []string{u.Email, "nobody@example.com"} {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
		_, err := svc.VerifyPasswordForSignIn(ctx, user.SignInClient{}, email, "correct horse", false)
		cancel()
		require.ErrorIs(t, err, context.DeadlineExceeded)
	}
	_, err := svc.VerifyPassword(context.Background(), u.Email, "correct horse")
	require.NoError(t, err)

	free()
	_, err = svc.VerifyPasswordForSignIn(context.Background(), user.SignInClient{}, u.Email, "correct horse", false)
	require.NoError(t, err)
}

func TestVerifyPassword_RehashWriteHasADeadline(t *testing.T) {
	store := newFakeUserStore()
	u := seedWithCost(t, store, "late@example.com", "correct horse", 4)
	svc := user.NewService(store, testCeiling, user.WithBcryptCost(5))
	_, err := svc.VerifyPassword(context.Background(), u.Email, "correct horse")
	require.NoError(t, err)
	require.True(t, store.rehashHadDeadline)
}
