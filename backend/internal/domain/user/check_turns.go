package user

import (
	"context"
	"errors"
	"sync/atomic"
	"time"
)

// ErrBusy: too many passwords are being checked to check this one in time. It is
// decided before the account is read, so it says nothing about the address.
var ErrBusy = errors.New("too many sign-ins at once; please try again in a few seconds")

const (
	// CheckWait is the longest a password check waits for its turn. With the
	// throttle delay and the check it is well inside the server's WriteTimeout.
	CheckWait = 5 * time.Second
	// waitersPerTurn is how many may wait for each turn: about what one turn gets
	// through in CheckWait at a quarter of a second a check. More would only wait
	// to be refused.
	waitersPerTurn = 20
	// rehashWriteTimeout bounds the write of an upgraded hash.
	rehashWriteTimeout = 5 * time.Second
)

// checkTurns bounds how many passwords are checked at once. A check is a quarter
// of a second of one processor, and anyone may ask for one, so without a bound a
// burst of sign-ins takes every processor from the rest of the site.
type checkTurns struct {
	slots   chan struct{}
	waiting atomic.Int64
}

func newCheckTurns(n int) *checkTurns { return &checkTurns{slots: make(chan struct{}, max(1, n))} }

// take waits for a turn, in order of arrival. With a nil error the caller must
// call done. The error is ErrBusy, or ctx's when ctx ended while waiting; a call
// that finds a free turn takes it whatever ctx says.
func (c *checkTurns) take(ctx context.Context) (done func(), err error) {
	done = func() { <-c.slots }
	select {
	case c.slots <- struct{}{}:
		return done, nil
	default:
	}
	defer c.waiting.Add(-1)
	if c.waiting.Add(1) > int64(cap(c.slots)*waitersPerTurn) {
		return nil, ErrBusy
	}
	timer := time.NewTimer(CheckWait)
	defer timer.Stop()
	select {
	case c.slots <- struct{}{}:
		return done, nil
	case <-timer.C:
		return nil, ErrBusy
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// HoldSignInTurns takes every sign-in turn until free is called. It is for tests:
// those of the server cannot reach the turns, and need the busy answer.
func (s *Service) HoldSignInTurns() (free func()) {
	for range cap(s.signIns.slots) {
		s.signIns.slots <- struct{}{}
	}
	return func() {
		for range cap(s.signIns.slots) {
			<-s.signIns.slots
		}
	}
}
