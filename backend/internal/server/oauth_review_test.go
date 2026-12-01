package server_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"testing"
	"testing/fstest"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/config"
	"github.com/publiciallc/go-help-desk/backend/internal/server"
)

// The tests the H6 review of the HTTP layer asked for. They are grouped here,
// not scattered, so the reasoning for each rule is in one place.

// rowsCharged is the highest count in any rate_limit_counters row under prefix:
// what the limiter would say is spent.
func rowsCharged(t *testing.T, h *harness, prefix string) int {
	t.Helper()
	most := 0
	for _, n := range rateRows(t, h, prefix) {
		most = max0(most, n)
	}
	return most
}

// --- registration limits cannot be beaten by parallel requests ---------------

// The limits must hold when requests overlap: with "check, create, charge" all
// 50 read a count under the budget, all created a row, and all charged
// afterwards. Charging first makes the database's counter the arbiter.
func TestRegister_ParallelRequestsCannotBeatTheLimits(t *testing.T) {
	h, cleanup := newCommittedHarness(t)
	defer cleanup()
	connectionsOn(t, h)

	const burst = 50
	codes := make([]int, burst)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := range codes {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			// One address, one name, a different redirect each: every one is
			// new metadata, so every one that is let through creates a client.
			rr := h.reg(t, app("Burst", fmt.Sprintf("https://x.example/cb%d", i)))
			codes[i] = rr.Code
		}()
	}
	close(start)
	wg.Wait()

	created, limited := 0, 0
	for i, c := range codes {
		switch c {
		case http.StatusCreated:
			created++
		case http.StatusTooManyRequests:
			limited++
		default:
			t.Fatalf("request %d: unexpected status %d", i, c)
		}
	}
	require.Equal(t, 20, created, "the budget is 20 an hour per name")
	require.Equal(t, burst-20, limited)
}

// Charge first means a request that creates nothing must give its attempt back:
// an app re-registering the same metadata, a refusal, a limit hit.
func TestRegister_NothingCreatedRefundsTheCharge(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)

	// Identical metadata again and again: one client, one charge.
	for i := 0; i < 5; i++ {
		require.Equal(t, http.StatusCreated, h.reg(t, app("Same", "https://x.example/cb")).Code)
	}
	require.Equal(t, 1, rowsCharged(t, h, "oauth-register:"), "the name bucket")
	require.Equal(t, 1, rowsCharged(t, h, "oauth-register-addr:"), "the address bucket")

	// A validation refusal charges nothing.
	for i := 0; i < 5; i++ {
		requireOAuthError(t, h.reg(t, app("Bad", "http://x.example/cb")), http.StatusBadRequest, "invalid_redirect_uri")
		requireOAuthError(t, h.reg(t, `{"client_name": broken`), http.StatusBadRequest, "invalid_client_metadata")
	}
	require.Equal(t, 1, rowsCharged(t, h, "oauth-register:"))
	require.Equal(t, 1, rowsCharged(t, h, "oauth-register-addr:"))

	// A request the limiter itself refused is not charged either: the count
	// stays at the budget however long the flood goes on.
	for i := 0; i < 25; i++ {
		h.reg(t, app("Flood", fmt.Sprintf("https://x.example/f%d", i)))
	}
	require.Equal(t, 20, rowsCharged(t, h, "oauth-register:"))
}

// --- the log never holds a credential --------------------------------------

