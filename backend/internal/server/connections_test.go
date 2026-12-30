package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/config"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/connection"
	"github.com/publiciallc/go-help-desk/backend/internal/ratelimit"
)

// countingStore is a ratelimit.Store in memory: one fixed window per key, opened
// by its first attempt. It records the window each key was opened with, and can
// be made to fail.
type countingStore struct {
	n       map[string]int
	windows map[string]time.Duration
	err     error
}

func newCountingStore() *countingStore {
	return &countingStore{n: map[string]int{}, windows: map[string]time.Duration{}}
}

func (s *countingStore) Take(_ context.Context, key string, window time.Duration, now time.Time) (ratelimit.Count, error) {
	if s.err != nil {
		return ratelimit.Count{}, s.err
	}
	s.n[key]++
	s.windows[key] = window
	return ratelimit.Count{N: s.n[key], WindowStart: now, WindowEnd: now.Add(window)}, nil
}
func (s *countingStore) Refund(context.Context, string, time.Time) error { return nil }
func (s *countingStore) Spent(context.Context, string, time.Time) (int, error) {
	return 0, nil
}
func (s *countingStore) Reset(context.Context, string) error { return nil }

// The five OAuth budgets, as DESIGN gives them: register 20 an hour per address
// and name and 200 an hour per address, authorize 60 a minute, token the
// configured figure (default 600) and revoke 600 a minute.
func TestOAuthLimiters_Budgets(t *testing.T) {
	cases := []struct {
		name   string
		get    func(*Server) *ratelimit.Limiter
		limit  int
		window time.Duration
	}{
		{"register per address and name", func(s *Server) *ratelimit.Limiter { return s.oauthRegisterLimiter }, 20, time.Hour},
		{"register per address", func(s *Server) *ratelimit.Limiter { return s.oauthRegisterAddrLimiter }, 200, time.Hour},
		{"authorize", func(s *Server) *ratelimit.Limiter { return s.oauthAuthorizeLimiter }, 60, time.Minute},
		{"token", func(s *Server) *ratelimit.Limiter { return s.oauthTokenLimiter }, 600, time.Minute},
		{"revoke", func(s *Server) *ratelimit.Limiter { return s.oauthRevokeLimiter }, 600, time.Minute},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store := newCountingStore()
			s := &Server{rateStore: store, cfg: &config.Config{OAuthRateLimitPerMinute: 600}}
			s.buildOAuthLimiters()
			l := tc.get(s)
			require.NotNil(t, l)
			for i := 1; i <= tc.limit; i++ {
				ok, err := l.Allow(context.Background(), "k")
				require.NoError(t, err)
				require.True(t, ok, "attempt %d of %d is allowed", i, tc.limit)
			}
			ok, err := l.Allow(context.Background(), "k")
			require.NoError(t, err)
			require.False(t, ok, "attempt %d is over the budget", tc.limit+1)
			require.Len(t, store.windows, 1)
			for _, w := range store.windows {
				require.Equal(t, tc.window, w)
			}
		})
	}
}

// The five limiters count apart: a key spent on one is untouched on another.
func TestOAuthLimiters_CountApart(t *testing.T) {
	store := newCountingStore()
	s := &Server{rateStore: store, cfg: &config.Config{OAuthRateLimitPerMinute: 600}}
	s.buildOAuthLimiters()
	ctx := context.Background()
	for _, l := range []*ratelimit.Limiter{
		s.oauthRegisterLimiter, s.oauthRegisterAddrLimiter, s.oauthAuthorizeLimiter, s.oauthTokenLimiter, s.oauthRevokeLimiter,
	} {
		_, err := l.Allow(ctx, "203.0.113.9")
		require.NoError(t, err)
	}
	require.Len(t, store.n, 5, "one counter per limiter for the same key")
}

// OAUTH_RATE_LIMIT_PER_MINUTE is the token endpoint's figure and nobody else's.
func TestOAuthLimiters_TokenFollowsConfig(t *testing.T) {
	store := newCountingStore()
	s := &Server{rateStore: store, cfg: &config.Config{OAuthRateLimitPerMinute: 3}}
	s.buildOAuthLimiters()
	ctx := context.Background()
	for i := 0; i < 3; i++ {
		ok, err := s.oauthTokenLimiter.Allow(ctx, "k")
		require.NoError(t, err)
		require.True(t, ok)
	}
	ok, err := s.oauthTokenLimiter.Allow(ctx, "k")
	require.NoError(t, err)
	require.False(t, ok)
	// The revoke budget did not move with it.
	for i := 0; i < 4; i++ {
		ok, err := s.oauthRevokeLimiter.Allow(ctx, "k")
		require.NoError(t, err)
		require.True(t, ok)
	}
}

