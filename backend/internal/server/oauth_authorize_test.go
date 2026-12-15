package server_test

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/connection"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// The PKCE pair of RFC 7636 appendix B.
const (
	pkceVerifier  = "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk"
	pkceChallenge = "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM"
	appCallback   = "https://app.example/cb"
)

// newApp registers an app the way /oauth/register does.
func (h *harness) newApp(t *testing.T, name string, uris ...string) connection.Client {
	t.Helper()
	if len(uris) == 0 {
		uris = []string{appCallback}
	}
	c, _, err := h.connections.Register(context.Background(), connection.RegistrationInput{Name: &name, RedirectURIs: uris})
	require.NoError(t, err)
	return c
}

// authQuery is a valid authorization request for c; kv are overrides as
// key, value pairs, and an empty value removes the parameter.
func authQuery(c connection.Client, kv ...string) string {
	q := url.Values{
		"response_type":         {"code"},
		"client_id":             {c.ClientID},
		"redirect_uri":          {c.RedirectURIs[0]},
		"code_challenge":        {pkceChallenge},
		"code_challenge_method": {"S256"},
		"state":                 {"st-1"},
	}
	for i := 0; i+1 < len(kv); i += 2 {
		if kv[i+1] == "" {
			q.Del(kv[i])
		} else {
			q.Set(kv[i], kv[i+1])
		}
	}
	return q.Encode()
}

func (h *harness) oauthAuthorize(t *testing.T, rawQuery string, mutate ...func(*oauthReq)) *httptest.ResponseRecorder {
	t.Helper()
	q := oauthReq{method: http.MethodGet, path: "/oauth/authorize?" + rawQuery}
	for _, m := range mutate {
		m(&q)
	}
	return h.oauth(t, q)
}

// bindingCookie is the browser's cookie after an authorize answer, nil if none.
func bindingCookie(rr *httptest.ResponseRecorder) *http.Cookie {
	for _, c := range rr.Result().Cookies() {
		if c.Name == "__Host-ghd_connect" || c.Name == "ghd_connect" {
			return c
		}
	}
	return nil
}

// requirePage is "the browser goes to the consent page's page-level error":
// a 302 to /connect?error=<code> and no cookie.
func requirePage(t *testing.T, rr *httptest.ResponseRecorder, code string) {
	t.Helper()
	require.Equal(t, http.StatusFound, rr.Code, rr.Body.String())
	require.Equal(t, "/connect?error="+code, rr.Header().Get("Location"))
	require.Nil(t, bindingCookie(rr), "a page error sets no cookie")
	require.Empty(t, rr.Header().Get("Set-Cookie"))
}

// handleAndBinding reads the two values a stored request hands the browser.
func handleAndBinding(t *testing.T, rr *httptest.ResponseRecorder) (handle, binding string) {
	t.Helper()
	require.Equal(t, http.StatusFound, rr.Code, rr.Body.String())
	loc, err := url.Parse(rr.Header().Get("Location"))
	require.NoError(t, err)
	require.Equal(t, "/connect", loc.Path, "Location: %s", rr.Header().Get("Location"))
	require.Empty(t, loc.Host, "the redirect is relative: it is never built from a Host")
	handle = loc.Query().Get("request")
	require.Len(t, handle, 43, "256 bits as base64url")
	c := bindingCookie(rr)
	require.NotNil(t, c, "the binding cookie is set")
	require.Len(t, c.Value, 43)
	return handle, c.Value
}

// requireStored is "a request was stored and the browser sent to consent": it
// returns what the consent page would read.
func (h *harness) requireStored(t *testing.T, rr *httptest.ResponseRecorder) connection.Request {
	t.Helper()
	handle, binding := handleAndBinding(t, rr)
	req, _, err := h.connections.Lookup(context.Background(), handle, binding, uuid.Nil)
	require.NoError(t, err)
	return req
}

// requireErrorRequest: an app's error is a stored error request, the
// browser goes to the consent page, and nothing goes to the app.
func (h *harness) requireErrorRequest(t *testing.T, rr *httptest.ResponseRecorder, want string) {
	t.Helper()
	req := h.requireStored(t, rr)
	require.NotNil(t, req.ErrorCode, "an error request")
	require.Equal(t, want, *req.ErrorCode)
	loc := rr.Header().Get("Location")
	require.True(t, strings.HasPrefix(loc, "/connect?request="), loc)
	require.NotContains(t, loc, "error=")
	require.NotContains(t, loc, "app.example")
	require.NotContains(t, loc, "127.0.0.1")
}