// The token endpoint carries the most secrets. Whatever the outcome (a normal
// exchange, a replay, a refresh, a grace refusal, a limiter fault) none of
// them may be written to the log, even at DEBUG.
func TestToken_LogsNoSecrets(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	c := h.newApp(t, "Claude")
	logs := captureLogs(t)

	rr := h.oauthAuthorize(t, authQuery(c, "state", "state-secret-1"))
	handle, binding := handleAndBinding(t, rr)
	code := h.approve(t, rr).Query().Get("code")

	secrets := []string{code, pkceVerifier, handle, binding, "client-secret-value", "ghd_at_", "ghd_rt_"}

	// A normal exchange.
	ok := h.exchange(t, c, code, "client_secret", "client-secret-value")
	require.Equal(t, http.StatusOK, ok.Code, ok.Body.String())
	access, refresh := jsonOf(t, ok)["access_token"].(string), jsonOf(t, ok)["refresh_token"].(string)
	secrets = append(secrets, access, refresh)

	// A refresh, the refresh again (grace), a replay of the code (which ends
	// the connection), a wrong verifier.
	rr2 := h.refresh(t, c, refresh)
	require.Equal(t, http.StatusOK, rr2.Code, rr2.Body.String())
	access2, refresh2 := jsonOf(t, rr2)["access_token"].(string), jsonOf(t, rr2)["refresh_token"].(string)
	secrets = append(secrets, access2, refresh2)
	h.refresh(t, c, refresh)
	h.exchange(t, c, code)
	h.exchange(t, c, "wrong-code-value", "code_verifier", "wrong-verifier-value")
	secrets = append(secrets, "wrong-code-value", "wrong-verifier-value")

	// A limiter fault: the error is logged, and says nothing of the request.
	h.rateFault.err = fmt.Errorf("counter store down")
	fault := h.exchange(t, c, "code-during-fault", "code_verifier", "verifier-during-fault")
	requireOAuthError(t, fault, http.StatusInternalServerError, "server_error")
	secrets = append(secrets, "code-during-fault", "verifier-during-fault")
	h.rateFault.err = nil

	require.Contains(t, logs.String(), "counter store down", "the fault itself is logged")
	for _, s := range secrets {
		require.NotContains(t, logs.String(), s)
	}
}

func TestRevoke_LogsNoSecrets(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	c := h.newApp(t, "Claude")
	access, refresh := h.issue(t, c)
	logs := captureLogs(t)

	other := h.newApp(t, "Other", "https://other.example/cb")
	// Another app's attempt, an unknown token, a limiter fault, then the real one.
	h.revoke(t, url.Values{"token": {refresh}, "client_id": {other.ClientID}})
	h.revoke(t, url.Values{"token": {"ghd_rt_unknown-token-value"}, "client_id": {c.ClientID}})
	h.rateFault.err = fmt.Errorf("counter store down")
	h.revoke(t, url.Values{"token": {"token-during-fault"}, "client_id": {c.ClientID}})
	h.rateFault.err = nil
	requireRevoked200(t, h.revoke(t, url.Values{"token": {access}, "client_id": {c.ClientID}}))

	require.Contains(t, logs.String(), "counter store down")
	for _, s := range []string{access, refresh, "ghd_at_", "ghd_rt_", "unknown-token-value", "token-during-fault"} {
		require.NotContains(t, logs.String(), s)
	}
}

// Through the root mux, the router every real request takes, no cookie value
// reaches a log line: not the binding the server sets, and not one the browser
// sends back. (The shared requestLogger, which writes Set-Cookie at debug on
// /api and /mcp, is fixed by the request-policy package; this router has its
// own logger, and the test holds it to that.)
func TestOAuthRouter_NeverLogsACookieValue(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	c := h.newApp(t, "Claude")
	logs := captureLogs(t)

	rr := h.oauthAuthorize(t, authQuery(c))
	handle, binding := handleAndBinding(t, rr)
	sent := h.oauthAuthorize(t, authQuery(c), func(q *oauthReq) {
		q.header = map[string]string{"Cookie": "__Host-ghd_connect=" + binding + "; ghd_session=session-cookie-secret"}
	})
	require.Equal(t, http.StatusFound, sent.Code)
	setBy := bindingCookie(sent).Value

	for _, s := range []string{binding, setBy, handle, "session-cookie-secret"} {
		require.NotContains(t, logs.String(), s)
	}
	require.Contains(t, logs.String(), "/oauth/authorize", "the request itself is still logged")
}

