package server_test

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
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
	return &sseRig{t: t, h: h, base: serveMCP(t, h)}
}

// stream is one open /mcp/sse: its status and, for a refusal, its body.
type stream struct {
	status int
	body   string
	close  func()
}

// open opens a stream with the header set and, if it is accepted, reads its
// first event so that the server has certainly issued the session. close hangs
// up; the cleanup does too.
func (r *sseRig) open(set func(*http.Request)) stream {
	r.t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, r.base+"/mcp/sse", nil)
	require.NoError(r.t, err)
	set(req)
	resp, err := http.DefaultClient.Do(req)
	require.NoError(r.t, err)
	r.t.Cleanup(cancel)
	s := stream{status: resp.StatusCode, close: func() { cancel(); _ = resp.Body.Close() }}
	if resp.StatusCode != http.StatusOK {
		s.body = readBody(r.t, resp)
		cancel()
		return s
	}
	line, err := bufio.NewReader(resp.Body).ReadString('\n')
	require.NoError(r.t, err)
	require.True(r.t, strings.HasPrefix(line, "event:"), line)
	return s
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

// Opens that arrive together are counted under one lock: of twenty at once,
// exactly five get a stream.
func TestMCPSSE_ConcurrentOpensCannotPassTheCap(t *testing.T) {
	// Requests that overlap need connections of their own: the ordinary harness
	// is one transaction, which is one connection.
	h, cleanup := newCommittedHarness(t)
	defer cleanup()
	rig := newSSERig(t, h)

	const callers = 20
	statuses := make([]stream, callers)
	var ready, done sync.WaitGroup
	gate := make(chan struct{})
	ready.Add(callers)
	done.Add(callers)
	for i := 0; i < callers; i++ {
		go func() {
			defer done.Done()
			ready.Done()
			<-gate
			statuses[i] = rig.open(rig.withKey(h.apiKey))
		}()
	}
	ready.Wait()
	close(gate)
	done.Wait()

	opened := 0
	for _, s := range statuses {
		switch s.status {
		case http.StatusOK:
			opened++
		default:
			requireTooManyStreams(t, s)
		}
	}
	require.Equal(t, mcp.MaxSSEStreamsPerActor, opened)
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
	require.Eventually(t, func() bool {
		s := rig.open(rig.withKey(h.apiKey))
		if s.status == http.StatusOK {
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
		return rig.open(rig.withKey(h.apiKey)).status == http.StatusOK
	}, 5*time.Second, 25*time.Millisecond, "one close frees one slot, however many refusals came first")
}
