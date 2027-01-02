package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type fakeCleaner struct {
	mu    sync.Mutex
	calls int
	err   error
}

func (f *fakeCleaner) Cleanup(context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	return f.err
}

func (f *fakeCleaner) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

// syncBuffer is a log sink the goroutine and the test can share.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

func TestConnectionCleanup_RunsPeriodicallyAndStopsWithContext(t *testing.T) {
	require.Equal(t, 10*time.Minute, connectionCleanupEvery)
	require.Equal(t, 2*time.Minute, connectionCleanupTimeout)

	f := &fakeCleaner{}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		runConnectionCleanup(ctx, slog.New(slog.NewTextHandler(&syncBuffer{}, nil)), 5*time.Millisecond, time.Minute, f)
		close(done)
	}()
	require.Eventually(t, func() bool { return f.count() >= 3 }, 5*time.Second, time.Millisecond)
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the cleanup goroutine did not stop with its context")
	}
	n := f.count()
	time.Sleep(30 * time.Millisecond)
	require.Equal(t, n, f.count(), "no run after the context ended")
}

// Each statement's failure is its own WARN, and the loop goes on.
func TestConnectionCleanup_LogsEachWrappedError(t *testing.T) {
	f := &fakeCleaner{err: errors.Join(
		fmt.Errorf("cleaning up tokens: %w", errors.New("boom one")),
		fmt.Errorf("cleaning up clients: %w", errors.New("boom two")),
	)}
	var logs syncBuffer
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go runConnectionCleanup(ctx, slog.New(slog.NewTextHandler(&logs, nil)), 5*time.Millisecond, time.Minute, f)

	require.Eventually(t, func() bool { return f.count() >= 2 }, 5*time.Second, time.Millisecond, "it kept running after a failure")
	cancel()
	out := logs.String()
	lines := 0
	for _, l := range strings.Split(out, "\n") {
		if strings.Contains(l, "level=WARN") && strings.Contains(l, "boom one") {
			require.NotContains(t, l, "boom two", "one line per wrapped error")
			lines++
		}
	}
	require.GreaterOrEqual(t, lines, 1)
	require.Contains(t, out, "cleaning up clients: boom two")
}

func TestConnectionCleanup_SingleErrorIsLoggedToo(t *testing.T) {
	f := &fakeCleaner{err: errors.New("lone failure")}
	var logs syncBuffer
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go runConnectionCleanup(ctx, slog.New(slog.NewTextHandler(&logs, nil)), 5*time.Millisecond, time.Minute, f)
	require.Eventually(t, func() bool { return strings.Contains(logs.String(), "lone failure") }, 5*time.Second, time.Millisecond)
}

// blockingCleaner is a Cleanup that hangs until its context ends, as a database
// statement that never returns would, and records why it ended.
type blockingCleaner struct {
	mu   sync.Mutex
	ends []error
}

func (b *blockingCleaner) Cleanup(ctx context.Context) error {
	<-ctx.Done()
	b.mu.Lock()
	b.ends = append(b.ends, ctx.Err())
	b.mu.Unlock()
	return ctx.Err()
}

func (b *blockingCleaner) endings() []error {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]error(nil), b.ends...)
}

// One hung pass must not stop the housekeeping for good: every run has a
// deadline of its own, so the next tick still happens.
func TestConnectionCleanup_EachRunHasADeadline(t *testing.T) {
	b := &blockingCleaner{}
	var logs syncBuffer
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go runConnectionCleanup(ctx, slog.New(slog.NewTextHandler(&logs, nil)), 5*time.Millisecond, 20*time.Millisecond, b)

	require.Eventually(t, func() bool { return len(b.endings()) >= 2 }, 5*time.Second, time.Millisecond,
		"a pass that hangs is cut off, and the loop runs again")
	for _, err := range b.endings() {
		require.ErrorIs(t, err, context.DeadlineExceeded, "it ended by its deadline, not by the parent context")
	}
	cancel()
	require.Contains(t, logs.String(), "level=WARN", "the timeout is reported")
}