// approve is the person's Allow, which is the consent page's route: here it goes through
// the Service the route will call, for the person the harness seeds.
func (h *harness) approve(t *testing.T, rr *httptest.ResponseRecorder, scopes ...string) (redirect *url.URL) {
	t.Helper()
	handle, binding := handleAndBinding(t, rr)
	if len(scopes) == 0 {
		scopes = connection.Grantable()
	}
	to, err := h.connections.Approve(context.Background(), connection.ApproveInput{
		Handle: handle, Binding: binding, UserID: h.userID, SessionID: h.liveSession(t, h.userID), ShownRole: user.RoleUser, Scopes: scopes,
	})
	require.NoError(t, err)
	u, err := url.Parse(to)
	require.NoError(t, err)
	return u
}

func TestAuthorize_PendingRequestStoredAndCookieSet(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	c := h.newApp(t, "Claude", "https://app.example/cb")

	rr := h.oauthAuthorize(t, authQuery(c, "scope", "tickets:read", "resource", "http://localhost:8080/mcp/"))
	require.Equal(t, "no-store", rr.Header().Get("Cache-Control"))
	require.Equal(t, "no-cache", rr.Header().Get("Pragma"))
	require.Empty(t, rr.Header().Get("Access-Control-Allow-Origin"), "authorize answers no foreign origin")

	req := h.requireStored(t, rr)
	require.Nil(t, req.ErrorCode)
	require.Equal(t, c.ID, req.Client.ID)
	require.Equal(t, "https://app.example/cb", req.RedirectURI)
	require.True(t, req.RedirectSent)
	require.NotNil(t, req.State)
	require.Equal(t, "st-1", *req.State)
	require.Equal(t, pkceChallenge, req.CodeChallenge)
	require.Equal(t, []string{"tickets:read"}, req.Scopes)
	require.Equal(t, "http://localhost:8080/mcp", req.Resource, "every accepted spelling is stored as the one audience")

	// Without redirect_uri, with one registered: the registered one, not sent.
	rr = h.oauthAuthorize(t, authQuery(c, "redirect_uri", ""))
	req = h.requireStored(t, rr)
	require.Equal(t, "https://app.example/cb", req.RedirectURI)
	require.False(t, req.RedirectSent)
	require.Equal(t, connection.Grantable(), req.Scopes, "no scope means both")
}

func TestAuthorize_NeverMarksClientUsed(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	c := h.newApp(t, "Claude")

	for _, q := range []string{authQuery(c), authQuery(c, "response_type", "token"), authQuery(c, "code_challenge", "")} {
		require.Equal(t, http.StatusFound, h.oauthAuthorize(t, q).Code)
	}
	got, err := h.connections.Client(context.Background(), c.ClientID)
	require.NoError(t, err)
	require.Nil(t, got.LastUsedAt, "a GET cannot make a client look used")
}

// no error is ever redirected to an app, whatever the app.
func TestAuthorize_ErrorsNeverRedirect(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)

	web := h.newApp(t, "Web app", "https://web.example/cb")
	loopback := h.newApp(t, "Local app", "http://127.0.0.1:5000/cb")
	// An app that has had a code exchanged: "redeemed" proves nothing, so it
	// is treated like any other.
	used := h.newApp(t, "Used app", "https://used.example/cb")
	code := h.codeFor(t, used)
	require.Equal(t, http.StatusOK, h.exchange(t, used, code).Code)
	got, err := h.connections.Client(context.Background(), used.ClientID)
	require.NoError(t, err)
	require.NotNil(t, got.LastUsedAt)

	cases := []struct {
		name string
		q    []string
		want string
	}{
		{"response_type token", []string{"response_type", "token"}, "unsupported_response_type"},
		{"response_type missing", []string{"response_type", ""}, "unsupported_response_type"},
		{"request object", []string{"request", "eyJhbGciOiJub25lIn0."}, "invalid_request"},
		{"request_uri", []string{"request_uri", "https://x.example/r"}, "invalid_request"},
		{"challenge missing", []string{"code_challenge", ""}, "invalid_request"},
		{"challenge short", []string{"code_challenge", "abc"}, "invalid_request"},
		{"method plain", []string{"code_challenge_method", "plain"}, "invalid_request"},
		{"method missing", []string{"code_challenge_method", ""}, "invalid_request"},
		{"state NUL", []string{"state", "a\x00b"}, "invalid_request"},
		{"state not UTF-8", []string{"state", "\xff\xfe"}, "invalid_request"},
		{"state too long", []string{"state", strings.Repeat("a", 1025)}, "invalid_request"},
		{"scope outside grantable", []string{"scope", "tickets:read settings:write"}, "invalid_scope"},
		{"resource elsewhere", []string{"resource", "https://other.example/mcp"}, "invalid_target"},
	}
	// Each case has an address of its own: ten stored requests per (address,
	// app) is a cap, and these are about what is stored, not about the cap.
	n := 0
	for _, app := range []connection.Client{web, loopback, used} {
		for _, tc := range cases {
			n++
			addr := fmt.Sprintf("198.51.100.%d:4000", n)
			t.Run(*app.Name+"/"+tc.name, func(t *testing.T) {
				rr := h.oauthAuthorize(t, authQuery(app, tc.q...), from(addr))
				h.requireErrorRequest(t, rr, tc.want)
			})
		}
	}
}

