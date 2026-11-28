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

	f := &fakeCleaner{}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		runConnectionCleanup(ctx, slog.New(slog.NewTextHandler(&syncBuffer{}, nil)), 5*time.Millisecond, f)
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
	go runConnectionCleanup(ctx, slog.New(slog.NewTextHandler(&logs, nil)), 5*time.Millisecond, f)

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
	go runConnectionCleanup(ctx, slog.New(slog.NewTextHandler(&logs, nil)), 5*time.Millisecond, f)
	require.Eventually(t, func() bool { return strings.Contains(logs.String(), "lone failure") }, 5*time.Second, time.Millisecond)
}