// --- the issuer is one thing -------------------------------------------------

// The service's issuer, the metadata's, and the resource the token endpoint
// checks must be the same string for every BASE_URL, including one with a
// default port and capitals, where TrimSuffix and server.Issuer differ.
func TestIssuer_MetadataIssAndResourceAgree(t *testing.T) {
	const baseURL = "HTTPS://Help.Example.COM:443"
	want, ok := server.Issuer(baseURL)
	require.True(t, ok)
	require.Equal(t, "https://help.example.com", want)

	h, cleanup := harnessWithBaseURL(t, baseURL)
	defer cleanup()
	connectionsOn(t, h)

	// Discovery.
	as := jsonOf(t, h.oauth(t, oauthReq{path: "/.well-known/oauth-authorization-server"}))
	require.Equal(t, want, as["issuer"])
	prm := jsonOf(t, h.oauth(t, oauthReq{path: "/.well-known/oauth-protected-resource/mcp"}))
	require.Equal(t, want+"/mcp", prm["resource"])

	// A client asks for the resource the document names; it is accepted at
	// authorize and at the token endpoint, and the redirect's iss is the issuer.
	c := h.newApp(t, "Claude")
	resource := prm["resource"].(string)
	rr := h.oauthAuthorize(t, authQuery(c, "resource", resource))
	req := h.requireStored(t, rr)
	require.Nil(t, req.ErrorCode, "the resource the metadata names is accepted")
	redirect := h.approve(t, rr)
	require.Equal(t, want, redirect.Query().Get("iss"))

	tok := h.exchange(t, c, redirect.Query().Get("code"), "resource", resource)
	require.Equal(t, http.StatusOK, tok.Code, tok.Body.String())
	rt := jsonOf(t, tok)["refresh_token"].(string)
	require.Equal(t, http.StatusOK, h.refresh(t, c, rt, "resource", resource).Code)
}

// --- Basic client authentication ---------------------------------------------

func oauthBasicHeader(user string) map[string]string {
	return map[string]string{"Authorization": "Basic " + base64.StdEncoding.EncodeToString([]byte(user+":ignored"))}
}

// A client authenticates one way (RFC 6749 section 2.3). A Basic username that
// is not the body's client_id is an ambiguous request, not a tie the body wins.
func TestToken_BasicUsernameMustMatchBodyClientID(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	c := h.newApp(t, "Claude")
	other := h.newApp(t, "Other", "https://other.example/cb")
	code := h.codeFor(t, c)

	f := url.Values{"grant_type": {"authorization_code"}, "code": {code}, "client_id": {c.ClientID},
		"code_verifier": {pkceVerifier}, "redirect_uri": {c.RedirectURIs[0]}}
	rr := h.tokenReq(t, f, func(q *oauthReq) { q.header = oauthBasicHeader(other.ClientID) })
	requireOAuthError(t, rr, http.StatusBadRequest, "invalid_request")
	require.Empty(t, rr.Header().Get("WWW-Authenticate"), "this is not a failed authentication")

	// The code was never touched; the same username as the body is fine.
	rr = h.tokenReq(t, f, func(q *oauthReq) { q.header = oauthBasicHeader(c.ClientID) })
	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
}

