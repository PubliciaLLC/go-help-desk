package middleware

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/connection"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// ConnectionAuth is the one place an MCP connection's access token becomes an
// actor. These tests drive it with a fake lookup (no database): what the
// lookup answers decides, and everything the middleware adds on top is a
// refusal, so every refusal is a row here.

const testAudience = "https://help.example.com/mcp"

// connLookup is a lookup that knows one token.
type connLookup struct {
	raw   string
	tok   ConnectionToken
	err   error
	calls int
}

func (l *connLookup) lookup(_ context.Context, raw string) (ConnectionToken, bool, error) {
	l.calls++
	if l.err != nil {
		return ConnectionToken{}, false, l.err
	}
	if raw != l.raw {
		return ConnectionToken{}, false, nil
	}
	return l.tok, true, nil
}

func goodToken() ConnectionToken {
	return ConnectionToken{
		GrantID: uuid.New(), UserID: uuid.New(), Role: user.RoleUser,
		Scopes: []string{"tickets:read"}, Resource: testAudience,
	}
}

const rawAccess = connection.AccessPrefix + "abc"

// serve runs one request through ConnectionAuth and returns what the next
// handler saw: the actor (nil if none), whether the token was reported rejected,
// and the recorder.
func serveConnectionAuth(t *testing.T, mw func(http.Handler) http.Handler, set func(*http.Request)) (actor *Actor, rejected, reached bool, rr *httptest.ResponseRecorder) {
	t.Helper()
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reached = true
		actor = GetActor(r)
		rejected = TokenRejected(r)
	})
	req := httptest.NewRequest(http.MethodPost, "/mcp", nil)
	set(req)
	rr = httptest.NewRecorder()
	mw(next).ServeHTTP(rr, req)
	return actor, rejected, reached, rr
}

func bearer(tok string) func(*http.Request) {
	return func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+tok) }
}

func always(v bool) func(context.Context) (bool, error) {
	return func(context.Context) (bool, error) { return v, nil }
}

func TestConnectionAuth_AValidTokenIsAMachineActorAtTheOwnersRole(t *testing.T) {
	for _, role := range []user.Role{user.RoleUser, user.RoleStaff, user.RoleAdmin} {
		t.Run(string(role), func(t *testing.T) {
			l := &connLookup{raw: rawAccess, tok: goodToken()}
			l.tok.Role = role
			l.tok.Scopes = []string{"tickets:read", "tickets:write"}
			a, rejected, reached, _ := serveConnectionAuth(t, ConnectionAuth(l.lookup, always(true), testAudience, nil), bearer(rawAccess))
			require.True(t, reached)
			require.False(t, rejected)
			require.NotNil(t, a)
			require.Equal(t, l.tok.UserID, a.UserID)
			require.Equal(t, role, a.Role, "the owner's role, read now")
			require.True(t, a.Machine, "scopes are enforced and the account routes stay closed")
			require.True(t, a.MFAPassed, "the person proved themselves at consent")
			require.Equal(t, []string{"tickets:read", "tickets:write"}, a.Scopes)
			require.Equal(t, l.tok.GrantID, a.ConnectionGrantID)
			require.Zero(t, a.APIKeyID)
			require.Zero(t, a.OAuthClientRowID)
			require.Empty(t, a.ClientID)
			require.False(t, a.MustChangePassword)
		})
	}
}