// The consent page's "Return to <host>" link is built from the row. What this
// endpoint owes it is the row: the error, the state and the redirect it will
// carry (and iss, which the Service adds from its issuer).
func TestAuthorize_ErrorRequestShowsReturnLink(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	c := h.newApp(t, "Claude", "https://app.example/cb")

	rr := h.oauthAuthorize(t, authQuery(c, "response_type", "token", "state", "keep-me"))
	req := h.requireStored(t, rr)
	require.Equal(t, "unsupported_response_type", *req.ErrorCode)
	require.NotNil(t, req.State)
	require.Equal(t, "keep-me", *req.State)
	require.Equal(t, "https://app.example/cb", req.RedirectURI)
	require.Equal(t, "http://localhost:8080", h.connections.Issuer())

	// A state the app must never hear is never stored.
	rr = h.oauthAuthorize(t, authQuery(c, "state", "a\x00b"))
	req = h.requireStored(t, rr)
	require.Equal(t, "invalid_request", *req.ErrorCode)
	require.Nil(t, req.State, "an invalid state is never stored or echoed")
}

func TestAuthorize_MalformedClientIDAndState(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	c := h.newApp(t, "Claude")

	for _, id := range []string{"x", "", "ghd_pc_" + strings.Repeat("A", 32), "ghd_pc_" + strings.Repeat("a", 31), "ghd_pc_" + strings.Repeat("a", 33), "ghd_pc_" + strings.Repeat("g", 32), "'; DROP TABLE users;--"} {
		rr := h.oauthAuthorize(t, authQuery(c, "client_id", id))
		requirePage(t, rr, "unknown_app")
	}
	// Absent altogether.
	q := url.Values{"response_type": {"code"}}
	requirePage(t, h.oauthAuthorize(t, q.Encode()), "unknown_app")

	// ?state=%00 is invalid_request, not a 500.
	rr := h.oauthAuthorize(t, authQuery(c)+"&state=%00")
	// authQuery already holds a state, so this one is a repeated parameter.
	requirePage(t, rr, "invalid_request")
	rr = h.oauthAuthorize(t, authQuery(c, "state", "")+"&state=%00")
	h.requireErrorRequest(t, rr, "invalid_request")
	rr = h.oauthAuthorize(t, authQuery(c, "state", "")+"&state=%ff")
	h.requireErrorRequest(t, rr, "invalid_request")
}

// A client removed between the Service's read and its insert is the
// unknown_app page. The harness cannot interpose between the two statements
// (the Service tests do: TestAuthorize_ClientGoneUnderTheInsertIsUnknownApp),
// so this pins the end of it: a client that is gone is the page, never a 500
// and never a stored request.
func TestAuthorize_ClientGoneBetweenReadAndInsert(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	c := h.newApp(t, "Claude")

	_, err := h.tx.Exec(`DELETE FROM oauth_public_clients WHERE client_id = $1`, c.ClientID)
	require.NoError(t, err)
	requirePage(t, h.oauthAuthorize(t, authQuery(c)), "unknown_app")
	var n int
	require.NoError(t, h.tx.QueryRow(`SELECT count(*) FROM oauth_authorization_requests`).Scan(&n))
	require.Zero(t, n)
}

