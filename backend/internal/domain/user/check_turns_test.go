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
		first, err := c.take(ctx, SignInClient{})
		require.NoError(t, err)
		second, err := c.take(ctx, SignInClient{})
		require.NoError(t, err)

		gone, cancel := context.WithCancel(ctx)
		cancel()
		_, err = c.take(gone, SignInClient{})
		require.ErrorIs(t, err, context.Canceled)

		start := time.Now()
		refused := make(chan error, 2*waitersPerTurn)
		for range 2 * waitersPerTurn {
			go func() { _, err := c.take(ctx, SignInClient{}); refused <- err }()
		}
		synctest.Wait()
		_, err = c.take(ctx, SignInClient{})
		require.ErrorIs(t, err, ErrBusy)
		require.Zero(t, time.Since(start), "one more than may wait is refused at once")
		for range 2 * waitersPerTurn {
			require.ErrorIs(t, <-refused, ErrBusy)
		}
		require.Equal(t, CheckWait, time.Since(start))
		require.Equal(t, 2, c.inside)

		var third func()
		go func() { third, _ = c.take(ctx, SignInClient{}) }()
		synctest.Wait()
		first()
		synctest.Wait()
		require.NotNil(t, third, "a waiter gets the turn that is given back")
		third()
		second()
		require.Empty(t, c.slots)
		require.Empty(t, c.clients, "an idle client takes no memory")
		require.Zero(t, c.inside)
	})
}

// One address holds a quarter of the turns and of the places, another address
// gets its turn while the first is still queueing, and a trusted one needs none.
func TestCheckTurns_OneAddressHasAShare(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := newCheckTurns(8) // two turns and 42 places for one address
		ctx := t.Context()
		one, other := SignInClient{Key: "192.0.2.1"}, SignInClient{Key: "192.0.2.2"}
		running := make(chan func(), 42)
		for range 42 {
			go func() {
				if done, err := c.take(ctx, one); err == nil {
					running <- done
				}
			}()
		}
		synctest.Wait()
		require.Len(t, running, 2)
		require.Len(t, c.slots, 2)

		start := time.Now()
		_, err := c.take(ctx, one)
		require.ErrorIs(t, err, ErrBusy, "its places are taken")
		done, err := c.take(ctx, other)
		require.NoError(t, err)
		done()
		require.Zero(t, time.Since(start), "neither waited")

		(<-running)()
		synctest.Wait()
		require.Len(t, c.slots, 2, "the first address goes on, two at a time")
		for range 2 {
			(<-running)()
			synctest.Wait()
		}
		time.Sleep(CheckWait) // the rest give up
		synctest.Wait()
		for len(running) > 0 {
			(<-running)()
			synctest.Wait()
		}
		require.Empty(t, c.clients)
	})
}

func TestCheckTurns_ATrustedAddressTakesNoTurn(t *testing.T) {
	c := newCheckTurns(1)
	busy, err := c.take(t.Context(), SignInClient{Key: "192.0.2.1"})
	require.NoError(t, err)
	done, err := c.take(t.Context(), SignInClient{Key: "10.0.0.5", Exempt: true})
	require.NoError(t, err)
	done()
	busy()
	require.Empty(t, c.slots)
}