// keyServer is a Server with just what oauthLimitKey reads.
func keyServer() *Server {
	return &Server{cfg: &config.Config{BaseURL: "https://help.example.com"}}
}

func TestOAuthLimitKey(t *testing.T) {
	cases := []struct {
		name       string
		remoteAddr string
		want       string
	}{
		{"ipv4 in full", "192.0.2.17:51234", "192.0.2.17"},
		{"ipv6 is its /64", "[2001:db8:1:2:3:4:5:6]:443", "2001:db8:1:2::/64"},
		{"another host in the same /64", "[2001:db8:1:2:ffff:eeee:dddd:cccc]:80", "2001:db8:1:2::/64"},
		{"a different /64", "[2001:db8:1:3::1]:80", "2001:db8:1:3::/64"},
		{"ipv4-mapped ipv6 is the ipv4 address", "[::ffff:192.0.2.17]:80", "192.0.2.17"},
		{"a zone is dropped", "[fe80::1%eth0]:80", "fe80::/64"},
		{"loopback v6", "[::1]:80", "::/64"},
		{"no port", "192.0.2.17", "192.0.2.17"},
		{"empty", "", ""},
		// Not an IP address (a unix socket's "@"): one shared bucket. That
		// limits everyone together and never bypasses a limit.
		{"not an address is the shared bucket", "not-an-address", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodGet, "/", nil)
			r.RemoteAddr = tc.remoteAddr
			require.Equal(t, tc.want, keyServer().oauthLimitKey(r))
		})
	}

	t.Run("forwarding headers are not read", func(t *testing.T) {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.RemoteAddr = "192.0.2.17:1"
		r.Header.Set("X-Forwarded-For", "198.51.100.1")
		r.Header.Set("X-Real-IP", "198.51.100.2")
		require.Equal(t, "192.0.2.17", keyServer().oauthLimitKey(r))
	})

	// The key is stored in oauth_authorization_requests.origin_key (TEXT, at
	// most 100 characters), so whatever the address holds, it stays short and
	// valid text.
	t.Run("an absurd address cannot overflow or break the column", func(t *testing.T) {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.RemoteAddr = string(make([]byte, 500)) + "\xff\xfe"
		require.LessOrEqual(t, len(keyServer().oauthLimitKey(r)), 100)
		require.True(t, utf8.ValidString(keyServer().oauthLimitKey(r)))
	})
}

func TestUsableBaseURL(t *testing.T) {
	cases := []struct {
		raw  string
		want bool
	}{
		{"https://help.example.com", true},
		{"https://help.example.com/", true},
		{"https://help.example.com:8443", true},
		{"HTTPS://Help.Example.com", true},
		{"http://localhost:8080", true},
		{"http://localhost", true},
		{"http://127.0.0.1:8080/", true},
		{"http://[::1]:8080", true},
		{"http://help.example.com", false},
		{"http://192.0.2.1", false},
		{"https://help.example.com/helpdesk", false},
		{"https://help.example.com/helpdesk/", false},
		{"http://localhost:8080/app", false},
		{"https://help.example.com//", false},
		{"https://help.example.com/?x=1", false},
		{"https://help.example.com/#frag", false},
		{"https://user:pw@help.example.com", false},
		{"ftp://help.example.com", false},
		{"help.example.com", false},
		{"https://", false},
		{"", false},
		{"https://help.example.com:99999", false},
		{"://nonsense", false},
	}
	for _, tc := range cases {
		t.Run(tc.raw, func(t *testing.T) {
			ok, reason := usableBaseURL(tc.raw)
			require.Equal(t, tc.want, ok)
			if ok {
				require.Empty(t, reason)
			} else {
				require.NotEmpty(t, reason, "an unusable BASE_URL says why")
			}
		})
	}

	t.Run("the reasons tell the three faults apart", func(t *testing.T) {
		_, plain := usableBaseURL("http://help.example.com")
		_, path := usableBaseURL("https://help.example.com/helpdesk")
		_, junk := usableBaseURL("not a url")
		require.Len(t, map[string]bool{plain: true, path: true, junk: true}, 3)
	})
}

// mapSettings is an admin.Store in memory.
type mapSettings map[string][]byte

func (m mapSettings) Get(_ context.Context, key string) ([]byte, error) {
	v, ok := m[key]
	if !ok {
		return nil, fmt.Errorf("getting setting %q: %w", key, admin.ErrSettingNotFound)
	}
	return v, nil
}
func (m mapSettings) Set(_ context.Context, key string, v []byte) error { m[key] = v; return nil }
func (m mapSettings) SetMany(_ context.Context, values map[string][]byte, _ *audit.Entry) error {
	maps.Copy(m, values)
	return nil
}
func (m mapSettings) List(context.Context) (map[string][]byte, error) { return m, nil }

