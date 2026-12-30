package main

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestStopServing_AnOpenStreamIsClosedAndIsNotAnError(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer ts.Close()
	res, err := http.Get(ts.URL)
	require.NoError(t, err)
	defer res.Body.Close()

	idle := make(chan struct{})
	close(idle)
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	require.NoError(t, stopServing(ctx, ts.Config, idle))
	_, err = res.Body.Read(make([]byte, 1))
	require.Error(t, err, "the stream was left open")
}

func TestStopServing_WaitsForTheWorkerButNotForever(t *testing.T) {
	worker := make(chan struct{})
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	stopped := make(chan error, 1)
	go func() { stopped <- stopServing(ctx, &http.Server{}, worker) }()
	select {
	case <-stopped:
		t.Fatal("stopped while the worker was still sending")
	case <-time.After(50 * time.Millisecond):
	}
	close(worker)
	require.NoError(t, <-stopped)

	short, cancelShort := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancelShort()
	require.NoError(t, stopServing(short, &http.Server{}, make(chan struct{})))
}

// An open stream uses up the whole deadline. A worker that has finished by then
// must not be reported as still sending.
func TestStopServing_AFinishedWorkerIsNotReportedAsSending(t *testing.T) {
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	defer slog.SetDefault(previous)

	finished := make(chan struct{})
	close(finished)
	expired, cancel := context.WithCancel(t.Context())
	cancel()
	for range 50 { // select picks at random among ready cases
		require.NoError(t, stopServing(expired, &http.Server{}, finished))
	}
	require.Empty(t, logs.String())
}
