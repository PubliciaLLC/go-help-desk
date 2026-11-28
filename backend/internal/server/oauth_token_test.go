package server_test

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/lib/pq"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/config"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/connection"
)

const formType = "application/x-www-form-urlencoded"

// codeFor runs authorize and the person's Allow and returns the single-use code.
func (h *harness) codeFor(t *testing.T, c connection.Client, scopes ...string) string {
	t.Helper()
	rr := h.authorize(t, authQuery(c))
	code := h.approve(t, rr, scopes...).Query().Get("code")
	require.Len(t, code, 43)
	return code
}

func (h *harness) tokenReq(t *testing.T, f url.Values, mutate ...func(*oauthReq)) *httptest.ResponseRecorder {
	t.Helper()
	q := oauthReq{method: http.MethodPost, path: "/oauth/token", body: f.Encode(), contentType: formType}
	for _, m := range mutate {
		m(&q)
	}
	return h.oauth(t, q)
}

func override(f url.Values, kv []string) url.Values {
	for i := 0; i+1 < len(kv); i += 2 {
		if kv[i+1] == "" {
			f.Del(kv[i])
		} else {
			f.Set(kv[i], kv[i+1])
		}
	}
	return f
}

// exchange is an authorization_code request; kv override its parameters.
func (h *harness) exchange(t *testing.T, c connection.Client, code string, kv ...string) *httptest.ResponseRecorder {
	t.Helper()
	return h.tokenReq(t, override(url.Values{
		"grant_type": {"authorization_code"}, "code": {code}, "client_id": {c.ClientID},
		"code_verifier": {pkceVerifier}, "redirect_uri": {c.RedirectURIs[0]},
	}, kv))
}

func (h *harness) refresh(t *testing.T, c connection.Client, rt string, kv ...string) *httptest.ResponseRecorder {
	t.Helper()
	return h.tokenReq(t, override(url.Values{
		"grant_type": {"refresh_token"}, "refresh_token": {rt}, "client_id": {c.ClientID},
	}, kv))
}

// issue is a whole connection: authorize, Allow, exchange.
func (h *harness) issue(t *testing.T, c connection.Client, scopes ...string) (access, refresh string) {
	t.Helper()
	rr := h.exchange(t, c, h.codeFor(t, c, scopes...))
	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
	b := jsonOf(t, rr)
	return b["access_token"].(string), b["refresh_token"].(string)
}

// requireInvalidGrant is the one answer for every refused grant: the same bytes
// whether the code was wrong, spent, replayed or in grace, so it is no oracle.
func requireInvalidGrant(t *testing.T, rr *httptest.ResponseRecorder) string {
	t.Helper()
	requireOAuthError(t, rr, http.StatusBadRequest, "invalid_grant")
	require.Equal(t, "no-cache", rr.Header().Get("Pragma"))
	return rr.Body.String()
}

func (h *harness) grants(t *testing.T) []connection.Grant {
	t.Helper()
	gs, err := h.connections.ListForUser(context.Background(), h.userID)
	require.NoError(t, err)
	return gs
}

func (h *harness) accessWorks(t *testing.T, access string) bool {
	t.Helper()
	_, err := h.connections.LookupToken(context.Background(), access)
	if err == nil {
		return true
	}
	require.ErrorIs(t, err, connection.ErrNotFound)
	return false
}

func TestToken_IssuesAPair(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	c := h.newApp(t, "Claude")

	rr := h.exchange(t, c, h.codeFor(t, c, "tickets:read"))
	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
	require.Equal(t, "no-store", rr.Header().Get("Cache-Control"))
	require.Equal(t, "no-cache", rr.Header().Get("Pragma"))
	require.Equal(t, "*", rr.Header().Get("Access-Control-Allow-Origin"))
	b := jsonOf(t, rr)
	require.True(t, strings.HasPrefix(b["access_token"].(string), "ghd_at_"))
	require.True(t, strings.HasPrefix(b["refresh_token"].(string), "ghd_rt_"))
	require.Equal(t, "Bearer", b["token_type"])
	require.Equal(t, "tickets:read", b["scope"])
	exp := b["expires_in"].(float64)
	require.InDelta(t, 3600, exp, 10)
	require.True(t, h.accessWorks(t, b["access_token"].(string)))
	require.Len(t, h.grants(t), 1)

	got, err := h.connections.Client(context.Background(), c.ClientID)
	require.NoError(t, err)
	require.NotNil(t, got.LastUsedAt, "an exchange marks the app used")
}