func TestAuthorize_UnknownClientOrBadRedirectNeverRedirects(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	one := h.newApp(t, "One", "https://one.example/cb")
	two := h.newApp(t, "Two", "https://two.example/a", "https://two.example/b")

	unknown := connection.Client{ClientID: "ghd_pc_" + strings.Repeat("0", 32), RedirectURIs: []string{appCallback}}
	requirePage(t, h.oauthAuthorize(t, authQuery(unknown)), "unknown_app")

	cases := []struct {
		name string
		q    string
	}{
		{"not registered", authQuery(one, "redirect_uri", "https://evil.example/cb")},
		{"registered, different path", authQuery(one, "redirect_uri", "https://one.example/other")},
		{"registered, different query", authQuery(one, "redirect_uri", "https://one.example/cb?x=1")},
		{"missing with two registered", authQuery(two, "redirect_uri", "")},
		{"http for a web redirect", authQuery(one, "redirect_uri", "http://one.example/cb")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rr := h.oauthAuthorize(t, tc.q)
			requirePage(t, rr, "bad_redirect")
			require.NotContains(t, rr.Header().Get("Location"), "evil.example")
		})
	}
	// A page error outranks an app error: a bad redirect is never "invalid_request".
	requirePage(t, h.oauthAuthorize(t, authQuery(one, "redirect_uri", "https://evil.example/cb", "response_type", "token")), "bad_redirect")
}

func TestAuthorize_PlainPKCERefused(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	c := h.newApp(t, "Claude")
	h.requireErrorRequest(t, h.oauthAuthorize(t, authQuery(c, "code_challenge_method", "plain")), "invalid_request")
	h.requireErrorRequest(t, h.oauthAuthorize(t, authQuery(c, "code_challenge_method", "s256")), "invalid_request")
}

func TestAuthorize_MissingChallengeRefused(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	c := h.newApp(t, "Claude")
	h.requireErrorRequest(t, h.oauthAuthorize(t, authQuery(c, "code_challenge", "")), "invalid_request")
	// 43 base64url characters exactly: 42, 44 and a character outside the set are refused.
	for _, bad := range []string{strings.Repeat("a", 42), strings.Repeat("a", 44), strings.Repeat("a", 42) + "+", strings.Repeat("a", 42) + "="} {
		h.requireErrorRequest(t, h.oauthAuthorize(t, authQuery(c, "code_challenge", bad)), "invalid_request")
	}
	require.Equal(t, http.StatusFound, h.oauthAuthorize(t, authQuery(c, "code_challenge", strings.Repeat("a", 43))).Code)
}

func TestAuthorize_InvalidScopeAndTarget(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	c := h.newApp(t, "Claude")

	h.requireErrorRequest(t, h.oauthAuthorize(t, authQuery(c, "scope", "settings:write")), "invalid_scope")
	h.requireErrorRequest(t, h.oauthAuthorize(t, authQuery(c, "scope", "tickets:read users:write")), "invalid_scope")
	// Strings that are not help desk scopes are ignored (OIDC words).
	req := h.requireStored(t, h.oauthAuthorize(t, authQuery(c, "scope", "openid profile offline_access tickets:read")))
	require.Equal(t, []string{"tickets:read"}, req.Scopes)
	req = h.requireStored(t, h.oauthAuthorize(t, authQuery(c, "scope", "tickets:write")))
	require.Equal(t, connection.Grantable(), req.Scopes, "write implies read")
	req = h.requireStored(t, h.oauthAuthorize(t, authQuery(c, "scope", "openid")))
	require.Equal(t, connection.Grantable(), req.Scopes, "nothing left means both")

	// Ten stored requests per (address, app) is a cap: each group has an app of its own.
	c = h.newApp(t, "Claude targets", "https://targets.example/cb")
	for _, bad := range []string{"https://other.example/mcp", "http://localhost:8080/mcp/other", "http://localhost:8080/mcp?x=1", "http://localhost:9999/mcp", "ftp://localhost:8080/mcp", "http://localhost:8080/api"} {
		h.requireErrorRequest(t, h.oauthAuthorize(t, authQuery(c, "resource", bad)), "invalid_target")
	}
	c = h.newApp(t, "Claude audiences", "https://audiences.example/cb")
	for _, ok := range []string{"http://localhost:8080", "http://localhost:8080/", "http://localhost:8080/mcp", "http://localhost:8080/mcp/", "http://localhost:8080/mcp/sse", "HTTP://LOCALHOST:8080/mcp"} {
		req := h.requireStored(t, h.oauthAuthorize(t, authQuery(c, "resource", ok)))
		require.Nil(t, req.ErrorCode, ok)
		require.Equal(t, "http://localhost:8080/mcp", req.Resource, ok)
	}
}

