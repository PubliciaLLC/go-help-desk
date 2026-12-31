package server

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/viewer"
)

// One key's work is held to max at once and its queue to queue; another key is
// not affected; a waiter gives up after the wait or with its request; and an idle
// key takes no memory.
func TestTurns(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ts := newTurns(2, 1, time.Second)
		a, b := uuid.New(), uuid.New()
		ctx := t.Context()

		first, err := ts.take(ctx, a)
		require.NoError(t, err)
		second, err := ts.take(ctx, a)
		require.NoError(t, err)

		start := time.Now()
		_, err = ts.take(ctx, a)
		require.ErrorIs(t, err, errNoTurn)
		require.Equal(t, time.Second, time.Since(start), "a third waits, and no longer than the wait")

		gone, cancel := context.WithCancel(ctx)
		cancel()
		_, err = ts.take(gone, a)
		require.ErrorIs(t, err, context.Canceled)

		other, err := ts.take(ctx, b)
		require.NoError(t, err, "another key has its own turns")
		other()

		var third func()
		go func() { third, _ = ts.take(ctx, a) }()
		synctest.Wait()
		start = time.Now()
		_, err = ts.take(ctx, a)
		require.ErrorIs(t, err, errNoTurn)
		require.Zero(t, time.Since(start), "the queue is full: refused at once")

		first()
		synctest.Wait()
		require.NotNil(t, third, "the waiter got the turn that was released")
		third()
		second()
		require.Empty(t, ts.keys, "an idle key is dropped")
	})
}

// What acts for a person cannot use up the turns the person's browser needs.
func TestListTurns_AMachineHasItsOwn(t *testing.T) {
	s := &Server{
		listTurns:        newTurns(listsPerAccount, 0, time.Second),
		machineListTurns: newTurns(machineListsPerAccount, 0, time.Second),
	}
	person := viewer.Viewer{UserID: uuid.New()}
	machine := person
	machine.Machine = true

	done, err := s.listTurnsFor(machine).take(t.Context(), machine.UserID)
	require.NoError(t, err)
	defer done()
	_, err = s.listTurnsFor(machine).take(t.Context(), machine.UserID)
	require.ErrorIs(t, err, errNoTurn)

	done, err = s.listTurnsFor(person).take(t.Context(), person.UserID)
	require.NoError(t, err)
	done()
}