// Connections work only while the switch is on, BASE_URL is usable, a
// connection service is wired and MCP is on (the mcp_enabled setting, which is
// on when absent). An MCP setting that cannot be read counts as off.
func TestConnectionsEffective(t *testing.T) {
	svc := connection.NewService(nil, nil, connection.Config{}, time.Now)
	cases := []struct {
		name     string
		settings mapSettings
		baseURL  string
		svc      *connection.Service
		want     bool
	}{
		{"all three hold", mapSettings{admin.KeyMCPConnectionsEnabled: []byte("true")}, "https://help.example.com", svc, true},
		{"loopback http is usable", mapSettings{admin.KeyMCPConnectionsEnabled: []byte("true")}, "http://localhost:8080", svc, true},
		{"the switch is absent: off", mapSettings{}, "https://help.example.com", svc, false},
		{"the switch is off", mapSettings{admin.KeyMCPConnectionsEnabled: []byte("false")}, "https://help.example.com", svc, false},
		{"BASE_URL is plain http", mapSettings{admin.KeyMCPConnectionsEnabled: []byte("true")}, "http://help.example.com", svc, false},
		{"BASE_URL has a path", mapSettings{admin.KeyMCPConnectionsEnabled: []byte("true")}, "https://help.example.com/hd", svc, false},
		{"no service wired", mapSettings{admin.KeyMCPConnectionsEnabled: []byte("true")}, "https://help.example.com", nil, false},
		{"MCP is turned off", mapSettings{admin.KeyMCPConnectionsEnabled: []byte("true"), admin.KeyMCPEnabled: []byte("false")}, "https://help.example.com", svc, false},
		{"MCP is stored on", mapSettings{admin.KeyMCPConnectionsEnabled: []byte("true"), admin.KeyMCPEnabled: []byte("true")}, "https://help.example.com", svc, true},
		{"the MCP setting cannot be read: off", mapSettings{admin.KeyMCPConnectionsEnabled: []byte("true"), admin.KeyMCPEnabled: []byte(`"no"`)}, "https://help.example.com", svc, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := &Server{adminSvc: admin.NewService(tc.settings), cfg: &config.Config{BaseURL: tc.baseURL}, connections: tc.svc}
			require.Equal(t, tc.want, s.connectionsEffective(context.Background()))
		})
	}
}

// A fault reading mcp_enabled is neither "on" nor a decision to turn it off, so
// connections answer as if off, and the fault is logged at error level (the
// administrator needs to hear of it; the caller learns nothing).
func TestConnectionsEffective_MCPSettingFaultIsLoggedAndOff(t *testing.T) {
	var buf bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(old) })

	svc := connection.NewService(nil, nil, connection.Config{}, time.Now)
	settings := mapSettings{admin.KeyMCPConnectionsEnabled: []byte("true"), admin.KeyMCPEnabled: []byte(`"no"`)}
	s := &Server{adminSvc: admin.NewService(settings), cfg: &config.Config{BaseURL: "https://help.example.com"}, connections: svc}

	require.False(t, s.connectionsEffective(context.Background()))
	require.Equal(t, 1, strings.Count(buf.String(), "level=ERROR"), buf.String())
	require.Contains(t, buf.String(), admin.KeyMCPEnabled)
}

func decodeOAuthError(t *testing.T, rr *httptest.ResponseRecorder) map[string]string {
	t.Helper()
	var body map[string]string
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &body))
	return body
}

func TestOAuthError(t *testing.T) {
	rr := httptest.NewRecorder()
	oauthError(rr, http.StatusBadRequest, "invalid_grant", "the code is not valid")
	require.Equal(t, http.StatusBadRequest, rr.Code)
	require.Equal(t, "application/json", rr.Header().Get("Content-Type"))
	require.Equal(t, "no-store", rr.Header().Get("Cache-Control"))
	require.Equal(t, "no-cache", rr.Header().Get("Pragma"))
	require.Equal(t, map[string]string{"error": "invalid_grant", "error_description": "the code is not valid"}, decodeOAuthError(t, rr))

	t.Run("no description leaves the field out", func(t *testing.T) {
		rr := httptest.NewRecorder()
		oauthError(rr, http.StatusInternalServerError, "server_error", "")
		require.JSONEq(t, `{"error":"server_error"}`, rr.Body.String())
	})
}

