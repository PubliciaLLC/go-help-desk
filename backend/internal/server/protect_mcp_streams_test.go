package server_test

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/mcp"
)

// At most MaxSSEStreamsPerActor /mcp/sse streams are open per actor and
// credential, counted per process. A stream holds a goroutine, a session and a
// connection until the client hangs up, so without a cap one key opens as many
// as the server has file descriptors.

// sseRig is one MCP server, as one process has, that tests open streams on.
type sseRig struct {
	t    *testing.T
	h    *harness
	base string
}

func newSSERig(t *testing.T, h *harness) *sseRig {
	t.Helper()
	return newSSERigBehind(t, h, func(next http.Handler) http.Handler { return next })
}

// newSSERigBehind is a rig whose MCP handler is wrapped by wrap: inside
// ProtectMCP, so a request has been authenticated when it reaches wrap, and in
// front of the stream it opens.
func newSSERigBehind(t *testing.T, h *harness, wrap func(http.Handler) http.Handler) *sseRig {
	t.Helper()
	mcpSrv := mcp.New(h.ticketSvc, h.srv, h.categorySvc)
	ts := httptest.NewServer(h.srv.ProtectMCP(wrap(mcpSrv.Handler())))
	t.Cleanup(ts.Close)
	return &sseRig{t: t, h: h, base: ts.URL}
}

// stream is one open /mcp/sse: its status and, for a refusal, its body.
type stream struct {
	status int
	body   string
	close  func()
}

// open opens a stream with the header set and, if it is accepted, reads its
// first event so that the server has certainly issued the session. close hangs
// up; the cleanup does too. It is for the test's own goroutine: tryOpen is the
// one for any other.
func (r *sseRig) open(set func(*http.Request)) stream {
	r.t.Helper()
	s, err := r.tryOpen(set)
	require.NoError(r.t, err)
	return s
}

// tryOpen is open that returns what went wrong instead of failing the test, so
// that a goroutine can use it: FailNow is for the test's goroutine only.
func (r *sseRig) tryOpen(set func(*http.Request)) (stream, error) {
	ctx, cancel := context.WithCancel(context.Background())
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, r.base+"/mcp/sse", nil)
	if err != nil {
		cancel()
		return stream{}, err
	}
	set(req)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		cancel()
		return stream{}, err
	}
	r.t.Cleanup(cancel)
	s := stream{status: resp.StatusCode, close: func() { cancel(); _ = resp.Body.Close() }}
	if resp.StatusCode != http.StatusOK {
		b, err := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		cancel()
		s.body = string(b)
		return s, err
	}
	line, err := bufio.NewReader(resp.Body).ReadString('\n')
	if err != nil {
		return s, err
	}
	if !strings.HasPrefix(line, "event:") {
		return s, fmt.Errorf("the first line of a stream is %q", line)
	}
	return s, nil
}

func (r *sseRig) withKey(key string) func(*http.Request) {
	return func(req *http.Request) { r.h.authorizeHeader(r.t, req.Header, key) }
}

func requireTooManyStreams(t *testing.T, s stream) {
	t.Helper()
	require.Equal(t, http.StatusTooManyRequests, s.status, s.body)
	var env struct {
		Error struct{ Code, Message string } `json:"error"`
	}
	require.NoError(t, json.Unmarshal([]byte(s.body), &env), s.body)
	require.Equal(t, "too_many_streams", env.Error.Code, s.body)
	require.NotEmpty(t, env.Error.Message)
}

func TestMCPSSE_SixthStreamIs429(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	rig := newSSERig(t, h)

	for i := 1; i <= mcp.MaxSSEStreamsPerActor; i++ {
		s := rig.open(rig.withKey(h.apiKey))
		require.Equal(t, http.StatusOK, s.status, "stream %d", i)
	}
	requireTooManyStreams(t, rig.open(rig.withKey(h.apiKey)))

	t.Run("somebody else is not counted", func(t *testing.T) {
		require.Equal(t, http.StatusOK, rig.open(rig.withKey(h.adminKey)).status)
	})
	t.Run("the Streamable HTTP endpoint is not a stream", func(t *testing.T) {
		c := &streamConn{base: rig.base, url: rig.base + "/mcp", header: http.Header{}}
		h.authorizeHeader(t, c.header, h.apiKey)
		resp, body := c.rpc(t, "initialize", initializeParams)
		require.Equal(t, http.StatusOK, resp.StatusCode, body)
	})
}

// meeting holds every request that reaches it until n have, and then lets them
// all go at once: of the requests it is wrapped around, n are inside the
// handler together before any of them has reserved a slot.
type meeting struct {
	n       int32
	arrived atomic.Int32
	gate    chan struct{}
	once    sync.Once
}

func newMeeting(n int) *meeting { return &meeting{n: int32(n), gate: make(chan struct{})} }

func (m *meeting) release() { m.once.Do(func() { close(m.gate) }) }

func (m *meeting) wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if m.arrived.Add(1) == m.n {
			m.release()
		}
		select {
		case <-m.gate:
		case <-r.Context().Done():
			return
		}
		next.ServeHTTP(w, r)
	})
}