func TestToken_OffIs404(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	c := h.newApp(t, "Claude")
	code := h.codeFor(t, c)

	require.NoError(t, h.adminSvc.SetBool(context.Background(), "mcp_connections_enabled", false))
	rr := h.exchange(t, c, code)
	unrouted := h.oauth(t, oauthReq{method: http.MethodPost, path: "/oauth/nothing", body: "x=1", contentType: formType})
	require.Equal(t, http.StatusNotFound, rr.Code)
	require.Equal(t, unrouted.Body.String(), rr.Body.String(), "the same bytes as a path that does not exist")
	require.Empty(t, rateRows(t, h, "oauth-token:"), "nothing counted")

	// Back on, the code was never touched.
	connectionsOn(t, h)
	require.Equal(t, http.StatusOK, h.exchange(t, c, code).Code)
}

func TestToken_FormOnly(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	c := h.newApp(t, "Claude")
	code := h.codeFor(t, c)
	good := url.Values{"grant_type": {"authorization_code"}, "code": {code}, "client_id": {c.ClientID}, "code_verifier": {pkceVerifier}, "redirect_uri": {c.RedirectURIs[0]}}

	for name, ct := range map[string]string{"json": "application/json", "none": "", "text": "text/plain", "multipart": "multipart/form-data; boundary=x", "garbled": "application/x-www-form-urlencodedx"} {
		rr := h.tokenReq(t, good, func(q *oauthReq) { q.contentType = ct })
		requireOAuthError(t, rr, http.StatusBadRequest, "invalid_request")
		_ = name
	}
	// A JSON body is refused even when it says it is a form.
	rr := h.tokenReq(t, nil, func(q *oauthReq) { q.body = `{"grant_type":"authorization_code"}` })
	requireOAuthError(t, rr, http.StatusBadRequest, "invalid_request")
	// Over 64 KiB.
	rr = h.tokenReq(t, nil, func(q *oauthReq) { q.body = "grant_type=authorization_code&code=" + strings.Repeat("a", 64<<10) })
	requireOAuthError(t, rr, http.StatusBadRequest, "invalid_request")
	// A repeated parameter.
	rr = h.tokenReq(t, nil, func(q *oauthReq) { q.body = good.Encode() + "&code=" + code })
	requireOAuthError(t, rr, http.StatusBadRequest, "invalid_request")
	// A body that does not parse.
	rr = h.tokenReq(t, nil, func(q *oauthReq) { q.body = "grant_type=%zz" })
	requireOAuthError(t, rr, http.StatusBadRequest, "invalid_request")
	// Parameters in the query string are not read.
	rr = h.tokenReq(t, nil, func(q *oauthReq) { q.path = "/oauth/token?" + good.Encode() })
	requireOAuthError(t, rr, http.StatusBadRequest, "invalid_request")
	// Missing pieces.
	for _, drop := range []string{"grant_type", "code", "code_verifier"} {
		f := url.Values{}
		for k, v := range good {
			f[k] = v
		}
		f.Del(drop)
		requireOAuthError(t, h.tokenReq(t, f), http.StatusBadRequest, "invalid_request")
	}
	// None of the refusals above touched the code.
	require.Equal(t, http.StatusOK, h.tokenReq(t, good).Code)

	// A GET is a 405 with Allow: POST.
	rr = h.oauth(t, oauthReq{method: http.MethodGet, path: "/oauth/token"})
	requireOAuthError(t, rr, http.StatusMethodNotAllowed, "invalid_request")
	require.Equal(t, "POST", rr.Header().Get("Allow"))
}

