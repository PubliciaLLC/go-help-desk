package server

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
)

// One password-generating chunk runs at a time, and each administrator holds at
// most one place, running or waiting: one person's parallel requests are
// refused at once and leave the queue to everybody else.
func TestImportTurn_OnePlacePerAdministrator(t *testing.T) {
	s := &Server{
		importHashTurns:  newTurns(1, importHashWaiting, 5*time.Second),
		importActorTurns: newTurns(1, 0, 5*time.Second),
	}
	ctx := context.Background()
	a, b := uuid.New(), uuid.New()

	releaseA, err := s.importTurn(ctx, a)
	if err != nil {
		t.Fatal(err)
	}
	for range importHashWaiting + 2 {
		start := time.Now()
		if _, err := s.importTurn(ctx, a); !errors.Is(err, errNoTurn) {
			t.Fatalf("a second request of the same administrator: %v", err)
		}
		if time.Since(start) > time.Second {
			t.Fatal("the refusal waited")
		}
	}

	got := make(chan error, 1)
	go func() {
		release, err := s.importTurn(ctx, b)
		if err == nil {
			release()
		}
		got <- err
	}()
	time.Sleep(50 * time.Millisecond)
	releaseA()
	if err := <-got; err != nil {
		t.Fatalf("another administrator: %v", err)
	}
	release, err := s.importTurn(ctx, a)
	if err != nil {
		t.Fatalf("after releasing: %v", err)
	}
	release()
}

// A caller that gives up waiting keeps no place.
func TestImportTurn_ATimedOutWaitFreesThePlace(t *testing.T) {
	s := &Server{
		importHashTurns:  newTurns(1, importHashWaiting, 10*time.Millisecond),
		importActorTurns: newTurns(1, 0, 10*time.Millisecond),
	}
	ctx := context.Background()
	release, err := s.importTurn(ctx, uuid.New())
	if err != nil {
		t.Fatal(err)
	}
	b := uuid.New()
	if _, err := s.importTurn(ctx, b); !errors.Is(err, errNoTurn) {
		t.Fatalf("err = %v", err)
	}
	release()
	again, err := s.importTurn(ctx, b)
	if err != nil {
		t.Fatalf("after the wait ran out: %v", err)
	}
	again()
}
