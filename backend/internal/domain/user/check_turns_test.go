package user

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"
)

// Only so many checks run, only so many wait, and none waits longer than
// CheckWait.
func TestCheckTurns(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := newCheckTurns(2)
		ctx := t.Context()
		first, err := c.take(ctx)
		require.NoError(t, err)
		second, err := c.take(ctx)
		require.NoError(t, err)

		gone, cancel := context.WithCancel(ctx)
		cancel()
		_, err = c.take(gone)
		require.ErrorIs(t, err, context.Canceled)

		start := time.Now()
		refused := make(chan error, 2*waitersPerTurn)
		for range 2 * waitersPerTurn {
			go func() { _, err := c.take(ctx); refused <- err }()
		}
		synctest.Wait()
		_, err = c.take(ctx)
		require.ErrorIs(t, err, ErrBusy)
		require.Zero(t, time.Since(start), "one more than may wait is refused at once")
		for range 2 * waitersPerTurn {
			require.ErrorIs(t, <-refused, ErrBusy)
		}
		require.Equal(t, CheckWait, time.Since(start))
		require.Zero(t, c.waiting.Load())

		var third func()
		go func() { third, _ = c.take(ctx) }()
		synctest.Wait()
		first()
		synctest.Wait()
		require.NotNil(t, third, "a waiter gets the turn that is given back")
		third()
		second()
		require.Empty(t, c.slots)
	})
}