// Every refusal leaves no actor, says the token was rejected (so the 401 can say
// invalid_token) and calls the next handler: the answer is RequireRole's.
func TestConnectionAuth_Refusals(t *testing.T) {
	cases := []struct {
		name      string
		raw       string
		tok       func(*ConnectionToken)
		effective bool
		audience  string
	}{
		{"unknown token", connection.AccessPrefix + "other", nil, true, testAudience},
		{"a token for another resource", rawAccess, func(c *ConnectionToken) { c.Resource = "https://help.example.com/other" }, true, testAudience},
		{"a token for another origin", rawAccess, func(c *ConnectionToken) { c.Resource = "https://evil.example/mcp" }, true, testAudience},
		{"a token with no resource", rawAccess, func(c *ConnectionToken) { c.Resource = "" }, true, testAudience},
		{"a token whose resource differs in case only", rawAccess, func(c *ConnectionToken) { c.Resource = "https://HELP.example.com/mcp" }, true, testAudience},
		{"an owner whose role is no role", rawAccess, func(c *ConnectionToken) { c.Role = "" }, true, testAudience},
		{"an owner whose role is unknown", rawAccess, func(c *ConnectionToken) { c.Role = "root" }, true, testAudience},
		{"an owner with no id", rawAccess, func(c *ConnectionToken) { c.UserID = uuid.Nil }, true, testAudience},
		{"a connection with no id", rawAccess, func(c *ConnectionToken) { c.GrantID = uuid.Nil }, true, testAudience},
		{"connections not effective", rawAccess, nil, false, testAudience},
		{"no audience configured", rawAccess, nil, true, ""},
		{"no audience configured and a token with no resource", rawAccess, func(c *ConnectionToken) { c.Resource = "" }, true, ""},
		{"a refresh token presented as a bearer", connection.RefreshPrefix + "abc", nil, true, testAudience},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			l := &connLookup{raw: rawAccess, tok: goodToken()} // the one live token; tc.raw is what is presented
			if tc.tok != nil {
				tc.tok(&l.tok)
			}
			a, rejected, reached, rr := serveConnectionAuth(t, ConnectionAuth(l.lookup, always(tc.effective), tc.audience, nil), bearer(tc.raw))
			require.Nil(t, a, "no actor")
			require.True(t, reached, "the next handler answers (RequireRole: 401)")
			require.True(t, rejected, "the refusal is recorded for the challenge")
			require.Equal(t, http.StatusOK, rr.Code, "ConnectionAuth writes nothing of its own on a refusal")
			require.Empty(t, rr.Header().Get("WWW-Authenticate"))
		})
	}
}

// What a refusal must not cost: a lookup while connections are off, and a lookup
// for a string that cannot be a token.
func TestConnectionAuth_NoLookupWhenOffOrNotAToken(t *testing.T) {
	l := &connLookup{raw: rawAccess, tok: goodToken()}
	serveConnectionAuth(t, ConnectionAuth(l.lookup, always(false), testAudience, nil), bearer(rawAccess))
	require.Zero(t, l.calls, "off: nothing is looked up")

	for _, h := range []string{
		"", "Bearer ", "Bearer not-ours", "Bearer eyJhbGciOiJIUzI1NiJ9.e30.x", // a JWT is BearerAuth's
		"ApiKey " + rawAccess, "Basic Zm9v", "bearer " + rawAccess, "Bearer  " + rawAccess,
		"Bearer ghd_at", "Bearer GHD_AT_abc",
	} {
		l := &connLookup{raw: rawAccess, tok: goodToken()}
		a, rejected, reached, _ := serveConnectionAuth(t, ConnectionAuth(l.lookup, always(true), testAudience, nil),
			func(r *http.Request) {
				if h != "" {
					r.Header.Set("Authorization", h)
				}
			})
		require.True(t, reached, "%q", h)
		require.Nil(t, a, "%q", h)
		require.False(t, rejected, "%q is not a connection token: it is another middleware's, or nobody's", h)
		require.Zero(t, l.calls, "%q", h)
	}
}

func TestConnectionAuth_ANilLookupAuthenticatesNobody(t *testing.T) {
	a, rejected, reached, _ := serveConnectionAuth(t, ConnectionAuth(nil, always(true), testAudience, nil), bearer(rawAccess))
	require.True(t, reached)
	require.Nil(t, a)
	require.True(t, rejected)
}

