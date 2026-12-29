package main

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"testing"

	"github.com/stretchr/testify/require"
)

// A window that cannot be read closes nothing: guessing 7 days would close
// tickets that a longer window still keeps open to their requesters.
func TestAutoCloseTick_AnUnreadableWindowClosesNothing(t *testing.T) {
	var logs bytes.Buffer
	autoCloseTick(context.Background(), slog.New(slog.NewTextHandler(&logs, nil)),
		func(context.Context) (int, error) { return 0, errors.New("connection reset") },
		func(context.Context, int, int) (int, error) {
			t.Fatal("the sweep ran without a window")
			return 0, nil
		})
	require.Contains(t, logs.String(), "skipping this auto-close tick")
	require.Contains(t, logs.String(), "connection reset")
}

func TestAutoCloseTick_ClosesWithTheWindowReadNow(t *testing.T) {
	var gotDays, gotLimit int
	autoCloseTick(context.Background(), discardLogger(),
		func(context.Context) (int, error) { return 30, nil },
		func(_ context.Context, days, limit int) (int, error) {
			gotDays, gotLimit = days, limit
			return 0, nil
		})
	require.Equal(t, 30, gotDays)
	require.Equal(t, autoCloseBatch, gotLimit)
}
