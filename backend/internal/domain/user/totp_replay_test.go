package user_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/pquerna/otp/totp"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// S-21: a TOTP code is accepted once. These tests pin the steps the service
// records and refuses, against the fake store, whose AcceptTOTPStep has the
// query's conditions.

func newReplayAccount(t *testing.T, store *fakeUserStore, secret string) uuid.UUID {
	t.Helper()
	id := uuid.New()
	store.seed(user.User{ID: id, Email: "a@test.local", MFAEnabled: true, MFASecret: secret})
	return id
}

func codeAtStep(t *testing.T, secret string, step int64) string {
	t.Helper()
	c, err := totp.GenerateCode(secret, time.Unix(step*30, 0))
	require.NoError(t, err)
	return c
}

func newTOTPSecret(t *testing.T) string {
	t.Helper()
	key, err := totp.Generate(totp.GenerateOpts{Issuer: "t", AccountName: "a@test.local"})
	require.NoError(t, err)
	return key.Secret()
}

func TestVerifyMFACodeSecret_ACodeIsAcceptedOnce(t *testing.T) {
	ctx := context.Background()
	secret := newTOTPSecret(t)
	store := newFakeUserStore()
	id := newReplayAccount(t, store, secret)
	now := time.Unix(1_900_000_000, 0)
	svc := user.NewService(store, testCeiling)
	user.SetClock(svc, func() time.Time { return now })
	code := codeAtStep(t, secret, now.Unix()/30)

	got, err := svc.VerifyMFACodeSecret(ctx, id, code)
	require.NoError(t, err)
	require.Equal(t, secret, got)

	_, err = svc.VerifyMFACodeSecret(ctx, id, code)
	require.ErrorIs(t, err, user.ErrMFACodeUsed)
}

func TestVerifyMFACodeSecret_AnEarlierStepAfterALaterOneIsRefused(t *testing.T) {
	ctx := context.Background()
	secret := newTOTPSecret(t)
	store := newFakeUserStore()
	id := newReplayAccount(t, store, secret)
	now := time.Unix(1_900_000_000, 0)
	n := now.Unix() / 30
	svc := user.NewService(store, testCeiling)
	user.SetClock(svc, func() time.Time { return now })

	// The device is one step fast: its code for N+1 is accepted at server step N.
	_, err := svc.VerifyMFACodeSecret(ctx, id, codeAtStep(t, secret, n+1))
	require.NoError(t, err)
	// The code for N is then an earlier step than the one recorded.
	_, err = svc.VerifyMFACodeSecret(ctx, id, codeAtStep(t, secret, n))
	require.ErrorIs(t, err, user.ErrMFACodeUsed)
}

func TestVerifyMFACodeSecret_TheNextStepIsAccepted(t *testing.T) {
	ctx := context.Background()
	secret := newTOTPSecret(t)
	store := newFakeUserStore()
	id := newReplayAccount(t, store, secret)
	clock := time.Unix(1_900_000_000, 0)
	n := clock.Unix() / 30
	svc := user.NewService(store, testCeiling)
	user.SetClock(svc, func() time.Time { return clock })

	_, err := svc.VerifyMFACodeSecret(ctx, id, codeAtStep(t, secret, n))
	require.NoError(t, err)

	clock = clock.Add(30 * time.Second)
	_, err = svc.VerifyMFACodeSecret(ctx, id, codeAtStep(t, secret, n+1))
	require.NoError(t, err)
}

func TestVerifyMFACodeSecret_AWrongCodeIsInvalidNotUsed(t *testing.T) {
	ctx := context.Background()
	secret := newTOTPSecret(t)
	store := newFakeUserStore()
	id := newReplayAccount(t, store, secret)
	now := time.Unix(1_900_000_000, 0)
	svc := user.NewService(store, testCeiling)
	user.SetClock(svc, func() time.Time { return now })

	_, err := svc.VerifyMFACodeSecret(ctx, id, "000000")
	require.ErrorIs(t, err, user.ErrMFAInvalidCode)
	require.NotErrorIs(t, err, user.ErrMFACodeUsed)
}

func TestConfirmMFAEnrollmentChange_RecordsTheStepItMatched(t *testing.T) {
	ctx := context.Background()
	secret := newTOTPSecret(t)
	store := newFakeUserStore()
	id := uuid.New()
	store.seed(user.User{ID: id, Email: "a@test.local"})
	now := time.Unix(1_900_000_000, 0)
	n := now.Unix() / 30
	svc := user.NewService(store, testCeiling)
	user.SetClock(svc, func() time.Time { return now })

	// The code is for the next step, so the matched step is N+1, not the server's N.
	_, err := svc.ConfirmMFAEnrollmentChange(ctx, id, secret, codeAtStep(t, secret, n+1), false, 0, "", user.FactorChangeEnds{})
	require.NoError(t, err)
	require.NotNil(t, store.lastStep[id])
	require.Equal(t, n+1, *store.lastStep[id])
}

func TestConfirmMFAEnrollmentChange_IgnoresTheOldSecretsStep(t *testing.T) {
	ctx := context.Background()
	oldSecret := newTOTPSecret(t)
	newSecret := newTOTPSecret(t)
	store := newFakeUserStore()
	id := newReplayAccount(t, store, oldSecret)
	now := time.Unix(1_900_000_000, 0)
	n := now.Unix() / 30
	store.lastStep[id] = &n // the old authenticator's code was accepted at step N
	svc := user.NewService(store, testCeiling)
	user.SetClock(svc, func() time.Time { return now })

	// Rotation: the person confirms the new authenticator in the same step.
	_, err := svc.ConfirmMFAEnrollmentChange(ctx, id, newSecret, codeAtStep(t, newSecret, n), true, 0, "", user.FactorChangeEnds{})
	require.NoError(t, err)
}