func TestOAuthAllow(t *testing.T) {
	newLimiter := func(store ratelimit.Store, limit int) *ratelimit.Limiter {
		return ratelimit.New(store, "t", limit, time.Minute)
	}

	t.Run("within budget writes nothing", func(t *testing.T) {
		rr := httptest.NewRecorder()
		require.True(t, oauthAllow(context.Background(), rr, newLimiter(newCountingStore(), 2), "k"))
		require.Empty(t, rr.Body.String())
		require.Equal(t, http.StatusOK, rr.Code)
	})

	t.Run("over budget is an RFC-shaped 429", func(t *testing.T) {
		l := newLimiter(newCountingStore(), 1)
		require.True(t, oauthAllow(context.Background(), httptest.NewRecorder(), l, "k"))

		rr := httptest.NewRecorder()
		require.False(t, oauthAllow(context.Background(), rr, l, "k"))
		require.Equal(t, http.StatusTooManyRequests, rr.Code)
		require.Equal(t, "application/json", rr.Header().Get("Content-Type"))
		require.Equal(t, "no-store", rr.Header().Get("Cache-Control"))
		require.Equal(t, "no-cache", rr.Header().Get("Pragma"))
		require.Equal(t, "60", rr.Header().Get("Retry-After"), "the whole seconds left in this key's window")
		require.Equal(t, map[string]string{
			"error":             "temporarily_unavailable",
			"error_description": "too many requests; try again later",
		}, decodeOAuthError(t, rr))
	})

	t.Run("a counter fault refuses with server_error and says nothing of the cause", func(t *testing.T) {
		store := newCountingStore()
		store.err = errors.New("pq: password authentication failed for user helpdesk")
		rr := httptest.NewRecorder()
		require.False(t, oauthAllow(context.Background(), rr, newLimiter(store, 5), "k"))
		require.Equal(t, http.StatusInternalServerError, rr.Code)
		require.JSONEq(t, `{"error":"server_error"}`, rr.Body.String())
		require.Equal(t, "no-store", rr.Header().Get("Cache-Control"))
		require.Empty(t, rr.Header().Get("Retry-After"))
	})
}

// oauthLimitKey is also where the server notices it is probably behind a proxy
// it was not told about: OAuth requests arriving from a private or
// loopback address while TRUSTED_PROXIES is empty and BASE_URL names a real
// host. Every limit and pending-request cap is then keyed on the proxy's
// address, so the security warning trusted_proxies_unset says so. A field on the
// Server, per process, never global state.
func TestOAuthLimitKey_NoticesAnUnlistedProxy(t *testing.T) {
	cases := []struct {
		name    string
		remote  string
		baseURL string
		proxies []string
		want    bool
	}{
		{"private v4", "10.1.2.3:5000", "https://help.example.com", nil, true},
		{"another private v4", "192.168.0.7:5000", "https://help.example.com", nil, true},
		{"172.16 private", "172.20.0.2:5000", "https://help.example.com", nil, true},
		{"loopback v4", "127.0.0.1:5000", "https://help.example.com", nil, true},
		{"loopback v6", "[::1]:5000", "https://help.example.com", nil, true},
		{"unique local v6", "[fd12:3456::1]:5000", "https://help.example.com", nil, true},
		{"mapped private", "[::ffff:10.0.0.9]:5000", "https://help.example.com", nil, true},
		{"a public address", "203.0.113.9:5000", "https://help.example.com", nil, false},
		{"a public v6 address", "[2001:db8::1]:5000", "https://help.example.com", nil, false},
		{"proxies are listed", "10.1.2.3:5000", "https://help.example.com", []string{"10.0.0.0/8"}, false},
		{"BASE_URL is loopback (a developer's machine)", "127.0.0.1:5000", "http://localhost:8080", nil, false},
		{"BASE_URL is a loopback address", "10.1.2.3:5000", "http://127.0.0.1:8080", nil, false},
		{"not an address", "not-an-address", "https://help.example.com", nil, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := &config.Config{BaseURL: tc.baseURL}
			for _, p := range tc.proxies {
				cfg.TrustedProxies = append(cfg.TrustedProxies, netip.MustParsePrefix(p))
			}
			s := &Server{cfg: cfg}
			require.False(t, s.trustedProxiesUnset.Load(), "precondition: nothing noticed yet")

			r := httptest.NewRequest(http.MethodGet, "/", nil)
			r.RemoteAddr = tc.remote
			_ = s.oauthLimitKey(r)

			require.Equal(t, tc.want, s.trustedProxiesUnset.Load())
		})
	}

	t.Run("once noticed it stays, and one Server's flag is not another's", func(t *testing.T) {
		a, b := keyServer(), keyServer()
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.RemoteAddr = "10.0.0.1:1"
		_ = a.oauthLimitKey(r)
		r.RemoteAddr = "203.0.113.9:1"
		_ = a.oauthLimitKey(r)
		require.True(t, a.trustedProxiesUnset.Load())
		require.False(t, b.trustedProxiesUnset.Load())
	})
}