func TestToken_ClientCredentialsUnsupported(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	c := h.newApp(t, "Claude")
	for _, g := range []string{"client_credentials", "password", "implicit", "urn:ietf:params:oauth:grant-type:device_code", "Authorization_Code"} {
		rr := h.tokenReq(t, url.Values{"grant_type": {g}, "client_id": {c.ClientID}, "client_secret": {"s"}})
		requireOAuthError(t, rr, http.StatusBadRequest, "unsupported_grant_type")
	}
}

func TestToken_UnknownClientIsInvalidClient(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	c := h.newApp(t, "Claude")
	code := h.codeFor(t, c)

	for _, id := range []string{"ghd_pc_" + strings.Repeat("0", 32), "garbage", ""} {
		rr := h.exchange(t, c, code, "client_id", id)
		requireOAuthError(t, rr, http.StatusUnauthorized, "invalid_client")
		require.Empty(t, rr.Header().Get("WWW-Authenticate"), "Basic was not used")
		rr = h.refresh(t, c, "ghd_rt_x", "client_id", id)
		requireOAuthError(t, rr, http.StatusUnauthorized, "invalid_client")
	}
	// With Basic, the challenge says so.
	basic := base64.StdEncoding.EncodeToString([]byte("garbage:pw"))
	rr := h.exchange(t, c, code, "client_id", "")
	_ = rr
	rr = h.tokenReq(t, url.Values{"grant_type": {"authorization_code"}, "code": {code}, "code_verifier": {pkceVerifier}},
		func(q *oauthReq) { q.header = map[string]string{"Authorization": "Basic " + basic} })
	requireOAuthError(t, rr, http.StatusUnauthorized, "invalid_client")
	require.Contains(t, rr.Header().Get("WWW-Authenticate"), "Basic")
	// The code was never touched by any of them.
	require.Equal(t, http.StatusOK, h.exchange(t, c, code).Code)
}

func TestToken_IgnoresClientSecretAndBasicPassword(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	c := h.newApp(t, "Claude")

	// client_secret in the body is ignored.
	rr := h.exchange(t, c, h.codeFor(t, c), "client_secret", "whatever")
	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())

	// Basic: the username is the client_id, the password is ignored.
	basic := base64.StdEncoding.EncodeToString([]byte(c.ClientID + ":not-a-secret"))
	f := url.Values{"grant_type": {"authorization_code"}, "code": {h.codeFor(t, c)}, "code_verifier": {pkceVerifier}, "redirect_uri": {c.RedirectURIs[0]}}
	rr = h.tokenReq(t, f, func(q *oauthReq) { q.header = map[string]string{"Authorization": "Basic " + basic} })
	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())

	// The body's client_id wins over a different Basic username.
	other := base64.StdEncoding.EncodeToString([]byte("ghd_pc_" + strings.Repeat("1", 32) + ":x"))
	f.Set("code", h.codeFor(t, c))
	f.Set("client_id", c.ClientID)
	rr = h.tokenReq(t, f, func(q *oauthReq) { q.header = map[string]string{"Authorization": "Basic " + other} })
	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())

	// A Bearer header is not client authentication either.
	f.Set("code", h.codeFor(t, c))
	rr = h.tokenReq(t, f, func(q *oauthReq) { q.header = map[string]string{"Authorization": "Bearer ghd_at_x"} })
	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
}

func TestOAuthToken_IgnoresSessionCookie(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	c := h.newApp(t, "Claude")
	f := url.Values{"grant_type": {"authorization_code"}, "code": {h.codeFor(t, c)}, "client_id": {c.ClientID}, "code_verifier": {pkceVerifier}, "redirect_uri": {c.RedirectURIs[0]}}
	rr := h.tokenReq(t, f, func(q *oauthReq) {
		q.header = map[string]string{"Cookie": "ghd_session=whatever; ghd_connect=x", "Origin": "https://evil.example"}
	})
	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
}

