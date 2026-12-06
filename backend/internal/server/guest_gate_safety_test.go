package server

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/sessions"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/config"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	authmw "github.com/publiciallc/go-help-desk/backend/internal/middleware"
	"github.com/publiciallc/go-help-desk/backend/internal/ratelimit"
)

// The one session effect a guest route still has: the actor rate limit counts
// a signed-in browser's guest writes against its owner's per-account budget.
// This is existing behaviour for every signed-in browser, restricted or not;
// it grants nothing. Documented here so it is not a hidden difference.
func TestGuestWrites_CountAgainstTheSignedInAccountsBudget(t *testing.T) {
	// One write per minute for the account, counted in memory. follow-up has no
	// limiter of its own and answers 404 without a token, so the budget is the
	// only thing that can answer 429 here.
	s := New(&config.Config{JWTSecret: probeJWTSecret, ActorRateLimitPerMinute: 1}, oneAccountSessionStore{uid: uuid.New()}, nil, &ticket.Service{},
		nil, nil, nil, nil, nil, nil, nil, nil, nil, authmw.APIKeyAuthFunc(func(context.Context, string) (auth.APIKey, user.User, error) {
			return auth.APIKey{}, user.User{}, errors.New("unknown key")
		}), probeOAuthClients{}, nil, nil, nil, nil, WithRateLimitStore(newMemRateStore()))

	first := httptest.NewRecorder()
	s.ServeHTTP(first, guestPost("staff:mfa"))
	require.NotEqual(t, http.StatusTooManyRequests, first.Code, "the first write is within the budget")

	second := httptest.NewRecorder()
	s.ServeHTTP(second, guestPost("staff:mfa"))
	require.Equal(t, http.StatusTooManyRequests, second.Code, "a signed-in browser's second guest write spends the account's budget")
	require.Equal(t, "rate_limited", cleanupErrorCode(t, second))

	anon := httptest.NewRecorder()
	s.ServeHTTP(anon, guestPost(""))
	require.NotEqual(t, http.StatusTooManyRequests, anon.Code, "a request with no session counts against no account")
}

// oneAccountSessionStore is the probe's session store with one account behind
// every probe session, so a budget counted per account is shared between
// requests. probeSessionStore gives each request a new account.
type oneAccountSessionStore struct {
	probeSessionStore
	uid uuid.UUID
}

func (st oneAccountSessionStore) Get(r *http.Request, name string) (*sessions.Session, error) {
	s, err := st.probeSessionStore.Get(r, name)
	if err != nil || s.IsNew {
		return s, err
	}
	sd := s.Values[auth.SessionDataKey].(auth.SessionData)
	sd.UserID = st.uid
	s.Values[auth.SessionDataKey] = sd
	return s, nil
}

func guestPost(cookie string) *http.Request {
	req := httptest.NewRequest(http.MethodPost, "/api/v1/guest/follow-up", bytes.NewReader(nil))
	if cookie != "" {
		req.Header.Set("X-Probe-Session", cookie)
	}
	return req
}

// memRateStore is an in-memory ratelimit.Store for a test that needs a real
// limiter without a database.
type memRateStore struct{ n map[string]int }

func newMemRateStore() *memRateStore { return &memRateStore{n: map[string]int{}} }

func (m *memRateStore) Take(_ context.Context, key string, window time.Duration, now time.Time) (ratelimit.Count, error) {
	m.n[key]++
	return ratelimit.Count{N: m.n[key], WindowStart: now, WindowEnd: now.Add(window)}, nil
}

func (m *memRateStore) Refund(context.Context, string, time.Time) error { return nil }

func (m *memRateStore) Spent(_ context.Context, key string, _ time.Time) (int, error) {
	return m.n[key], nil
}

func (m *memRateStore) Reset(_ context.Context, key string) error { delete(m.n, key); return nil }
