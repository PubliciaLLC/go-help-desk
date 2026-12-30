package middleware_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/viewer"
	authmw "github.com/publiciallc/go-help-desk/backend/internal/middleware"
)

var errNope = errors.New("nope")

// guestTicket is a ticket id as a resolver returns it: a UUID.
const guestTicket = "5b0f3c2e-8d41-4c6a-9f27-0a1b2c3d4e5f"

func guestHandler(t *testing.T, resolve authmw.GuestTokenResolver) http.Handler {
	t.Helper()
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id, ok := authmw.GuestTicketID(r)
		require.True(t, ok, "a request that reaches the handler must carry a ticket")
		_, _ = w.Write([]byte(id.String()))
	})
	return authmw.GuestAuth(resolve, nil)(next)
}

func alwaysResolves(id string) authmw.GuestTokenResolver {
	return func(context.Context, string) (string, uuid.UUID, bool, error) { return id, uuid.Nil, true, nil }
}

// The middleware admits a request whose token resolves, and hands the handler
// the ticket rather than the token.
func TestGuestAuth_AdmitsAResolvableToken(t *testing.T) {
	var seen string
	h := guestHandler(t, func(_ context.Context, raw string) (string, uuid.UUID, bool, error) {
		seen = raw
		return guestTicket, uuid.Nil, true, nil
	})

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Guest abc123")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, "abc123", seen, "the raw token reaches the resolver and nothing else")
	require.Equal(t, guestTicket, rec.Body.String())
}

// Every refusal is the same refusal. A status or body that varied would tell
// whoever is guessing which of their guesses was once real.
func TestGuestAuth_EveryRefusalIsIdentical(t *testing.T) {
	cases := []struct {
		name    string
		header  string
		resolve authmw.GuestTokenResolver
	}{
		{"no header", "", alwaysResolves(guestTicket)},
		{"wrong scheme", "Bearer abc123", alwaysResolves(guestTicket)},
		{"bearer is not guest", "Bearer ", alwaysResolves(guestTicket)},
		{"empty token", "Guest ", alwaysResolves(guestTicket)},
		{"whitespace token", "Guest    ", alwaysResolves(guestTicket)},
		{"token does not resolve", "Guest abc123", func(context.Context, string) (string, uuid.UUID, bool, error) {
			return "", uuid.Nil, false, nil
		}},
	}

	var bodies []string
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			if tc.header != "" {
				req.Header.Set("Authorization", tc.header)
			}
			rec := httptest.NewRecorder()
			guestHandler(t, tc.resolve).ServeHTTP(rec, req)

			require.Equal(t, http.StatusNotFound, rec.Code,
				"not 401, which invites a retry, and not 403, which admits the token was real")
			b, _ := io.ReadAll(rec.Result().Body)
			bodies = append(bodies, string(b))
		})
	}
	for i := 1; i < len(bodies); i++ {
		require.Equal(t, bodies[0], bodies[i], "case %d differs", i)
	}
	require.NotContains(t, bodies[0], "abc123", "a refusal must not echo the token back")
}

// A guest is not an actor. Nothing that reads GetActor may see one, or a guest
// token becomes a session by accident.
func TestGuestAuth_DoesNotProduceAnActor(t *testing.T) {
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Nil(t, authmw.GetActor(r), "a guest must never appear as a signed-in actor")
		w.WriteHeader(http.StatusOK)
	})
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Guest abc123")
	rec := httptest.NewRecorder()
	authmw.GuestAuth(alwaysResolves(guestTicket), nil)(next).ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)
}

// A request that never went through the middleware carries no guest authority,
// so a handler mounted elsewhere cannot be tricked into finding one.
func TestGuestAuth_TicketIsAbsentWithoutTheMiddleware(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Guest abc123")
	_, ok := authmw.GuestTicketID(req)
	require.False(t, ok)
}

// The public guest form's caller is a Guest viewer that no token made: it holds
// no ticket.
func TestGuestAuth_AGuestViewerWithNoTicketHasNone(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req = req.WithContext(authmw.WithViewer(req.Context(), viewer.Viewer{Kind: viewer.Guest, Via: viewer.ViaGuest}))
	_, ok := authmw.GuestTicketID(req)
	require.False(t, ok)
}

// A fault looking the token up is not a refused token. It is a 500, logged,
// and the handler does not run: a healthy token must not be told it is bad
// because the database could not look.
func TestGuestAuth_AResolverFaultIs500(t *testing.T) {
	ran := false
	faulty := func(context.Context, string) (string, uuid.UUID, bool, error) {
		return "", uuid.Nil, false, errors.New("pq: the database is down at 10.0.0.5")
	}
	h := authmw.GuestAuth(faulty, nil)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { ran = true }))
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Guest abc123")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	require.Equal(t, http.StatusInternalServerError, rec.Code)
	require.Contains(t, rec.Body.String(), "internal_error")
	require.NotContains(t, rec.Body.String(), "not_found")
	require.False(t, ran)
	require.NotContains(t, rec.Body.String(), "abc123")
}