func TestCode_ReplayRevokesConnection(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	c := h.newApp(t, "Claude")
	code := h.codeFor(t, c)

	first := h.exchange(t, c, code)
	require.Equal(t, http.StatusOK, first.Code)
	access := jsonOf(t, first)["access_token"].(string)
	require.True(t, h.accessWorks(t, access))
	require.Len(t, h.grants(t), 1)

	body := requireInvalidGrant(t, h.exchange(t, c, code))
	require.Empty(t, h.grants(t), "a code presented twice ends the connection it produced")
	require.False(t, h.accessWorks(t, access))
	// Never issued: the same answer, byte for byte.
	require.Equal(t, body, requireInvalidGrant(t, h.exchange(t, c, strings.Repeat("z", 43))))
}

func TestCode_MismatchStaysSpent(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	c := h.newApp(t, "Claude", "https://app.example/cb")
	other := h.newApp(t, "Other", "https://other.example/cb")
	code := h.codeFor(t, c)

	// Another app presents the code: refused, and the code is gone.
	requireInvalidGrant(t, h.exchange(t, other, code, "redirect_uri", other.RedirectURIs[0]))
	requireInvalidGrant(t, h.exchange(t, c, code))
	require.Empty(t, h.grants(t), "and a second presentation is a replay")
}

func TestCode_ExpiresIn60s(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	c := h.newApp(t, "Claude")
	code := h.codeFor(t, c)

	var secs float64
	require.NoError(t, h.tx.QueryRow(`SELECT extract(epoch FROM code_expires_at - now()) FROM oauth_authorization_requests WHERE code_hash IS NOT NULL`).Scan(&secs))
	require.InDelta(t, 60, secs, 2)

	_, err := h.tx.Exec(`UPDATE oauth_authorization_requests SET code_expires_at = now() - interval '1 second' WHERE code_hash IS NOT NULL`)
	require.NoError(t, err)
	requireInvalidGrant(t, h.exchange(t, c, code))
	require.NotEmpty(t, h.grants(t), "an expired code is refused; it is not a replay")
}

func TestCode_WrongVerifier(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	c := h.newApp(t, "Claude")

	for _, v := range []string{"wrong", strings.Repeat("a", 43), strings.Repeat("a", 129), pkceVerifier + "x"} {
		code := h.codeFor(t, c)
		requireInvalidGrant(t, h.exchange(t, c, code, "code_verifier", v))
		// The code stays spent: the right verifier now finds nothing.
		requireInvalidGrant(t, h.exchange(t, c, code))
	}
}

func TestToken_RedirectURIRequiredOnlyIfSent(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	c := h.newApp(t, "Claude")

	// Sent at authorize: required, and the same.
	requireInvalidGrant(t, h.exchange(t, c, h.codeFor(t, c), "redirect_uri", ""))
	requireInvalidGrant(t, h.exchange(t, c, h.codeFor(t, c), "redirect_uri", "https://app.example/other"))
	require.Equal(t, http.StatusOK, h.exchange(t, c, h.codeFor(t, c)).Code)

	// Not sent (one registered): not required.
	code := h.approve(t, h.authorize(t, authQuery(c, "redirect_uri", ""))).Query().Get("code")
	require.Equal(t, http.StatusOK, h.exchange(t, c, code, "redirect_uri", "").Code)
}

func TestToken_InvalidTargetSpendsNothing(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	c := h.newApp(t, "Claude")

	t.Run("authorization_code", func(t *testing.T) {
		code := h.codeFor(t, c)
		for _, res := range []string{"https://other.example/mcp", "http://localhost:8080/api", "http://localhost:8080/mcp?x=1"} {
			requireOAuthError(t, h.exchange(t, c, code, "resource", res), http.StatusBadRequest, "invalid_target")
		}
		var used int
		require.NoError(t, h.tx.QueryRow(`SELECT count(*) FROM oauth_authorization_requests WHERE code_used_at IS NOT NULL`).Scan(&used))
		require.Zero(t, used, "the code is untouched, so the app can try again")
		require.Equal(t, http.StatusOK, h.exchange(t, c, code, "resource", "http://localhost:8080/mcp/").Code)
	})
	t.Run("refresh_token", func(t *testing.T) {
		_, rt := h.issue(t, c)
		requireOAuthError(t, h.refresh(t, c, rt, "resource", "https://other.example/mcp"), http.StatusBadRequest, "invalid_target")
		var spent int
		require.NoError(t, h.tx.QueryRow(`SELECT count(*) FROM oauth_tokens WHERE kind = 'refresh' AND used_at IS NOT NULL`).Scan(&spent))
		require.Zero(t, spent)
		require.Equal(t, http.StatusOK, h.refresh(t, c, rt, "resource", "http://localhost:8080/mcp").Code)
	})
}