// RFC 6749 section 5.2: when the client tried to authenticate with the
// Authorization header, a 401 carries the challenge, whichever of the two
// places the client_id came from.
func TestToken_InvalidClientCarriesChallengeWhenBasicWasPresented(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	unknown := "ghd_pc_" + strings.Repeat("0", 32)

	// client_id in the body, unknown, and the same name in Basic.
	f := url.Values{"grant_type": {"authorization_code"}, "code": {"x"}, "client_id": {unknown}, "code_verifier": {"y"}}
	rr := h.tokenReq(t, f, func(q *oauthReq) { q.header = oauthBasicHeader(unknown) })
	requireOAuthError(t, rr, http.StatusUnauthorized, "invalid_client")
	require.Contains(t, rr.Header().Get("WWW-Authenticate"), `Basic realm=`)

	// Basic alone, unknown.
	f.Del("client_id")
	rr = h.tokenReq(t, f, func(q *oauthReq) { q.header = oauthBasicHeader(unknown) })
	requireOAuthError(t, rr, http.StatusUnauthorized, "invalid_client")
	require.Contains(t, rr.Header().Get("WWW-Authenticate"), `Basic realm=`)

	// No Authorization header: no challenge.
	f.Set("client_id", unknown)
	rr = h.tokenReq(t, f)
	requireOAuthError(t, rr, http.StatusUnauthorized, "invalid_client")
	require.Empty(t, rr.Header().Get("WWW-Authenticate"))
}

// --- CORS --------------------------------------------------------------------

// A browser client cannot read Retry-After on a 429 or the challenge on a 401
// unless the response exposes them.
func TestOAuthCORS_ExposesRetryAfterAndChallenge(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)

	const want = "Retry-After, WWW-Authenticate"
	rr := h.oauth(t, oauthReq{path: "/.well-known/oauth-authorization-server", header: map[string]string{"Origin": "https://inspector.example"}})
	require.Equal(t, want, rr.Header().Get("Access-Control-Expose-Headers"))
	for _, path := range []string{"/oauth/register", "/oauth/token", "/oauth/revoke"} {
		rr := h.oauth(t, oauthReq{method: http.MethodOptions, path: path, header: map[string]string{
			"Origin": "https://inspector.example", "Access-Control-Request-Method": "POST"}})
		require.Equal(t, want, rr.Header().Get("Access-Control-Expose-Headers"), path)
	}
	// On the answer that needs it.
	f := url.Values{"grant_type": {"authorization_code"}, "client_id": {"garbage"}}
	rr = h.tokenReq(t, f, func(q *oauthReq) { q.header = oauthBasicHeader("garbage") })
	require.Equal(t, http.StatusUnauthorized, rr.Code)
	require.Equal(t, want, rr.Header().Get("Access-Control-Expose-Headers"))

	// Authorize stays without any CORS header.
	rr = h.oauth(t, oauthReq{path: "/oauth/authorize", header: map[string]string{"Origin": "https://evil.example"}})
	require.Empty(t, rr.Header().Get("Access-Control-Expose-Headers"))
}

// The OAuth CORS policy is for the OAuth router only. /mcp goes through the
// real ProtectMCP chain here, so this fails if the policy ever wraps the whole
// mux, or ProtectMCP starts to grant it.
func TestOAuthCORS_NotOnTheRealMCPChain(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	mux := server.NewRootMux(h.srv, h.srv.ProtectMCP(stub("mcp")), stub("spa"))

	for _, method := range []string{http.MethodGet, http.MethodPost, http.MethodOptions} {
		req := httptest.NewRequest(method, "/mcp", nil)
		req.Header.Set("Origin", "https://evil.example")
		req.Header.Set("Access-Control-Request-Method", "POST")
		rr := httptest.NewRecorder()
		mux.ServeHTTP(rr, req)
		require.Empty(t, rr.Header().Get("Access-Control-Allow-Origin"), method)
		require.Empty(t, rr.Header().Get("Access-Control-Allow-Methods"), method)
		require.Empty(t, rr.Header().Get("Access-Control-Expose-Headers"), method)
		require.Empty(t, rr.Header().Get("X-Stub"), "an anonymous %s never reaches the handler: ProtectMCP ran", method)
		require.GreaterOrEqual(t, rr.Code, 400, method)
	}
}

// --- cookies and awkward paths ------------------------------------------------