func TestAuthorize_LoopbackAnyPort(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	c := h.newApp(t, "Local app", "http://127.0.0.1:5000/callback")

	req := h.requireStored(t, h.oauthAuthorize(t, authQuery(c, "redirect_uri", "http://127.0.0.1:61234/callback")))
	require.Nil(t, req.ErrorCode)
	require.Equal(t, "http://127.0.0.1:61234/callback", req.RedirectURI, "the port the app is listening on now")

	// The port is the only freedom.
	requirePage(t, h.oauthAuthorize(t, authQuery(c, "redirect_uri", "http://127.0.0.1:61234/other")), "bad_redirect")
	requirePage(t, h.oauthAuthorize(t, authQuery(c, "redirect_uri", "http://localhost:61234/callback")), "bad_redirect")
	requirePage(t, h.oauthAuthorize(t, authQuery(c, "redirect_uri", "https://127.0.0.1:61234/callback")), "bad_redirect")
}

// The help desk's own host is never a place to return to (a code on a help
// desk page could leak through Referer). Register refuses it; a row that got
// there another way (an earlier BASE_URL) is refused here too.
func TestAuthorize_OwnHostRedirectRefused(t *testing.T) {
	for _, tc := range []struct{ base, redirect string }{
		{"https://help.example.com", "https://help.example.com/callback"},
		{"http://localhost:8080", "http://localhost:8080/callback"},
	} {
		t.Run(tc.base, func(t *testing.T) {
			h, cleanup := harnessWithBaseURL(t, tc.base)
			defer cleanup()
			connectionsOn(t, h)

			id, err := connection.NewClientID()
			require.NoError(t, err)
			name := "Squatter"
			err = h.connAtomic.InTx(context.Background(), func(st connection.Store, _ audit.Store) error {
				return st.InsertClient(context.Background(), connection.NewClient{
					ID: uuid.New(), ClientID: id, Name: &name, RedirectURIs: []string{tc.redirect},
					MetadataHash: connection.MetadataHash(&name, []string{tc.redirect}, nil, nil),
				}, connection.MaxUnusedClients)
			})
			require.NoError(t, err)
			c := connection.Client{ClientID: id, RedirectURIs: []string{tc.redirect}}
			requirePage(t, h.oauthAuthorize(t, authQuery(c)), "bad_redirect")
		})
	}
}

func TestAuthorize_AllowListEntryForms(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)

	claude := h.newApp(t, "Claude", "https://claude.ai/api/mcp/auth_callback")
	other := h.newApp(t, "Other", "https://other.example/cb")
	local := h.newApp(t, "Local", "http://localhost:3000/cb")
	prefixed := h.newApp(t, "Prefixed", "https://prefix.example/api/mcp/auth_callback")
	// The list is checked again at authorize: it can change after registration.
	set := func(raw string) {
		require.NoError(t, h.adminSvc.SetRaw(context.Background(), admin.KeyMCPConnectionRedirectHosts, []byte(raw)))
	}

	t.Run("absent and empty mean no restriction", func(t *testing.T) {
		for _, c := range []connection.Client{claude, other, local} {
			require.Equal(t, http.StatusFound, h.oauthAuthorize(t, authQuery(c)).Code)
			require.NotNil(t, bindingCookie(h.oauthAuthorize(t, authQuery(c))), *c.Name)
		}
		set(`[]`)
		require.NotNil(t, bindingCookie(h.oauthAuthorize(t, authQuery(other))))
	})
	t.Run("exact URI", func(t *testing.T) {
		set(`["https://claude.ai/api/mcp/auth_callback"]`)
		require.NotNil(t, bindingCookie(h.oauthAuthorize(t, authQuery(claude))))
		requirePage(t, h.oauthAuthorize(t, authQuery(other)), "bad_redirect")
		requirePage(t, h.oauthAuthorize(t, authQuery(local)), "bad_redirect")
	})
	t.Run("prefix ending in a slash", func(t *testing.T) {
		set(`["https://prefix.example/api/mcp/"]`)
		require.NotNil(t, bindingCookie(h.oauthAuthorize(t, authQuery(prefixed))))
		requirePage(t, h.oauthAuthorize(t, authQuery(other)), "bad_redirect")
	})
	t.Run("bare host", func(t *testing.T) {
		set(`["claude.ai"]`)
		require.NotNil(t, bindingCookie(h.oauthAuthorize(t, authQuery(claude))))
		requirePage(t, h.oauthAuthorize(t, authQuery(other)), "bad_redirect")
	})
	t.Run("localhost admits every loopback form", func(t *testing.T) {
		set(`["localhost"]`)
		require.NotNil(t, bindingCookie(h.oauthAuthorize(t, authQuery(local, "redirect_uri", "http://localhost:4444/cb"))))
		requirePage(t, h.oauthAuthorize(t, authQuery(claude)), "bad_redirect")
	})
}