// An actor an earlier layer set is not replaced: nothing here can turn a session
// or a key into a connection.
func TestConnectionAuth_LeavesAnExistingActorAlone(t *testing.T) {
	l := &connLookup{raw: rawAccess, tok: goodToken()}
	prior := &Actor{UserID: uuid.New(), Role: user.RoleAdmin, MFAPassed: true}
	var got *Actor
	next := http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { got = GetActor(r) })
	req := setActor(httptest.NewRequest(http.MethodPost, "/mcp", nil), prior)
	req.Header.Set("Authorization", "Bearer "+rawAccess)
	ConnectionAuth(l.lookup, always(true), testAudience, nil)(next).ServeHTTP(httptest.NewRecorder(), req)
	require.Same(t, prior, got)
	require.Zero(t, l.calls)
}

// A store fault is a fault: 500, not "your token is bad" (which would send a
// healthy app off to refresh) and never an actor.
func TestConnectionAuth_AStoreFaultIs500(t *testing.T) {
	l := &connLookup{err: errors.New("pq: connection refused to 10.0.0.5")}
	a, _, reached, rr := serveConnectionAuth(t, ConnectionAuth(l.lookup, always(true), testAudience, nil), bearer(rawAccess))
	require.False(t, reached)
	require.Nil(t, a)
	require.Equal(t, http.StatusInternalServerError, rr.Code)
	require.Contains(t, rr.Body.String(), "internal_error")
	require.NotContains(t, rr.Body.String(), "10.0.0.5", "the cause is logged, not sent")
	require.NotContains(t, rr.Body.String(), rawAccess)
}

// last_used_at is written at most every five minutes, detached from the request,
// and a failure to write never refuses the request.
func TestConnectionAuth_MarksUseAtMostEveryFiveMinutes(t *testing.T) {
	now := time.Now()
	stale, fresh := now.Add(-6*time.Minute), now.Add(-time.Minute)
	cases := []struct {
		name string
		last *time.Time
		want int
	}{
		{"never used", nil, 1},
		{"stale", &stale, 1},
		{"fresh", &fresh, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			l := &connLookup{raw: rawAccess, tok: goodToken()}
			l.tok.LastUsedAt = tc.last
			var marked []uuid.UUID
			var ctxErr error
			mark := func(ctx context.Context, id uuid.UUID, _ time.Time) error {
				marked = append(marked, id)
				ctxErr = ctx.Err()
				return nil
			}
			req := httptest.NewRequest(http.MethodPost, "/mcp", nil)
			ctx, cancel := context.WithCancel(req.Context())
			cancel() // the client hung up
			req = req.WithContext(ctx)
			req.Header.Set("Authorization", "Bearer "+rawAccess)
			var got *Actor
			ConnectionAuth(l.lookup, always(true), testAudience, mark)(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
				got = GetActor(r)
			})).ServeHTTP(httptest.NewRecorder(), req)
			require.NotNil(t, got)
			require.Len(t, marked, tc.want)
			if tc.want == 1 {
				require.Equal(t, l.tok.GrantID, marked[0])
				require.NoError(t, ctxErr, "detached from the request's cancellation")
			}
		})
	}

	t.Run("a failing write does not refuse", func(t *testing.T) {
		l := &connLookup{raw: rawAccess, tok: goodToken()}
		a, rejected, _, _ := serveConnectionAuth(t, ConnectionAuth(l.lookup, always(true), testAudience,
			func(context.Context, uuid.UUID, time.Time) error { return errors.New("down") }), bearer(rawAccess))
		require.NotNil(t, a)
		require.False(t, rejected)
	})
}

// A refused token is never marked used.
func TestConnectionAuth_RefusedTokenIsNotMarkedUsed(t *testing.T) {
	l := &connLookup{raw: rawAccess, tok: goodToken()}
	l.tok.Resource = "https://elsewhere.example/mcp"
	marked := false
	serveConnectionAuth(t, ConnectionAuth(l.lookup, always(true), testAudience,
		func(context.Context, uuid.UUID, time.Time) error { marked = true; return nil }), bearer(rawAccess))
	require.False(t, marked)
}