// Every OAuth route ignores a session cookie and a foreign Origin: the answer
// with them is the answer without them.
func TestOAuthHandler_IgnoresCookiesOnEveryRoute(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	c := h.newApp(t, "Claude")

	cookie := map[string]string{"Cookie": "ghd_session=whatever", "Origin": "https://evil.example"}
	t.Run("authorize", func(t *testing.T) {
		// Each answer is a new request with a handle of its own, so compare
		// the shape: the same status, the same place, a binding either way.
		plain := h.oauthAuthorize(t, authQuery(c))
		with := h.oauthAuthorize(t, authQuery(c), func(q *oauthReq) { q.header = cookie })
		require.Equal(t, plain.Code, with.Code)
		require.True(t, strings.HasPrefix(with.Header().Get("Location"), "/connect?request="))
		require.NotNil(t, bindingCookie(with))
		require.Empty(t, with.Header().Get("Access-Control-Allow-Origin"))
	})
	for _, q := range []oauthReq{
		{method: http.MethodPost, path: "/oauth/revoke", body: url.Values{"token": {"ghd_at_unknown"}, "client_id": {c.ClientID}}.Encode(), contentType: formType},
		{method: http.MethodPost, path: "/oauth/token", body: url.Values{"grant_type": {"refresh_token"}, "refresh_token": {"ghd_rt_x"}, "client_id": {c.ClientID}}.Encode(), contentType: formType},
	} {
		t.Run(q.path, func(t *testing.T) {
			plain := h.oauth(t, q)
			q.header = cookie
			with := h.oauth(t, q)
			require.Equal(t, plain.Code, with.Code)
			require.Equal(t, plain.Body.String(), with.Body.String())
		})
	}
}

// Paths that try to reach another handler through the root mux. None may get
// the SPA shell or an /api answer; most are the mux's own redirect to the
// cleaned path (which is then judged on its own), the rest a 404 from the
// router or the SPA's refusal.
func TestRootMux_AwkwardPathsNeverReachSPAOrAPI(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	spa := server.NewSPAHandler(fstest.MapFS{
		"index.html": &fstest.MapFile{Data: []byte("<html>SHELL</html>")},
	}, nil, "http://localhost:8080")
	mux := server.NewRootMux(h.srv, stub("mcp"), spa)

	cases := []struct {
		path       string
		wantStatus int
		wantTo     string // Location of a redirect
	}{
		{"//oauth/register", http.StatusTemporaryRedirect, "/oauth/register"},
		{"//.well-known/oauth-authorization-server", http.StatusTemporaryRedirect, "/.well-known/oauth-authorization-server"},
		{"/oauth/../api/v1/site", http.StatusTemporaryRedirect, "/api/v1/site"},
		{"/oauth/%2e%2e/api/v1/site", http.StatusNotFound, ""}, // the mux does not clean an encoded dot segment; the router has no such route
		{"/.well-known/../api/v1/site", http.StatusTemporaryRedirect, "/api/v1/site"},
		{"/oauth/./register", http.StatusTemporaryRedirect, "/oauth/register"},
		{"/oauth/%2e/register", http.StatusNotFound, ""},
		{"/oauth%2Fregister", http.StatusNotFound, ""},
		{"/oauth%2Ftoken", http.StatusNotFound, ""},
		{"/.well-known%2Foauth-authorization-server", http.StatusNotFound, ""},
		{"/mcp%2Fsse", http.StatusNotFound, ""},
		{"/api%2Fv1%2Fsite", http.StatusNotFound, ""},
		{"/oauth/token/", http.StatusNotFound, ""},
		{"/oauth//token", http.StatusTemporaryRedirect, "/oauth/token"},
	}
	for _, tc := range cases {
		t.Run(tc.path, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "http://help.example"+tc.path, nil)
			rr := httptest.NewRecorder()
			mux.ServeHTTP(rr, req)
			require.Equal(t, tc.wantStatus, rr.Code, rr.Body.String())
			if tc.wantTo != "" {
				require.Equal(t, tc.wantTo, rr.Header().Get("Location"))
			}
			require.NotContains(t, rr.Body.String(), "SHELL", "never the SPA")
			require.NotContains(t, rr.Body.String(), "Go Help Desk", "never /api/v1/site")
			require.Empty(t, rr.Header().Get("X-Stub"), "never the MCP handler")
		})
	}
}