// An unreadable restriction must never become no restriction. The allow-list is
// read FIRST, so even a request that would otherwise be unknown_app says
// "unavailable".
func TestAuthorize_AllowListUnreadableFailsClosed(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	c := h.newApp(t, "Claude")
	for _, raw := range []string{`{"claude.ai": true}`, `["claude.ai", 5]`, `"claude.ai"`, `["https://x.example/a#frag"]`} {
		require.NoError(t, h.adminSvc.SetRaw(context.Background(), admin.KeyMCPConnectionRedirectHosts, []byte(raw)))
		requirePage(t, h.oauthAuthorize(t, authQuery(c)), "unavailable")
		requirePage(t, h.oauthAuthorize(t, "client_id=nonsense"), "unavailable")
	}
}

func TestAuthorize_RepeatedParam(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	c := h.newApp(t, "Claude")

	for _, extra := range []string{"&scope=tickets:read&scope=tickets:write", "&state=b", "&code_challenge=" + pkceChallenge, "&response_type=code", "&redirect_uri=" + url.QueryEscape(c.RedirectURIs[0])} {
		requirePage(t, h.oauthAuthorize(t, authQuery(c, "scope", "tickets:read")+extra), "invalid_request")
	}
	// A repeated client_id: the page, never an app's error.
	requirePage(t, h.oauthAuthorize(t, authQuery(c)+"&client_id="+c.ClientID), "invalid_request")
	// Distinct parameters are not repeats.
	require.NotNil(t, bindingCookie(h.oauthAuthorize(t, authQuery(c, "scope", "tickets:read")+"&foo=1&bar=2")))
	// A query the server cannot parse is the same page.
	requirePage(t, h.oauthAuthorize(t, authQuery(c)+"&a=%zz"), "invalid_request")
}

// seedRequests inserts n live, unapproved requests for client under originKey,
// directly: the HTTP route is limited to 60 a minute, far below the caps.
func (h *harness) seedRequests(t *testing.T, client, originKey string, n int, salt string) {
	t.Helper()
	_, err := h.tx.Exec(`
		INSERT INTO oauth_authorization_requests
		    (handle_hash, binding_hash, origin_key, client_id, redirect_uri, redirect_sent, code_challenge, scopes, resource, expires_at)
		SELECT encode(sha256((g::text || 'h' || $3::text)::bytea), 'hex'), encode(sha256((g::text || 'b' || $3::text)::bytea), 'hex'),
		       $1, c.id, 'https://app.example/cb', true, repeat('a', 43), ARRAY['tickets:read'], 'http://localhost:8080/mcp',
		       now() + interval '10 minutes'
		FROM oauth_public_clients c, generate_series(1, $2::int) g
		WHERE c.client_id = $4`, originKey, n, salt, client)
	require.NoError(t, err)
}

