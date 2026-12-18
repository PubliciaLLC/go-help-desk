package mcp

import (
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// An owner may hold MaxSSEStreamsPerActor streams and no more, and the count is
// taken under the lock that records the stream, so opens that arrive together
// cannot all see room.
func TestSSEReserve_ConcurrentCallsCannotPassTheCap(t *testing.T) {
	// Five is the design's number (docs/DESIGN.md, MCP streams), not a value to tune here.
	require.Equal(t, 5, MaxSSEStreamsPerActor)

	// Many rounds of many callers. A reserve that checks the count and takes the
	// slot under two separate holds of the lock passes a round only now and then:
	// one round does not find it, so the rounds are the test.
	const rounds, callers = 200, 64
	ids := &sseSessionIDs{owners: map[string]sessionOwner{}, open: map[sessionOwner]int{}}
	for round := 0; round < rounds; round++ {
		owner := sessionOwner{userID: uuid.New(), apiKeyID: uuid.New(), machine: true}
		var granted atomic.Int32
		var ready, done sync.WaitGroup
		gate := make(chan struct{})
		ready.Add(callers)
		done.Add(callers)
		for i := 0; i < callers; i++ {
			go func() {
				defer done.Done()
				ready.Done()
				<-gate
				if ids.reserve(owner) {
					granted.Add(1)
				}
			}()
		}
		ready.Wait()
		close(gate)
		done.Wait()
		require.Equal(t, int32(MaxSSEStreamsPerActor), granted.Load(), "round %d", round)
	}
}

// The cap is per owner, and an owner is the actor and the credential: a second
// key of the same user has a count of its own.
func TestSSEReserve_CountsPerOwnerAndReleaseGivesTheSlotBack(t *testing.T) {
	ids := &sseSessionIDs{owners: map[string]sessionOwner{}, open: map[sessionOwner]int{}}
	user := uuid.New()
	keyA := sessionOwner{userID: user, apiKeyID: uuid.New(), machine: true}
	keyB := sessionOwner{userID: user, apiKeyID: uuid.New(), machine: true}

	for i := 0; i < MaxSSEStreamsPerActor; i++ {
		require.True(t, ids.reserve(keyA), "stream %d", i+1)
	}
	require.False(t, ids.reserve(keyA), "the next one is over the cap")
	require.True(t, ids.reserve(keyB), "another key of the same user is its own owner")

	ids.release(keyA)
	require.True(t, ids.reserve(keyA), "a released slot is free again")
	require.False(t, ids.reserve(keyA))

	// A count that drops to nothing leaves no entry behind: owners come and go.
	for i := 0; i < MaxSSEStreamsPerActor; i++ {
		ids.release(keyA)
	}
	ids.release(keyB)
	require.Empty(t, ids.open)
}

// noFlush is a ResponseWriter that is not a Flusher, which mcp-go answers 500
// "Streaming unsupported" before it asks for a session id: a stream that never
// opened and never called generate. Its slot must still come back, or a client
// whose proxy cannot stream locks itself out after five tries.
type noFlush struct {
	h    http.Header
	code int
}

func (w *noFlush) Header() http.Header         { return w.h }
func (w *noFlush) Write(b []byte) (int, error) { return len(b), nil }
func (w *noFlush) WriteHeader(code int)        { w.code = code }

func TestSSEServeStream_ReleasesTheSlotEvenWhenNoSessionWasEverIssued(t *testing.T) {
	h := New(nil, nil, nil).Handler()

	for i := 0; i < 3*MaxSSEStreamsPerActor; i++ {
		w := &noFlush{h: http.Header{}}
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/mcp/sse", nil))
		require.Equal(t, http.StatusInternalServerError, w.code, "attempt %d: it fails to stream, and is never told it has too many", i+1)
	}
}