// --- scope omitted -------------------------------------------------------------

// Several clients send no scope at all. DESIGN: none, or nothing left, means
// both help desk scopes; it is not an error and it is not "none".
func TestAuthorize_ScopeOmittedMeansBoth(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	c := h.newApp(t, "Claude")

	for name, rawQuery := range map[string]string{
		"absent": authQuery(c),
		"empty":  authQuery(c) + "&scope=",
	} {
		t.Run(name, func(t *testing.T) {
			req := h.requireStored(t, h.oauthAuthorize(t, rawQuery))
			require.Nil(t, req.ErrorCode)
			require.Equal(t, []string{"tickets:read", "tickets:write"}, req.Scopes)
		})
	}
}

// --- the startup notice ----------------------------------------------------------

// Every OAuth limit and pending cap is keyed by the visitor's address as
// ClientAddress decides it. With no TRUSTED_PROXIES that is the connecting
// address, which behind a proxy is the proxy's: say so when connections are on,
// once, at startup. With proxies listed the visitor is found behind them: say
// that instead. Say nothing when connections are off.
func TestConnectionsStartupNotice(t *testing.T) {
	t.Run("on, no trusted proxies", func(t *testing.T) {
		h, cleanup := newHarness(t)
		defer cleanup()
		connectionsOn(t, h)
		var logs bytes.Buffer
		h.srv.LogConnectionsNotice(context.Background(), slog.New(slog.NewTextHandler(&logs, nil)))
		out := logs.String()
		require.Equal(t, 1, strings.Count(out, "\n"), "one line: %s", out)
		require.Contains(t, out, "MCP connections are on")
		require.Contains(t, out, "address")
		require.Contains(t, out, "TRUSTED_PROXIES")
		require.Contains(t, out, "the proxy's address", "without TRUSTED_PROXIES the limits collapse onto the proxy")
	})
	t.Run("on, trusted proxies listed", func(t *testing.T) {
		h, cleanup := newHarnessCfg(t, 0, "", func(c *config.Config) {
			c.TrustedProxies = config.PrefixList{netip.MustParsePrefix("10.0.0.1/32")}
		})
		defer cleanup()
		connectionsOn(t, h)
		var logs bytes.Buffer
		h.srv.LogConnectionsNotice(context.Background(), slog.New(slog.NewTextHandler(&logs, nil)))
		out := logs.String()
		require.Equal(t, 1, strings.Count(out, "\n"), "one line: %s", out)
		require.Contains(t, out, "MCP connections are on")
		require.Contains(t, out, "TRUSTED_PROXIES")
		require.NotContains(t, out, "the proxy's address", "the limits honour TRUSTED_PROXIES: nothing collapses")
		require.NotContains(t, out, "not honoured")
	})
	t.Run("off", func(t *testing.T) {
		h, cleanup := newHarness(t)
		defer cleanup()
		var logs bytes.Buffer
		h.srv.LogConnectionsNotice(context.Background(), slog.New(slog.NewTextHandler(&logs, nil)))
		require.Empty(t, logs.String())
	})
	t.Run("unusable BASE_URL", func(t *testing.T) {
		h, cleanup := harnessWithBaseURL(t, "http://help.example.com")
		defer cleanup()
		connectionsOn(t, h)
		var logs bytes.Buffer
		h.srv.LogConnectionsNotice(context.Background(), slog.New(slog.NewTextHandler(&logs, nil)))
		require.Empty(t, logs.String(), "connections are not effective, so there is nothing to warn about")
	})
}