func TestAuthorize_PendingCaps(t *testing.T) {
	t.Run("per origin and client", func(t *testing.T) {
		h, cleanup := newHarness(t)
		defer cleanup()
		connectionsOn(t, h)
		c, d := h.newApp(t, "One", "https://one.example/cb"), h.newApp(t, "Two", "https://two.example/cb")

		for i := 0; i < connection.MaxPendingPerOriginClient; i++ {
			require.NotNil(t, bindingCookie(h.oauthAuthorize(t, authQuery(c))), "request %d", i)
		}
		requirePage(t, h.oauthAuthorize(t, authQuery(c)), "rate_limited")
		// Error requests count against the same limit.
		requirePage(t, h.oauthAuthorize(t, authQuery(c, "response_type", "token")), "rate_limited")
		// Another app from the same origin is not held up by it.
		require.NotNil(t, bindingCookie(h.oauthAuthorize(t, authQuery(d))))
		// Another origin is not either.
		require.NotNil(t, bindingCookie(h.oauthAuthorize(t, authQuery(c), from("198.51.100.7:1111"))))
	})

	t.Run("approved requests are left out", func(t *testing.T) {
		h, cleanup := newHarness(t)
		defer cleanup()
		connectionsOn(t, h)
		c := h.newApp(t, "One")

		var rrs []*httptest.ResponseRecorder
		for i := 0; i < connection.MaxPendingPerOriginClient; i++ {
			rrs = append(rrs, h.oauthAuthorize(t, authQuery(c)))
		}
		requirePage(t, h.oauthAuthorize(t, authQuery(c)), "rate_limited")
		h.approve(t, rrs[0])
		require.NotNil(t, bindingCookie(h.oauthAuthorize(t, authQuery(c))), "an office behind one address is not used up by people connecting successfully")
		requirePage(t, h.oauthAuthorize(t, authQuery(c)), "rate_limited")
	})

	t.Run("per origin", func(t *testing.T) {
		h, cleanup := newHarness(t)
		defer cleanup()
		connectionsOn(t, h)
		c, other := h.newApp(t, "One", "https://one.example/cb"), h.newApp(t, "Two", "https://two.example/cb")

		h.seedRequests(t, other.ClientID, "192.0.2.1", connection.MaxPendingPerOrigin-1, "a")
		require.NotNil(t, bindingCookie(h.oauthAuthorize(t, authQuery(c))), "the hundredth")
		requirePage(t, h.oauthAuthorize(t, authQuery(c)), "rate_limited")
		requirePage(t, h.oauthAuthorize(t, authQuery(other)), "rate_limited")
		require.NotNil(t, bindingCookie(h.oauthAuthorize(t, authQuery(c), from("198.51.100.7:1111"))), "another origin")
	})

	t.Run("row bound", func(t *testing.T) {
		h, cleanup := newHarness(t)
		defer cleanup()
		connectionsOn(t, h)
		c := h.newApp(t, "One")

		h.seedRequests(t, c.ClientID, "203.0.113.9", connection.MaxPendingTotal-1, "a")
		require.NotNil(t, bindingCookie(h.oauthAuthorize(t, authQuery(c))), "the last row that fits")
		requirePage(t, h.oauthAuthorize(t, authQuery(c)), "rate_limited")
		requirePage(t, h.oauthAuthorize(t, authQuery(c), from("198.51.100.7:1111")), "rate_limited")
	})

	t.Run("an empty origin key is one shared bucket", func(t *testing.T) {
		h, cleanup := newHarness(t)
		defer cleanup()
		connectionsOn(t, h)
		c := h.newApp(t, "One")

		// Not an IP address: oauthLimitKey is "".
		for i := 0; i < connection.MaxPendingPerOriginClient; i++ {
			require.NotNil(t, bindingCookie(h.oauthAuthorize(t, authQuery(c), from("pipe-1"))))
		}
		requirePage(t, h.oauthAuthorize(t, authQuery(c), from("pipe-2")), "rate_limited")
		require.NotNil(t, bindingCookie(h.oauthAuthorize(t, authQuery(c))), "a real address is its own bucket")
	})
}

func TestAuthorize_CookieAttributes(t *testing.T) {
	t.Run("https", func(t *testing.T) {
		h, cleanup := harnessWithBaseURL(t, "https://help.example.com")
		defer cleanup()
		connectionsOn(t, h)
		c := h.newApp(t, "Claude")

		rr := h.oauthAuthorize(t, authQuery(c))
		cookies := rr.Result().Cookies()
		require.Len(t, cookies, 1)
		ck := cookies[0]
		require.Equal(t, "__Host-ghd_connect", ck.Name)
		require.True(t, ck.Secure)
		require.True(t, ck.HttpOnly)
		require.Equal(t, http.SameSiteLaxMode, ck.SameSite)
		require.Equal(t, "/", ck.Path)
		require.Empty(t, ck.Domain, "__Host- forbids a Domain")
		require.Equal(t, 600, ck.MaxAge)
		// The raw header, once: a second one would replace the first in a browser.
		require.Len(t, rr.Header().Values("Set-Cookie"), 1)
		require.Contains(t, rr.Header().Get("Set-Cookie"), "Secure")
	})
	t.Run("loopback http", func(t *testing.T) {
		h, cleanup := newHarness(t)
		defer cleanup()
		connectionsOn(t, h)
		c := h.newApp(t, "Claude")

		rr := h.oauthAuthorize(t, authQuery(c))
		cookies := rr.Result().Cookies()
		require.Len(t, cookies, 1)
		ck := cookies[0]
		require.Equal(t, "ghd_connect", ck.Name, "the __Host- prefix requires Secure, which http cannot have")
		require.False(t, ck.Secure)
		require.True(t, ck.HttpOnly)
		require.Equal(t, http.SameSiteLaxMode, ck.SameSite)
		require.Equal(t, "/", ck.Path)
		require.Equal(t, 600, ck.MaxAge)
	})
	t.Run("a second authorize replaces the cookie", func(t *testing.T) {
		h, cleanup := newHarness(t)
		defer cleanup()
		connectionsOn(t, h)
		c := h.newApp(t, "Claude")
		h1, b1 := handleAndBinding(t, h.oauthAuthorize(t, authQuery(c)))
		h2, b2 := handleAndBinding(t, h.oauthAuthorize(t, authQuery(c)))
		require.NotEqual(t, h1, h2)
		require.NotEqual(t, b1, b2)
	})
}

