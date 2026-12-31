package server

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/google/uuid"
)

// turns lets at most max pieces of work run at once for one key. Up to queue more
// wait, each for at most wait; the rest are refused at once. It holds one
// person's expensive requests apart from everybody else's: waiting costs a
// goroutine, not a database connection or a file in memory.
type turns struct {
	max, queue int
	wait       time.Duration

	mu   sync.Mutex
	keys map[uuid.UUID]*turn
}

type turn struct {
	slots chan struct{}
	users int // holding or waiting; the entry is dropped at zero
}

// errNoTurn: the queue was full, or the wait ran out.
var errNoTurn = errors.New("no turn within the wait")

func newTurns(max, queue int, wait time.Duration) *turns {
	return &turns{max: max, queue: queue, wait: wait, keys: map[uuid.UUID]*turn{}}
}

// take waits for a turn under key. With a nil error the caller must call
// release. Otherwise the error is errNoTurn, or ctx's own when ctx ended first,
// and there is nothing to release.
func (t *turns) take(ctx context.Context, key uuid.UUID) (release func(), err error) {
	t.mu.Lock()
	k, ok := t.keys[key]
	if !ok {
		k = &turn{slots: make(chan struct{}, t.max)}
		t.keys[key] = k
	}
	if k.users >= t.max+t.queue {
		t.mu.Unlock()
		return nil, errNoTurn
	}
	k.users++
	t.mu.Unlock()

	leave := func() {
		t.mu.Lock()
		defer t.mu.Unlock()
		if k.users--; k.users == 0 {
			delete(t.keys, key)
		}
	}
	timer := time.NewTimer(t.wait)
	defer timer.Stop()
	select {
	case k.slots <- struct{}{}:
		return func() { <-k.slots; leave() }, nil
	case <-timer.C:
		leave()
		return nil, errNoTurn
	case <-ctx.Done():
		leave()
		return nil, ctx.Err()
	}
}