// The existing authenticators must never accept a connection token: that is
// what keeps it off REST. The REST chain is SessionAuth, APIKeyAuth, BearerAuth.
func TestConnectionToken_NoRESTAuthenticatorAcceptsIt(t *testing.T) {
	chain := func(next http.Handler) http.Handler {
		return SessionAuth(nil)(APIKeyAuth(func(context.Context, string) (auth.APIKey, user.User, bool, error) {
			return auth.APIKey{}, user.User{}, false, nil
		}, nil)(BearerAuth("secret-secret-secret-secret-secret-0", func(context.Context, string) (auth.OAuthClient, user.User, bool, error) {
			return auth.OAuthClient{}, user.User{}, false, nil
		})(next)))
	}
	var got *Actor
	req := httptest.NewRequest(http.MethodGet, "/api/v1/me", nil)
	req.Header.Set("Authorization", "Bearer "+rawAccess)
	chain(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { got = GetActor(r) })).ServeHTTP(httptest.NewRecorder(), req)
	require.Nil(t, got)
}

func TestTokenRejected_FalseWithoutConnectionAuth(t *testing.T) {
	require.False(t, TokenRejected(httptest.NewRequest(http.MethodGet, "/mcp", nil)))
}

// "Not found" is the lookup's answer, whatever else it returned beside it: a
// lookup that hands back a perfectly good token with found false is refused.
func TestConnectionAuth_NotFoundIsARefusalWhateverElseCameBack(t *testing.T) {
	lookup := func(context.Context, string) (ConnectionToken, bool, error) { return goodToken(), false, nil }
	a, rejected, reached, _ := serveConnectionAuth(t, ConnectionAuth(lookup, always(true), testAudience, nil), bearer(rawAccess))
	require.True(t, reached)
	require.Nil(t, a)
	require.True(t, rejected)
}

// Whether connections are effective is asked once, for a request carrying a
// connection token, and the answer is left on the request for the challenge. A
// request that carries none never asks.
func TestConnectionAuth_AsksEffectiveOnceAndLeavesTheAnswer(t *testing.T) {
	for _, answer := range []bool{true, false} {
		asked := 0
		effective := func(context.Context) (bool, error) { asked++; return answer, nil }
		l := &connLookup{raw: rawAccess, tok: goodToken()}
		var got, read bool
		req := httptest.NewRequest(http.MethodPost, "/mcp", nil)
		req.Header.Set("Authorization", "Bearer "+rawAccess)
		ConnectionAuth(l.lookup, effective, testAudience, nil)(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			got, read = ConnectionsEffectiveFrom(r)
		})).ServeHTTP(httptest.NewRecorder(), req)
		require.Equal(t, 1, asked)
		require.True(t, read)
		require.Equal(t, answer, got)
	}

	asked := 0
	effective := func(context.Context) (bool, error) { asked++; return true, nil }
	for _, set := range []func(*http.Request){func(*http.Request) {}, bearer("not-ours"), func(r *http.Request) { r.Header.Set("Authorization", "ApiKey x") }} {
		var read bool
		req := httptest.NewRequest(http.MethodPost, "/mcp", nil)
		set(req)
		ConnectionAuth((&connLookup{}).lookup, effective, testAudience, nil)(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			_, read = ConnectionsEffectiveFrom(r)
		})).ServeHTTP(httptest.NewRecorder(), req)
		require.False(t, read)
	}
	require.Zero(t, asked, "a request with no connection token asks nothing")
}

// A fault reading the switch is a 500: not a refusal, no actor, no lookup.
func TestConnectionAuth_AFaultReadingTheSwitchIs500(t *testing.T) {
	l := &connLookup{raw: rawAccess, tok: goodToken()}
	effective := func(context.Context) (bool, error) { return false, errors.New("pq: down at 10.0.0.5") }
	a, _, reached, rr := serveConnectionAuth(t, ConnectionAuth(l.lookup, effective, testAudience, nil), bearer(rawAccess))
	require.False(t, reached)
	require.Nil(t, a)
	require.Zero(t, l.calls)
	require.Equal(t, http.StatusInternalServerError, rr.Code)
	require.Contains(t, rr.Body.String(), "internal_error")
	require.NotContains(t, rr.Body.String(), "10.0.0.5")
}
