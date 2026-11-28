package middleware

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/ratelimit"
)

// memStore is a one-process ratelimit.Store: fixed windows, no clock of its own.
type memStore struct {
	mu  sync.Mutex
	n   map[string]int
	end map[string]time.Time
	err error
}

func newMemStore() *memStore {
	return &memStore{n: map[string]int{}, end: map[string]time.Time{}}
}

func (m *memStore) Take(_ context.Context, key string, w time.Duration, now time.Time) (ratelimit.Count, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.err != nil {
		return ratelimit.Count{}, m.err
	}
	if e, ok := m.end[key]; !ok || !now.Before(e) {
		m.n[key], m.end[key] = 0, now.Add(w)
	}
	m.n[key]++
	return ratelimit.Count{N: m.n[key], WindowStart: m.end[key].Add(-w), WindowEnd: m.end[key]}, nil
}
func (m *memStore) Refund(context.Context, string, time.Time) error { return nil }
func (m *memStore) Spent(context.Context, string, time.Time) (int, error) {
	return 0, nil
}
func (m *memStore) Reset(context.Context, string) error { return nil }

// actorRoute runs one request through ActorLimit with the given actor installed
// by an outer layer, and reports the status and whether the handler ran.
func actorRoute(t *testing.T, mw func(http.Handler) http.Handler, a *Actor, method string) (*httptest.ResponseRecorder, bool) {
	t.Helper()
	reached := false
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		reached = true
		w.WriteHeader(http.StatusNoContent)
	})
	req := httptest.NewRequest(method, "/", nil)
	rr := httptest.NewRecorder()
	if a != nil {
		req = setActor(req, a)
	}
	mw(next).ServeHTTP(rr, req)
	return rr, reached
}

func signedIn(id uuid.UUID) *Actor {
	return &Actor{UserID: id, Role: user.RoleStaff, MFAPassed: true}
}

func TestActorLimit_RefusesThe301stWriteInAMinute(t *testing.T) {
	l := ratelimit.New(newMemStore(), "actor", 300, time.Minute)
	mw := ActorLimit(l)
	id := uuid.New()
	for i := 1; i <= 300; i++ {
		rr, reached := actorRoute(t, mw, signedIn(id), http.MethodPost)
		require.True(t, reached, "write %d", i)
		require.Equal(t, http.StatusNoContent, rr.Code)
	}
	rr, reached := actorRoute(t, mw, signedIn(id), http.MethodPost)
	require.False(t, reached)
	require.Equal(t, http.StatusTooManyRequests, rr.Code)
	secs, err := strconv.Atoi(rr.Header().Get("Retry-After"))
	require.NoError(t, err, "Retry-After is whole seconds")
	require.True(t, secs >= 1 && secs <= 60, "got %d", secs)
	require.Equal(t, "application/json", rr.Header().Get("Content-Type"))
	var env struct{ Error struct{ Code string } }
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &env))
	require.Equal(t, "rate_limited", env.Error.Code)

	// Another account has its own budget.
	_, reached = actorRoute(t, mw, signedIn(uuid.New()), http.MethodPost)
	require.True(t, reached)
}

func TestActorLimit_ReadsAreNeverCounted(t *testing.T) {
	st := newMemStore()
	mw := ActorLimit(ratelimit.New(st, "actor", 1, time.Minute))
	id := uuid.New()
	for _, m := range []string{http.MethodGet, http.MethodHead, http.MethodOptions} {
		for i := 0; i < 5; i++ {
			_, reached := actorRoute(t, mw, signedIn(id), m)
			require.True(t, reached, m)
		}
	}
	require.Empty(t, st.n, "a read did not touch the store")
	_, reached := actorRoute(t, mw, signedIn(id), http.MethodDelete)
	require.True(t, reached, "the first write is still in budget")
}

// One bucket per account, whatever the credential: the key is the user id.
func TestActorLimit_OneBucketPerAccount(t *testing.T) {
	st := newMemStore()
	mw := ActorLimit(ratelimit.New(st, "actor", 3, time.Minute))
	id := uuid.New()
	session := signedIn(id)
	keyA := &Actor{UserID: id, Role: user.RoleStaff, MFAPassed: true, Machine: true, APIKeyID: uuid.New()}
	keyB := &Actor{UserID: id, Role: user.RoleStaff, MFAPassed: true, Machine: true, APIKeyID: uuid.New()}
	for i, a := range []*Actor{session, keyA, keyB} {
		_, reached := actorRoute(t, mw, a, http.MethodPost)
		require.True(t, reached, "write %d", i)
	}
	rr, reached := actorRoute(t, mw, keyA, http.MethodPost)
	require.False(t, reached, "the fourth write by the same account, on any credential, is refused")
	require.Equal(t, http.StatusTooManyRequests, rr.Code)
	require.Equal(t, 1, len(st.n))
	require.Contains(t, st.n, "actor:user:"+id.String())
}

// A session that holds only a person's password must not be able to spend that
// person's budget.
func TestActorLimit_PendingSessionsAreNeverCounted(t *testing.T) {
	st := newMemStore()
	mw := ActorLimit(ratelimit.New(st, "actor", 1, time.Minute))
	id := uuid.New()
	for _, a := range []*Actor{
		{UserID: id, Role: user.RoleStaff, MFAPassed: false},
		{UserID: id, Role: user.RoleStaff, MFAPassed: true, MustChangePassword: true},
	} {
		for i := 0; i < 5; i++ {
			_, reached := actorRoute(t, mw, a, http.MethodPost)
			require.True(t, reached)
		}
	}
	require.Empty(t, st.n)
}

func TestActorLimit_NoActorIsNotCounted(t *testing.T) {
	st := newMemStore()
	mw := ActorLimit(ratelimit.New(st, "actor", 1, time.Minute))
	for i := 0; i < 3; i++ {
		_, reached := actorRoute(t, mw, nil, http.MethodPost)
		require.True(t, reached)
	}
	require.Empty(t, st.n)
}

func TestActorLimit_ZeroIsOff(t *testing.T) {
	st := newMemStore()
	mw := ActorLimit(ratelimit.New(st, "actor", 0, time.Minute))
	id := uuid.New()
	for i := 0; i < 50; i++ {
		_, reached := actorRoute(t, mw, signedIn(id), http.MethodPost)
		require.True(t, reached)
	}
	require.Empty(t, st.n)
}

// Fails closed, as every limiter: a count that cannot be taken is not a pass.
func TestActorLimit_StoreFailureIs500(t *testing.T) {
	st := newMemStore()
	st.err = errors.New("store down")
	mw := ActorLimit(ratelimit.New(st, "actor", 5, time.Minute))
	rr, reached := actorRoute(t, mw, signedIn(uuid.New()), http.MethodPost)
	require.False(t, reached)
	require.Equal(t, http.StatusInternalServerError, rr.Code)
	require.Equal(t, "application/json", rr.Header().Get("Content-Type"))
	require.NotContains(t, rr.Body.String(), "store down", "the cause is logged, not echoed")
}

// spentStore is a store whose "actor:user:<zero id>" key has used its one slot.
func spentStore() *memStore {
	st := newMemStore()
	_, _ = st.Take(context.Background(), "actor:user:"+uuid.Nil.String(), time.Minute, time.Now())
	return st
}

func failingMemStore() *memStore {
	st := newMemStore()
	st.err = errors.New("store down")
	return st
}