func TestCode_DisabledOwnerIsInvalidGrant(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	c := h.newApp(t, "Claude")
	code := h.codeFor(t, c)
	_, err := h.tx.Exec(`UPDATE users SET disabled = true WHERE id = $1`, h.userID)
	require.NoError(t, err)

	requireInvalidGrant(t, h.exchange(t, c, code))
	var tokens int
	require.NoError(t, h.tx.QueryRow(`SELECT count(*) FROM oauth_tokens`).Scan(&tokens))
	require.Zero(t, tokens, "no pair for a disabled person")
	require.NotEmpty(t, h.grants(t), "the connection is left for the lifecycle statements")
}

func TestCode_ServiceAccountOwnerIsInvalidGrant(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	c := h.newApp(t, "Claude")
	code := h.codeFor(t, c)
	_, err := h.tx.Exec(`UPDATE users SET service_account = true, password_hash = '' WHERE id = $1`, h.userID)
	require.NoError(t, err)

	requireInvalidGrant(t, h.exchange(t, c, code))
	var tokens int
	require.NoError(t, h.tx.QueryRow(`SELECT count(*) FROM oauth_tokens`).Scan(&tokens))
	require.Zero(t, tokens)
}

func TestToken_GrantDeletedConcurrentlyIsInvalidGrant(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	c := h.newApp(t, "Claude")

	code := h.codeFor(t, c)
	_, err := h.tx.Exec(`DELETE FROM oauth_grants`)
	require.NoError(t, err)
	requireInvalidGrant(t, h.exchange(t, c, code))

	_, rt := h.issue(t, c)
	_, err = h.tx.Exec(`DELETE FROM oauth_grants`)
	require.NoError(t, err)
	requireInvalidGrant(t, h.refresh(t, c, rt))
}

func TestRefresh_Rotates(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	c := h.newApp(t, "Claude")
	at, rt := h.issue(t, c)

	rr := h.refresh(t, c, rt)
	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
	require.Equal(t, "no-store", rr.Header().Get("Cache-Control"))
	b := jsonOf(t, rr)
	require.NotEqual(t, at, b["access_token"])
	require.NotEqual(t, rt, b["refresh_token"])
	require.True(t, strings.HasPrefix(b["refresh_token"].(string), "ghd_rt_"))
	require.Equal(t, "Bearer", b["token_type"])
	require.Equal(t, "tickets:read tickets:write", b["scope"])
	require.True(t, h.accessWorks(t, b["access_token"].(string)))
	// The refresh token is no access token.
	_, err := h.connections.LookupToken(context.Background(), b["refresh_token"].(string))
	require.ErrorIs(t, err, connection.ErrNotFound)
	// The new one rotates again.
	require.Equal(t, http.StatusOK, h.refresh(t, c, b["refresh_token"].(string)).Code)
}

