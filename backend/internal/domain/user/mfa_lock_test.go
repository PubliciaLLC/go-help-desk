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
		{"clocks disagree", user.MFALockDuration + time.Hour, user.MFALockDuration, user.MFALockDuration},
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
