package notify

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/notification"
)

// sigCapture is a receiver that keeps the headers and body of every request.
type sigCapture struct {
	mu   sync.Mutex
	hdrs []http.Header
	body [][]byte
	code []int // status per request; the last repeats
	// slowFirst holds the first request so the next attempt falls in a later
	// second: timestamps have one-second resolution.
	slowFirst time.Duration
}

func newSigCapture(t *testing.T, codes ...int) (*httptest.Server, *sigCapture) {
	t.Helper()
	c := &sigCapture{code: codes}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		c.mu.Lock()
		i := min(len(c.hdrs), len(c.code)-1)
		first := len(c.hdrs) == 0
		c.hdrs = append(c.hdrs, r.Header.Clone())
		c.body = append(c.body, b)
		code := c.code[i]
		c.mu.Unlock()
		if first {
			time.Sleep(c.slowFirst)
		}
		w.WriteHeader(code)
	}))
	t.Cleanup(srv.Close)
	return srv, c
}

// verifyV2 is what a receiver does: recompute over ts, delivery id and body.
func verifyV2(secret string, h http.Header, body []byte) bool {
	ts, id, got := h.Get(TimestampHeader), h.Get(DeliveryHeader), h.Get(SignatureV2Header)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(ts + "." + id + "." + string(body)))
	return hmac.Equal([]byte(got), []byte("sha256="+hex.EncodeToString(mac.Sum(nil))))
}

func sigDispatcher(srv *httptest.Server) *WebhookDispatcher {
	d := NewWebhookDispatcher(nil, WebhookQueue{}, fixtureBaseURL, quietLog())
	d.client = srv.Client()
	return d
}

func TestWebhookSignatureV2_ReceiverRecomputesOverTimestampDeliveryAndBody(t *testing.T) {
	srv, c := newSigCapture(t, 200)
	d := sigDispatcher(srv)
	hook := hookFor(srv.URL)
	hook.Secret = "a-secret-of-16-chars"
	id := uuid.New()
	before := time.Now().Unix()

	res, _ := d.post(t.Context(), hook, []byte(`{"a":1}`), id, notification.EventType("ticket.created"))
	require.Equal(t, 200, res.Status)

	h := c.hdrs[0]
	ts, err := strconv.ParseInt(h.Get(TimestampHeader), 10, 64)
	require.NoError(t, err, "X-GHD-Timestamp is unix seconds")
	require.GreaterOrEqual(t, ts, before)
	require.LessOrEqual(t, ts, time.Now().Unix())
	require.Equal(t, res.At.Unix(), ts, "the timestamp is the attempt's own time")
	require.Regexp(t, `^sha256=[0-9a-f]{64}$`, h.Get(SignatureV2Header))
	require.True(t, verifyV2(hook.Secret, h, c.body[0]))
	require.False(t, verifyV2("another-secret-of-16", h, c.body[0]), "wrong secret")
	require.Equal(t, "X-GHD-Timestamp", TimestampHeader)
	require.Equal(t, "X-GHD-Signature-V2", SignatureV2Header)
}

func TestWebhookSignatureV2_ChangingTheDeliveryIDBreaksVerification(t *testing.T) {
	srv, c := newSigCapture(t, 200)
	hook := hookFor(srv.URL)
	sigDispatcher(srv).post(t.Context(), hook, []byte(`{"a":1}`), uuid.New(), "")

	h := c.hdrs[0].Clone()
	require.True(t, verifyV2(hook.Secret, h, c.body[0]))
	h.Set(DeliveryHeader, uuid.NewString())
	require.False(t, verifyV2(hook.Secret, h, c.body[0]), "a replay under another delivery id must fail")

	h = c.hdrs[0].Clone()
	h.Set(TimestampHeader, strconv.FormatInt(time.Now().Unix()+1, 10))
	require.False(t, verifyV2(hook.Secret, h, c.body[0]), "the timestamp is signed")

	require.False(t, verifyV2(hook.Secret, c.hdrs[0], append(c.body[0], ' ')), "the body is signed")
}

// The body-only headers keep their value: an existing consumer verifying
// HMAC(secret, body) must not notice the new scheme.
func TestWebhookSignatureV2_BodyOnlyHeadersAreUnchanged(t *testing.T) {
	srv, c := newSigCapture(t, 200)
	hook := hookFor(srv.URL)
	body := []byte(`{"a":1}`)
	sigDispatcher(srv).post(t.Context(), hook, body, uuid.New(), "")

	want := "sha256=" + hmacSHA256(hook.Secret, body)
	require.Equal(t, want, c.hdrs[0].Get(SignatureHeader))
	require.Equal(t, want, c.hdrs[0].Get(LegacySignatureHeader))
}

func TestWebhookSignatureV2_UnsignedHookCarriesNoSignatureHeaders(t *testing.T) {
	srv, c := newSigCapture(t, 200)
	hook := hookFor(srv.URL)
	hook.Secret = ""
	sigDispatcher(srv).post(t.Context(), hook, []byte(`{}`), uuid.New(), "")

	for _, name := range []string{TimestampHeader, SignatureV2Header, SignatureHeader, LegacySignatureHeader} {
		require.Empty(t, c.hdrs[0].Values(name), "%s on an unsigned hook", name)
	}
	require.NotEmpty(t, c.hdrs[0].Get(DeliveryHeader), "the delivery id is not a secret")
}

// Each retry signs anew: same delivery id, a new timestamp, a valid signature.
func TestWebhookSignatureV2_EachRetrySignsAnew(t *testing.T) {
	srv, c := newSigCapture(t, 503, 200)
	c.slowFirst = 1100 * time.Millisecond
	hook := hookFor(srv.URL)
	rig := newQueueRig(t, srv.Client(), hook)

	require.NoError(t, rig.front.Dispatch(t.Context(), fixtureReplyEvent(false)))
	rig.drain(t)

	require.Len(t, c.hdrs, 2)
	require.Equal(t, c.hdrs[0].Get(DeliveryHeader), c.hdrs[1].Get(DeliveryHeader))
	for i := range c.hdrs {
		require.True(t, verifyV2(hook.Secret, c.hdrs[i], c.body[i]), "attempt %d", i+1)
	}
	require.NotEqual(t, c.hdrs[0].Get(TimestampHeader), c.hdrs[1].Get(TimestampHeader))
	require.NotEqual(t, c.hdrs[0].Get(SignatureV2Header), c.hdrs[1].Get(SignatureV2Header),
		"a retry signs with its own timestamp")
}