func TestRefresh_GraceWindowRefusesWithoutRevoking(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	c := h.newApp(t, "Claude")
	_, rt := h.issue(t, c)

	first := h.refresh(t, c, rt)
	require.Equal(t, http.StatusOK, first.Code)
	newAccess := jsonOf(t, first)["access_token"].(string)

	body := requireInvalidGrant(t, h.refresh(t, c, rt))
	requireInvalidGrant(t, h.refresh(t, c, rt))
	require.Len(t, h.grants(t), 1, "inside the grace the connection stays")
	require.True(t, h.accessWorks(t, newAccess))
	var pairs int
	require.NoError(t, h.tx.QueryRow(`SELECT count(*) FROM oauth_tokens WHERE kind = 'refresh'`).Scan(&pairs))
	require.Equal(t, 2, pairs, "no second pair was ever issued")
	// Same bytes as any other refusal.
	require.Equal(t, body, requireInvalidGrant(t, h.refresh(t, c, "ghd_rt_"+strings.Repeat("A", 43))))
}

func TestRefresh_ReuseAfterGraceRevokes(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	c := h.newApp(t, "Claude")
	_, rt := h.issue(t, c)
	first := h.refresh(t, c, rt)
	require.Equal(t, http.StatusOK, first.Code)
	newAccess := jsonOf(t, first)["access_token"].(string)

	_, err := h.tx.Exec(`UPDATE oauth_tokens SET used_at = clock_timestamp() - interval '11 seconds' WHERE kind = 'refresh' AND used_at IS NOT NULL`)
	require.NoError(t, err)
	requireInvalidGrant(t, h.refresh(t, c, rt))
	require.Empty(t, h.grants(t), "reuse after the grace deletes the connection")
	require.False(t, h.accessWorks(t, newAccess))
	requireInvalidGrant(t, h.refresh(t, c, jsonOf(t, first)["refresh_token"].(string)))
}

// The grace is the database's: moving used_at moves the window, and nothing in
// the process clock matters.
func TestRefresh_GraceUsesDatabaseClock(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	c := h.newApp(t, "Claude")
	_, rt := h.issue(t, c)
	require.Equal(t, http.StatusOK, h.refresh(t, c, rt).Code)

	for _, tc := range []struct {
		age       string
		connected bool
	}{{"1 second", true}, {"9 seconds", true}, {"11 seconds", false}} {
		_, err := h.tx.Exec(`UPDATE oauth_tokens SET used_at = clock_timestamp() - $1::interval WHERE token_hash = (SELECT token_hash FROM oauth_tokens WHERE kind = 'refresh' AND used_at IS NOT NULL)`, tc.age)
		require.NoError(t, err)
		requireInvalidGrant(t, h.refresh(t, c, rt))
		require.Equal(t, tc.connected, len(h.grants(t)) == 1, tc.age)
	}
}

func TestRefresh_OtherClientRefused(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	c := h.newApp(t, "Claude", "https://app.example/cb")
	other := h.newApp(t, "Other", "https://other.example/cb")
	_, rt := h.issue(t, c)

	requireInvalidGrant(t, h.refresh(t, other, rt))
	require.Len(t, h.grants(t), 1)
	// Nothing was spent: the real owner still rotates it.
	require.Equal(t, http.StatusOK, h.refresh(t, c, rt).Code)
}

func TestRefresh_ScopeNarrowing(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	c := h.newApp(t, "Claude")

	_, rt := h.issue(t, c)
	rr := h.refresh(t, c, rt, "scope", "tickets:read")
	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
	require.Equal(t, "tickets:read", jsonOf(t, rr)["scope"])
	// The connection keeps what the person granted: the next refresh may ask for it all again.
	rr = h.refresh(t, c, jsonOf(t, rr)["refresh_token"].(string))
	require.Equal(t, "tickets:read tickets:write", jsonOf(t, rr)["scope"])

	// Not wider than the grant.
	_, rt = h.issue(t, c, "tickets:read")
	requireOAuthError(t, h.refresh(t, c, rt, "scope", "tickets:read tickets:write"), http.StatusBadRequest, "invalid_scope")
	requireOAuthError(t, h.refresh(t, c, rt, "scope", "settings:write"), http.StatusBadRequest, "invalid_scope")
}

