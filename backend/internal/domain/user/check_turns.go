package user

import (
	"context"
	"errors"
	"sync"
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

// SignInClient is where a sign-in comes from, for the turns of a password check.
type SignInClient struct {
	// Key is one client address (a /64 for IPv6). Empty has no share of its own.
	Key string
	// Exempt takes no turn: an address an administrator trusts.
	Exempt bool
}

// checkTurns bounds how many passwords are checked at once. A check is a quarter
// of a second of one processor, and anyone may ask for one, so without a bound a
// burst of sign-ins takes every processor from the rest of the site.
//
// One client holds at most a quarter of the turns (never less than one) and a
// quarter of all the places, waiting included. A client waits for its own turn
// first and for a general one second, so a client with a hundred requests is
// ahead of another client's first by no more than its own few turns.
type checkTurns struct {
	slots  chan struct{}
	places int // running and waiting together

	mu      sync.Mutex
	inside  int
	clients map[string]*clientShare
}

type clientShare struct {
	slots  chan struct{}
	inside int // the entry is dropped at zero
}

func newCheckTurns(n int) *checkTurns {
	n = max(1, n)
	return &checkTurns{slots: make(chan struct{}, n), places: n * (1 + waitersPerTurn), clients: map[string]*clientShare{}}
}

// take waits for a turn. With a nil error the caller must call done. The error is
// ErrBusy, or ctx's when ctx ended while waiting; a call that finds a free turn
// takes it whatever ctx says.
func (c *checkTurns) take(ctx context.Context, from SignInClient) (done func(), err error) {
	if from.Exempt {
		return func() {}, nil
	}
	share, ok := c.enter(from.Key)
	if !ok {
		return nil, ErrBusy
	}
	timer := time.NewTimer(CheckWait)
	defer timer.Stop()
	if err := acquire(ctx, share.slots, timer.C); err != nil {
		c.leave(from.Key, share)
		return nil, err
	}
	if err := acquire(ctx, c.slots, timer.C); err != nil {
		<-share.slots
		c.leave(from.Key, share)
		return nil, err
	}
	return func() {
		<-c.slots
		<-share.slots
		c.leave(from.Key, share)
	}, nil
}

// enter gives a request a place, or reports that there is none left for it.
func (c *checkTurns) enter(key string) (*clientShare, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	share, ok := c.clients[key]
	if !ok {
		turns := cap(c.slots)
		if key != "" {
			turns = max(1, turns/4)
		}
		share = &clientShare{slots: make(chan struct{}, turns)}
	}
	if c.inside >= c.places || (key != "" && share.inside >= max(1, c.places/4)) {
		return nil, false
	}
	c.clients[key] = share
	c.inside++
	share.inside++
	return share, true
}

func (c *checkTurns) leave(key string, share *clientShare) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.inside--
	if share.inside--; share.inside == 0 {
		delete(c.clients, key)
	}
}

// acquire takes a slot, in order of arrival, until late fires or ctx ends.
func acquire(ctx context.Context, slots chan struct{}, late <-chan time.Time) error {
	select {
	case slots <- struct{}{}:
		return nil
	default:
	}
	select {
	case slots <- struct{}{}:
		return nil
	case <-late:
		return ErrBusy
	case <-ctx.Done():
		return ctx.Err()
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