func TestAuthorize_Limited(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	c := h.newApp(t, "Claude")

	unknown := url.Values{"client_id": {"ghd_pc_" + strings.Repeat("0", 32)}}.Encode()
	for i := 0; i < 60; i++ {
		requirePage(t, h.oauthAuthorize(t, unknown), "unknown_app")
	}
	limited := h.oauthAuthorize(t, unknown)
	requirePage(t, limited, "rate_limited")
	require.Empty(t, limited.Header().Get("Retry-After"), "authorize is a page redirect; it names no wait")
	// The limit comes before the work: a good request from the same address is
	// refused too, and stores nothing.
	requirePage(t, h.oauthAuthorize(t, authQuery(c)), "rate_limited")
	var n int
	require.NoError(t, h.tx.QueryRow(`SELECT count(*) FROM oauth_authorization_requests`).Scan(&n))
	require.Zero(t, n)
	// Another address is its own bucket.
	require.NotNil(t, bindingCookie(h.oauthAuthorize(t, authQuery(c), from("198.51.100.7:1111"))))
	// An IPv6 address counts as its /64.
	for i := 0; i < 60; i++ {
		requirePage(t, h.oauthAuthorize(t, unknown, from("[2001:db8:1:2::1]:1")), "unknown_app")
	}
	requirePage(t, h.oauthAuthorize(t, unknown, from("[2001:db8:1:2:ffff::9]:1")), "rate_limited")
}

// A counter that cannot be read is not "go ahead".
func TestAuthorize_LimiterFaultRefuses(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	c := h.newApp(t, "Claude")
	h.rateFault.err = fmt.Errorf("counter store down")

	rr := h.oauthAuthorize(t, authQuery(c))
	requireOAuthError(t, rr, http.StatusInternalServerError, "server_error")
	require.Nil(t, bindingCookie(rr))
}

func TestAuthorize_OffShowsUnavailablePage(t *testing.T) {
	t.Run("switch off", func(t *testing.T) {
		h, cleanup := newHarness(t)
		defer cleanup()
		c := h.newApp(t, "Claude")
		requirePage(t, h.oauthAuthorize(t, authQuery(c)), "unavailable")
		requirePage(t, h.oauthAuthorize(t, ""), "unavailable")
		require.Empty(t, rateRows(t, h, "oauth-authorize:"), "an unavailable feature counts nothing")
		var n int
		require.NoError(t, h.tx.QueryRow(`SELECT count(*) FROM oauth_authorization_requests`).Scan(&n))
		require.Zero(t, n)

		// Back on, the same request works: nothing was kept.
		connectionsOn(t, h)
		require.NotNil(t, bindingCookie(h.oauthAuthorize(t, authQuery(c))))
	})
	t.Run("BASE_URL not usable", func(t *testing.T) {
		h, cleanup := harnessWithBaseURL(t, "https://help.example.com/desk")
		defer cleanup()
		connectionsOn(t, h)
		c := h.newApp(t, "Claude")
		requirePage(t, h.oauthAuthorize(t, authQuery(c)), "unavailable")
	})
	t.Run("wrong method", func(t *testing.T) {
		h, cleanup := newHarness(t)
		defer cleanup()
		connectionsOn(t, h)
		rr := h.oauth(t, oauthReq{method: http.MethodPost, path: "/oauth/authorize", contentType: "application/x-www-form-urlencoded"})
		requireOAuthError(t, rr, http.StatusMethodNotAllowed, "invalid_request")
		require.Equal(t, "GET", rr.Header().Get("Allow"))
	})
}

// The binding is a secret of the browser that started the request. The request
// logger records Set-Cookie at debug level for session diagnosis; for the OAuth
// router that would write the binding into the log, so it must not.
func TestAuthorize_BindingAndHandleNeverLogged(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	c := h.newApp(t, "Claude")
	var logs bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	defer slog.SetDefault(old)

	rr := h.oauthAuthorize(t, authQuery(c, "state", "secret-state-value"))
	handle, binding := handleAndBinding(t, rr)
	h.oauthAuthorize(t, authQuery(c, "response_type", "token", "state", "secret-state-2"))
	h.oauthAuthorize(t, authQuery(c, "code_challenge", "")+"&x=secret-extra")

	require.NotContains(t, logs.String(), binding)
	require.NotContains(t, logs.String(), handle)
	require.NotContains(t, logs.String(), pkceChallenge)
	require.NotContains(t, logs.String(), "secret-state")
	require.NotContains(t, logs.String(), "secret-extra")
	require.Contains(t, logs.String(), "/oauth/authorize", "the request itself is still logged")
}