func TestRefresh_InvalidScopeKeepsToken(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	c := h.newApp(t, "Claude")
	_, rt := h.issue(t, c, "tickets:read")

	requireOAuthError(t, h.refresh(t, c, rt, "scope", "tickets:write"), http.StatusBadRequest, "invalid_scope")
	var spent int
	require.NoError(t, h.tx.QueryRow(`SELECT count(*) FROM oauth_tokens WHERE used_at IS NOT NULL`).Scan(&spent))
	require.Zero(t, spent, "the spend was rolled back")
	require.Equal(t, http.StatusOK, h.refresh(t, c, rt).Code, "the token is not lost to a request that asked for too much")
}

func TestRefresh_InvalidTargetSpendsNothing(t *testing.T) {
	// Pinned with the authorization_code half in TestToken_InvalidTargetSpendsNothing.
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	c := h.newApp(t, "Claude")
	_, rt := h.issue(t, c)
	requireOAuthError(t, h.refresh(t, c, rt, "resource", "https://other.example/mcp"), http.StatusBadRequest, "invalid_target")
	require.Equal(t, http.StatusOK, h.refresh(t, c, rt).Code)
}

func TestRefresh_DisabledOwnerRefused(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	c := h.newApp(t, "Claude")
	_, rt := h.issue(t, c)
	_, err := h.tx.Exec(`UPDATE users SET disabled = true WHERE id = $1`, h.userID)
	require.NoError(t, err)

	requireInvalidGrant(t, h.refresh(t, c, rt))
	var pairs int
	require.NoError(t, h.tx.QueryRow(`SELECT count(*) FROM oauth_tokens WHERE kind = 'access'`).Scan(&pairs))
	require.Equal(t, 1, pairs, "no new pair")
}

func TestRefresh_LimitBeforeSpend(t *testing.T) {
	h, cleanup := newHarnessCfg(t, 0, "", func(c *config.Config) { c.OAuthRateLimitPerMinute = 1 })
	defer cleanup()
	connectionsOn(t, h)
	c := h.newApp(t, "Claude")
	_, rt := h.issue(t, c) // the exchange is the one request the budget allows

	rr := h.refresh(t, c, rt)
	require.Equal(t, http.StatusTooManyRequests, rr.Code, rr.Body.String())
	require.Equal(t, "temporarily_unavailable", jsonOf(t, rr)["error"])
	require.Equal(t, "no-store", rr.Header().Get("Cache-Control"))
	secs, err := strconv.Atoi(rr.Header().Get("Retry-After"))
	require.NoError(t, err)
	require.Positive(t, secs)
	var spent int
	require.NoError(t, h.tx.QueryRow(`SELECT count(*) FROM oauth_tokens WHERE used_at IS NOT NULL`).Scan(&spent))
	require.Zero(t, spent, "a 429 leaves the token unspent")
}

func TestToken_Limited(t *testing.T) {
	h, cleanup := newHarnessCfg(t, 0, "", func(c *config.Config) { c.OAuthRateLimitPerMinute = 5 })
	defer cleanup()
	connectionsOn(t, h)
	f := url.Values{"grant_type": {"client_credentials"}}
	for i := 0; i < 5; i++ {
		requireOAuthError(t, h.tokenReq(t, f), http.StatusBadRequest, "unsupported_grant_type")
	}
	rr := h.tokenReq(t, f)
	requireOAuthError(t, rr, http.StatusTooManyRequests, "temporarily_unavailable")
	require.NotEmpty(t, rr.Header().Get("Retry-After"))
	// Another address has its own bucket.
	requireOAuthError(t, h.tokenReq(t, f, func(q *oauthReq) { q.remote = "198.51.100.7:1" }), http.StatusBadRequest, "unsupported_grant_type")
	// A counter fault refuses: "could not check" is not "go ahead".
	h.rateFault.err = context.DeadlineExceeded
	requireOAuthError(t, h.tokenReq(t, f, func(q *oauthReq) { q.remote = "198.51.100.8:1" }), http.StatusInternalServerError, "server_error")
}

