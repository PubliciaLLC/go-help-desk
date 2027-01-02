package server_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"
)

// consentFrom is one POST of the consent page from addr, with no session and
// no binding.
func consentFrom(t *testing.T, h *harness, path, addr string) *httptest.ResponseRecorder {
	t.Helper()
	b, err := json.Marshal(map[string]any{"handle": "names-no-request"})
	require.NoError(t, err)
	req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	req.RemoteAddr = addr
	rr := httptest.NewRecorder()
	h.srv.ServeHTTP(rr, req)
	return rr
}

// The two public consent routes answer anyone holding a handle, and each call
// reads the database, so each address has a budget: 60 a minute, shared by
// request and deny. The page itself sends one request and one answer, so a
// person never meets it. Over it: 429 rate_limited with Retry-After, before
// any row is read. Another address is its own bucket. The parity harness turns
// the budget off (ConnectPageLimitOffForTest), as it leaves ActorLimit off: a
// rate-limit answer is not a matrix row. This test holds the limit.
func TestConsent_RequestAndDenyAreLimitedPerAddress(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	const addr = "203.0.113.9:4000"
	for i := 0; i < 60; i++ {
		path := connectRequestPath
		if i%2 == 1 {
			path = connectDenyPath
		}
		requireRefusal(t, consentFrom(t, h, path, addr), http.StatusNotFound, "request_not_found")
	}
	for _, path := range []string{connectRequestPath, connectDenyPath} {
		rr := consentFrom(t, h, path, addr)
		requireRefusal(t, rr, http.StatusTooManyRequests, "rate_limited")
		secs, err := strconv.Atoi(rr.Header().Get("Retry-After"))
		require.NoError(t, err, "Retry-After is whole seconds")
		require.Positive(t, secs)
	}
	requireRefusal(t, consentFrom(t, h, connectRequestPath, "203.0.113.10:4000"), http.StatusNotFound, "request_not_found")
}

// A counter that cannot be read refuses: it is not "go ahead".
func TestConsent_LimiterFaultRefuses(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	h.rateFault.err = fmt.Errorf("counter store down")
	for _, path := range []string{connectRequestPath, connectDenyPath} {
		requireRefusal(t, consentFrom(t, h, path, "203.0.113.11:4000"), http.StatusInternalServerError, "internal_error")
	}
}
