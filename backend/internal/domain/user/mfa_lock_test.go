package user_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// A refusal by the second-factor lock reports the time left on the lock, not the
// lock's whole length.
func TestClaimMFAAttempt_ReportsTheTimeLeftOnTheLock(t *testing.T) {
	cases := []struct {
		name     string
		lockEnds time.Duration // from now
		min, max time.Duration
	}{
		{"part way through", 100 * time.Second, 99 * time.Second, 100 * time.Second},
		{"almost over", 2 * time.Second, time.Second, 2 * time.Second},
		{"clocks disagree", user.MFAMaxLockDuration + time.Hour, user.MFAMaxLockDuration, user.MFAMaxLockDuration},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store := newFakeUserStore()
			svc := user.NewService(store, testCeiling)
			id := uuid.New()
			until := time.Now().Add(tc.lockEnds)
			store.mfaLocks[id] = &until
			store.mfaFailures[id] = user.MFAMaxFailedAttempts

			err := svc.ClaimMFAAttempt(context.Background(), id)
			require.ErrorIs(t, err, user.ErrMFALocked)
			var locked *user.MFALockedError
			require.ErrorAs(t, err, &locked)
			require.GreaterOrEqual(t, locked.RetryAfter, tc.min)
			require.LessOrEqual(t, locked.RetryAfter, tc.max)
		})
	}
}

// Each lock is twice as long as the one before it, up to an hour, and a correct
// code starts over.
func TestClaimMFAAttempt_TheLockGrows(t *testing.T) {
	ctx := context.Background()
	store := newFakeUserStore()
	svc := user.NewService(store, testCeiling)
	id := uuid.New()
	lock := func() time.Duration {
		t.Helper()
		for i := range user.MFAMaxFailedAttempts {
			require.NoError(t, svc.ClaimMFAAttempt(ctx, id), "attempt %d", i+1)
		}
		var locked *user.MFALockedError
		require.ErrorAs(t, svc.ClaimMFAAttempt(ctx, id), &locked)
		return locked.RetryAfter
	}
	for i, want := range []time.Duration{15 * time.Minute, 30 * time.Minute, time.Hour, time.Hour} {
		require.InDelta(t, want.Seconds(), lock().Seconds(), 5, "lock %d", i+1)
		past := time.Now().Add(-time.Second)
		store.mfaLocks[id] = &past
	}
	require.NoError(t, svc.ClearMFAFailures(ctx, id))
	require.InDelta(t, (15 * time.Minute).Seconds(), lock().Seconds(), 5)
}