// Twenty authenticated opens that reach the MCP handler together: exactly five
// are given a stream and the other fifteen are refused with 429, so the cap is
// not exceeded by requests that overlap.
//
// This is not the proof that the count is taken atomically. The requests are
// held and released together, but what happens between one request's check and
// its increment is not something a test over HTTP can widen, and a check that
// drops the lock before it takes the slot would pass this nearly every time.
// That is TestSSEReserve_ConcurrentCallsCannotPassTheCap, in package mcp, which
// calls reserve from 64 goroutines at once, 200 rounds over, under -race. What
// this one adds is the wiring: that the handler asks reserve per stream, for the
// owner of the credential, and gives the slot back on no path before the stream
// ends.
func TestMCPSSE_ConcurrentOpensDoNotExceedTheCap(t *testing.T) {
	// Requests that overlap need connections of their own: the ordinary harness
	// is one transaction, which is one connection.
	h, cleanup := newCommittedHarness(t)
	defer cleanup()
	const callers = 20
	m := newMeeting(callers)
	rig := newSSERigBehind(t, h, m.wrap)

	type result struct {
		s   stream
		err error
	}
	results := make(chan result, callers)
	for i := 0; i < callers; i++ {
		go func() {
			s, err := rig.tryOpen(rig.withKey(h.apiKey))
			results <- result{s, err}
		}()
	}

	// A request that never reaches the handler would leave the others held
	// for ever: say so rather than hang.
	require.Eventually(t, func() bool { return m.arrived.Load() == callers }, 10*time.Second, 10*time.Millisecond,
		"all %d requests reach the handler", callers)
	m.release()

	opened, refused := 0, 0
	for i := 0; i < callers; i++ {
		select {
		case r := <-results:
			require.NoError(t, r.err)
			if r.s.status == http.StatusOK {
				opened++
			} else {
				requireTooManyStreams(t, r.s)
				refused++
			}
		case <-time.After(10 * time.Second):
			require.FailNow(t, "an open never answered", "%d of %d answered", i, callers)
		}
	}
	require.Equal(t, mcp.MaxSSEStreamsPerActor, opened)
	require.Equal(t, callers-mcp.MaxSSEStreamsPerActor, refused)
}

func TestMCPSSE_ClosedStreamFreesASlot(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	rig := newSSERig(t, h)

	var open []stream
	for i := 0; i < mcp.MaxSSEStreamsPerActor; i++ {
		open = append(open, rig.open(rig.withKey(h.apiKey)))
	}
	requireTooManyStreams(t, rig.open(rig.withKey(h.apiKey)))

	open[2].close()

	// The server learns of the hang-up when its request context ends, which is
	// not at the same instant for client and server.
	// (The condition runs in a goroutine of its own: tryOpen, not open.)
	require.Eventually(t, func() bool {
		s, err := rig.tryOpen(rig.withKey(h.apiKey))
		if err == nil && s.status == http.StatusOK {
			open = append(open, s)
			return true
		}
		return false
	}, 5*time.Second, 25*time.Millisecond, "a closed stream gives its slot back")
	requireTooManyStreams(t, rig.open(rig.withKey(h.apiKey)))
}

// Same person, two credentials, two counts: a key that has used its five does
// not stop the user's other key, or their browser session.
func TestMCPSSE_CapIsPerCredential(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	rig := newSSERig(t, h)

	second, hashed, err := auth.GenerateToken()
	require.NoError(t, err)
	require.NoError(t, h.authStore.CreateAPIKey(context.Background(), auth.APIKey{
		ID: uuid.New(), Name: "second", HashedToken: hashed, UserID: h.staffID,
		Scopes: allScopes(), CreatedAt: time.Now(),
	}, user.RoleStaff))
	session := h.sessionCookieFor(t, auth.SessionData{UserID: h.staffID, Role: user.RoleStaff, MFAPassed: true})

	for i := 0; i < mcp.MaxSSEStreamsPerActor; i++ {
		require.Equal(t, http.StatusOK, rig.open(rig.withKey(h.apiKey)).status)
	}
	requireTooManyStreams(t, rig.open(rig.withKey(h.apiKey)))

	for i := 0; i < mcp.MaxSSEStreamsPerActor; i++ {
		require.Equal(t, http.StatusOK, rig.open(rig.withKey(second)).status, "the second key, stream %d", i+1)
	}
	requireTooManyStreams(t, rig.open(rig.withKey(second)))

	for i := 0; i < mcp.MaxSSEStreamsPerActor; i++ {
		require.Equal(t, http.StatusOK, rig.open(func(r *http.Request) { r.Header.Set("Cookie", session) }).status, "the session, stream %d", i+1)
	}
	requireTooManyStreams(t, rig.open(func(r *http.Request) { r.Header.Set("Cookie", session) }))
}

// A refusal for a stream that was never opened leaves nothing behind: asking
// again at the cap and being refused does not move the count.
func TestMCPSSE_RefusedOpensAreNotCounted(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	rig := newSSERig(t, h)

	var open []stream
	for i := 0; i < mcp.MaxSSEStreamsPerActor; i++ {
		open = append(open, rig.open(rig.withKey(h.apiKey)))
	}
	for i := 0; i < 20; i++ {
		requireTooManyStreams(t, rig.open(rig.withKey(h.apiKey)))
	}
	open[0].close()
	require.Eventually(t, func() bool {
		s, err := rig.tryOpen(rig.withKey(h.apiKey))
		return err == nil && s.status == http.StatusOK
	}, 5*time.Second, 25*time.Millisecond, "one close frees one slot, however many refusals came first")
}
