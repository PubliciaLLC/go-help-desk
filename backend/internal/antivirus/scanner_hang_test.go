package antivirus

import (
	"context"
	"io"
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// silentScanner accepts, reads everything and never answers.
func silentScanner(t *testing.T) *Scanner {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			// Closing on the client's EOF keeps the peer silent until then.
			go func() {
				_, _ = io.Copy(io.Discard, conn)
				_ = conn.Close()
			}()
		}
	}()
	return New("tcp://" + ln.Addr().String())
}

// within fails on a timer, so a missing deadline fails the test rather than
// hanging the run.
func within[T any](t *testing.T, f func() T) T {
	t.Helper()
	done := make(chan T, 1)
	go func() { done <- f() }()
	select {
	case v := <-done:
		return v
	case <-time.After(5 * time.Second):
		t.Fatal("no answer within 5s: the connection has no deadline")
		panic("unreachable")
	}
}

func TestPing_ASilentScannerTimesOut(t *testing.T) {
	s := silentScanner(t)
	s.dialTimeout = 100 * time.Millisecond
	require.Error(t, within(t, func() error { return s.Ping(context.Background()) }))
}

func TestScan_ASilentScannerIsUnavailable(t *testing.T) {
	s := silentScanner(t)
	s.scanTimeout = func(int) time.Duration { return 100 * time.Millisecond }
	got := within(t, func() Result { return s.Scan(context.Background(), []byte("contents")) })
	require.Equal(t, Unavailable, got.Verdict)
}