func TestToken_ExpiriesCappedAndExpiresInRemaining(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	c := h.newApp(t, "Claude")
	_, rt := h.issue(t, c)

	var before []string
	rows, err := h.tx.Query(`SELECT token_hash FROM oauth_tokens`)
	require.NoError(t, err)
	for rows.Next() {
		var hsh string
		require.NoError(t, rows.Scan(&hsh))
		before = append(before, hsh)
	}
	require.NoError(t, rows.Err())
	rows.Close()
	_, err = h.tx.Exec(`UPDATE oauth_grants SET expires_at = now() + interval '100 seconds'`)
	require.NoError(t, err)
	rr := h.refresh(t, c, rt)
	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
	exp := jsonOf(t, rr)["expires_in"].(float64)
	require.InDelta(t, 100, exp, 5, "seconds left, not an hour")
	var over int
	require.NoError(t, h.tx.QueryRow(`SELECT count(*) FROM oauth_tokens t JOIN oauth_grants g ON g.id = t.grant_id WHERE t.expires_at > g.expires_at AND t.token_hash <> ALL($1::text[])`, pq.Array(before)).Scan(&over))
	require.Zero(t, over, "no token the refresh issued outlives its connection")
	var refreshSecs float64
	require.NoError(t, h.tx.QueryRow(`SELECT extract(epoch FROM max(expires_at) - now()) FROM oauth_tokens WHERE kind = 'refresh' AND used_at IS NULL`).Scan(&refreshSecs))
	require.InDelta(t, 100, refreshSecs, 5, "a 30-day refresh token is capped at the connection's remaining 100 seconds")
}

// Two requests with one code at the same moment: one wins, the other is a
// replay, and the connection ends.
func TestToken_ConcurrentSpendOneWins(t *testing.T) {
	h, cleanup := newCommittedHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	c := h.newApp(t, "Claude")
	code := h.codeFor(t, c)

	var wg sync.WaitGroup
	got := make([]*httptest.ResponseRecorder, 2)
	start := make(chan struct{})
	for i := range got {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			got[i] = h.exchange(t, c, code)
		}()
	}
	close(start)
	wg.Wait()

	var ok, refused int
	var access string
	for _, rr := range got {
		switch rr.Code {
		case http.StatusOK:
			ok++
			access = jsonOf(t, rr)["access_token"].(string)
		case http.StatusBadRequest:
			refused++
			require.Equal(t, "invalid_grant", jsonOf(t, rr)["error"])
		default:
			t.Fatalf("unexpected %d: %s", rr.Code, rr.Body.String())
		}
	}
	require.Equal(t, 1, ok)
	require.Equal(t, 1, refused)
	require.Empty(t, h.grants(t), "the replay ended the connection")
	require.False(t, h.accessWorks(t, access), "its token is a 401 now")
}

// A spend and a delete of the connection take locks in one order: no deadlock,
// and no request ends in a 500.
func TestToken_ConcurrentSpendAndDeleteNoDeadlock(t *testing.T) {
	h, cleanup := newCommittedHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	c := h.newApp(t, "Claude")
	ctx := context.Background()

	for i := 0; i < 12; i++ {
		code := h.codeFor(t, c)
		gs := h.grants(t)
		require.Len(t, gs, 1)
		var rr *httptest.ResponseRecorder
		var wg sync.WaitGroup
		start := make(chan struct{})
		wg.Add(2)
		go func() {
			defer wg.Done()
			<-start
			rr = h.exchange(t, c, code)
		}()
		go func() {
			defer wg.Done()
			<-start
			time.Sleep(time.Duration(i%4) * time.Millisecond)
			_ = h.connections.RevokeOne(ctx, h.adminID, h.userID, gs[0].ID, "admin")
		}()
		close(start)
		wg.Wait()
		require.Contains(t, []int{http.StatusOK, http.StatusBadRequest}, rr.Code, "round %d: %s", i, rr.Body.String())
		_, _ = h.connections.RevokeAllForUser(ctx, h.adminID, h.userID, "admin")
	}
}

func basicOf(user, pass string) string {
	return base64.StdEncoding.EncodeToString([]byte(user + ":" + pass))
}
