package main

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// The hourly housekeeping removes Idempotency-Key rows past their 24 hours. It
// reports what it removed, and a failure is logged and does not stop what runs
// after it (the caller goes on to the session sweep either way).
func TestHousekeeping_SweepsIdempotencyKeysAndAFailureDoesNotStopTheRest(t *testing.T) {
	cases := []struct {
		name    string
		n       int64
		err     error
		wantLog []string
		wantNot []string
	}{
		{"it says what it removed", 12, nil, []string{"swept expired idempotency keys", "count=12"}, []string{"failed"}},
		{"it says nothing when there was nothing", 0, nil, nil, []string{"swept", "failed"}},
		{"a failure is a warning with what was removed before it", 5, errors.New("boom"),
			[]string{"sweeping expired idempotency keys failed", "removed=5", "boom"}, []string{"swept expired"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var logs syncBuffer
			lg := slog.New(slog.NewTextHandler(&logs, nil))
			calls := 0
			require.NotPanics(t, func() {
				sweepIdempotencyKeys(context.Background(), lg, func(context.Context) (int64, error) {
					calls++
					return tc.n, tc.err
				})
			})
			require.Equal(t, 1, calls)
			for _, want := range tc.wantLog {
				require.Contains(t, logs.String(), want)
			}
			for _, not := range tc.wantNot {
				require.False(t, strings.Contains(logs.String(), not), "log has %q: %s", not, logs.String())
			}
		})
	}
}
