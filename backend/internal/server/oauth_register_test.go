package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/connection"
)

// reg posts a registration as an MCP client would.
func (h *harness) reg(t *testing.T, body any, mutate ...func(*oauthReq)) *httptest.ResponseRecorder {
	t.Helper()
	var s string
	switch b := body.(type) {
	case string:
		s = b
	default:
		raw, err := json.Marshal(b)
		require.NoError(t, err)
		s = string(raw)
	}
	q := oauthReq{method: http.MethodPost, path: "/oauth/register", body: s, contentType: "application/json"}
	for _, m := range mutate {
		m(&q)
	}
	return h.oauth(t, q)
}

func from(addr string) func(*oauthReq) { return func(q *oauthReq) { q.remote = addr } }

func app(name string, uris ...string) map[string]any {
	return map[string]any{"client_name": name, "redirect_uris": uris}
}

func requireOAuthError(t *testing.T, rr *httptest.ResponseRecorder, status int, code string) {
	t.Helper()
	require.Equal(t, status, rr.Code, rr.Body.String())
	require.Equal(t, code, jsonOf(t, rr)["error"], rr.Body.String())
	require.Equal(t, "no-store", rr.Header().Get("Cache-Control"))
}

func TestRegister_Created(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)

	rr := h.reg(t, app("Claude", "https://claude.example/cb"))
	require.Equal(t, http.StatusCreated, rr.Code, rr.Body.String())
	require.Equal(t, "no-store", rr.Header().Get("Cache-Control"))
	require.Equal(t, "no-cache", rr.Header().Get("Pragma"))
	require.Equal(t, "application/json", rr.Header().Get("Content-Type"))
	require.Equal(t, "*", rr.Header().Get("Access-Control-Allow-Origin"))
	got := jsonOf(t, rr)

	id, _ := got["client_id"].(string)
	require.True(t, strings.HasPrefix(id, "ghd_pc_") && len(id) == len("ghd_pc_")+32, id)
	c, err := h.connections.Client(context.Background(), id)
	require.NoError(t, err)
	// client_id_issued_at is the client's own CreatedAt.
	require.EqualValues(t, c.CreatedAt.Unix(), got["client_id_issued_at"])
	require.Equal(t, "Claude", got["client_name"])
	require.Equal(t, []any{"https://claude.example/cb"}, got["redirect_uris"])
	require.Equal(t, []any{"authorization_code", "refresh_token"}, got["grant_types"])
	require.Equal(t, []any{"code"}, got["response_types"])
	require.Equal(t, "none", got["token_endpoint_auth_method"])
	require.NotContains(t, got, "client_secret")
	require.NotContains(t, got, "registration_access_token")
}

func TestRegister_SameMetadataSameClient(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)

	a := jsonOf(t, h.reg(t, app("Claude", "https://claude.example/cb")))
	rr := h.reg(t, app("Claude", "https://claude.example/cb"))
	require.Equal(t, http.StatusCreated, rr.Code)
	require.Equal(t, a["client_id"], jsonOf(t, rr)["client_id"])
	require.Equal(t, a["client_id_issued_at"], jsonOf(t, rr)["client_id_issued_at"])

	// A different name is a different app.
	b := jsonOf(t, h.reg(t, app("Claude 2", "https://claude.example/cb")))
	require.NotEqual(t, a["client_id"], b["client_id"])

	// Only the two new rows were counted: the repeat is free.
	for k, n := range rateRows(t, h, "oauth-register:") {
		require.Equal(t, 1, n, k)
	}
	require.Equal(t, 2, rateRows(t, h, "oauth-register-addr:")["oauth-register-addr:192.0.2.1"])
}

func TestRegister_LoopbackPortsShareAClient(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)

	a := jsonOf(t, h.reg(t, app("Claude Code", "http://127.0.0.1:50001/callback")))
	b := jsonOf(t, h.reg(t, app("Claude Code", "http://127.0.0.1:61777/callback")))
	require.Equal(t, a["client_id"], b["client_id"])
	require.Equal(t, []any{"http://127.0.0.1:61777/callback"}, b["redirect_uris"], "each is answered with what it sent")
	c := jsonOf(t, h.reg(t, app("Claude Code", "http://127.0.0.1:61777/other")))
	require.NotEqual(t, a["client_id"], c["client_id"])
}

func TestRegister_NotJSONRefused(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	body := `{"client_name":"x","redirect_uris":["https://x.example/cb"]}`

	for _, ct := range []string{"", "text/plain", "application/x-www-form-urlencoded", "application/jsonx", "multipart/form-data", "application/json-seq"} {
		rr := h.reg(t, body, func(q *oauthReq) { q.contentType = ct })
		requireOAuthError(t, rr, http.StatusBadRequest, "invalid_client_metadata")
	}
	// Parameters on the type are fine.
	rr := h.reg(t, body, func(q *oauthReq) { q.contentType = "application/json; charset=utf-8" })
	require.Equal(t, http.StatusCreated, rr.Code, rr.Body.String())

	for name, bad := range map[string]string{
		"not json":      "client_name=x",
		"empty":         "",
		"an array":      `[1]`,
		"trailing data": body + `{}`,
		"wrong type":    `{"client_name":5,"redirect_uris":["https://x.example/cb"]}`,
		"wrong sw type": `{"software_id":{},"redirect_uris":["https://x.example/cb"]}`,
	} {
		requireOAuthError(t, h.reg(t, bad), http.StatusBadRequest, "invalid_client_metadata")
		_ = name
	}
	// Over 16 KiB.
	big := `{"client_name":"` + strings.Repeat("a", 17<<10) + `","redirect_uris":["https://x.example/cb"]}`
	requireOAuthError(t, h.reg(t, big), http.StatusBadRequest, "invalid_client_metadata")
	// Nothing was counted for the refusals except the one 201.
	require.Equal(t, 1, rateRows(t, h, "oauth-register-addr:")["oauth-register-addr:192.0.2.1"])
}

func TestRegister_RedirectProblems(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)

	eleven := make([]string, 11)
	for i := range eleven {
		eleven[i] = fmt.Sprintf("https://x.example/cb%d", i)
	}
	for name, body := range map[string]any{
		"missing":      map[string]any{"client_name": "x"},
		"null":         map[string]any{"client_name": "x", "redirect_uris": nil},
		"not an array": map[string]any{"client_name": "x", "redirect_uris": "https://x.example/cb"},
		"empty":        map[string]any{"client_name": "x", "redirect_uris": []string{}},
		"eleven":       map[string]any{"client_name": "x", "redirect_uris": eleven},
		"plain http":   app("x", "http://x.example/cb"),
		"fragment":     app("x", "https://x.example/cb#f"),
		"own host":     app("x", "http://localhost:8080/cb"),
	} {
		t.Run(name, func(t *testing.T) {
			requireOAuthError(t, h.reg(t, body), http.StatusBadRequest, "invalid_redirect_uri")
		})
	}
}

func TestRegister_PrivateUseSchemeRefused(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	requireOAuthError(t, h.reg(t, app("Cursor", "cursor://anysphere.cursor-retrieval/callback")),
		http.StatusBadRequest, "invalid_redirect_uri")
}

func TestRegister_RefusesNBSPInSoftwareFields(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)

	for field, v := range map[string]string{
		"software_id":      "sw id",
		"software_version": "1 .0",
		"client_name":      "Claude Code",
	} {
		body := app("x", "https://x.example/cb")
		body[field] = v
		requireOAuthError(t, h.reg(t, body), http.StatusBadRequest, "invalid_client_metadata")
	}
	// A plain space is fine.
	body := app("Claude Code", "https://x.example/cb")
	body["software_id"] = "claude code"
	require.Equal(t, http.StatusCreated, h.reg(t, body).Code)
}

func TestRegister_RefusesFormatCharacterInName(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	for _, r := range []string{"​", "‮", " ", "\u0000", "\u0007"} {
		requireOAuthError(t, h.reg(t, app("Cla"+r+"ude", "https://x.example/cb")), http.StatusBadRequest, "invalid_client_metadata")
	}
	requireOAuthError(t, h.reg(t, app("   ", "https://x.example/cb")), http.StatusBadRequest, "invalid_client_metadata")
	requireOAuthError(t, h.reg(t, app(strings.Repeat("a", 101), "https://x.example/cb")), http.StatusBadRequest, "invalid_client_metadata")
}

func TestRegister_NoNameIsAllowed(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	rr := h.reg(t, map[string]any{"redirect_uris": []string{"https://x.example/cb"}})
	require.Equal(t, http.StatusCreated, rr.Code, rr.Body.String())
	require.NotContains(t, jsonOf(t, rr), "client_name")
}

// Whatever the app asks for in grant types, response types and auth method, it
// gets the server's values (RFC 7591 section 3.2.1).
func TestRegister_ReplacesAuthMethod(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)

	body := app("Confidential", "https://x.example/cb")
	body["token_endpoint_auth_method"] = "client_secret_basic"
	body["grant_types"] = []string{"client_credentials", "implicit"}
	body["response_types"] = []string{"token"}
	rr := h.reg(t, body)
	require.Equal(t, http.StatusCreated, rr.Code, rr.Body.String())
	got := jsonOf(t, rr)
	require.Equal(t, "none", got["token_endpoint_auth_method"])
	require.Equal(t, []any{"authorization_code", "refresh_token"}, got["grant_types"])
	require.Equal(t, []any{"code"}, got["response_types"])
	require.NotContains(t, rr.Body.String(), "secret")
}

func TestRegister_DropsLogoAndURIs(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)

	body := app("Branded", "https://x.example/cb")
	for k, v := range map[string]any{
		"client_uri": "https://x.example", "logo_uri": "https://x.example/logo.png",
		"tos_uri": "https://x.example/tos", "policy_uri": "https://x.example/p",
		"contacts": []string{"a@x.example"}, "jwks": map[string]any{"keys": []any{}},
		"scope": "tickets:write openid", "software_id": "sw", "software_version": "1",
		"something_unknown": true,
	} {
		body[k] = v
	}
	rr := h.reg(t, body)
	require.Equal(t, http.StatusCreated, rr.Code, rr.Body.String())
	got := jsonOf(t, rr)
	keys := make([]string, 0, len(got))
	for k := range got {
		keys = append(keys, k)
	}
	require.ElementsMatch(t, []string{
		"client_id", "client_id_issued_at", "client_name", "redirect_uris",
		"grant_types", "response_types", "token_endpoint_auth_method",
	}, keys)
	require.NotContains(t, rr.Body.String(), "logo")
}

func TestRegister_AllowListApplies(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	ctx := context.Background()
	require.NoError(t, h.adminSvc.SetRaw(ctx, admin.KeyMCPConnectionRedirectHosts, []byte(`["claude.example"]`)))

	require.Equal(t, http.StatusCreated, h.reg(t, app("In", "https://claude.example/cb")).Code)
	requireOAuthError(t, h.reg(t, app("Out", "https://other.example/cb")), http.StatusBadRequest, "invalid_redirect_uri")
	// One URI outside refuses the registration.
	requireOAuthError(t, h.reg(t, app("Mixed", "https://claude.example/cb", "https://other.example/cb")), http.StatusBadRequest, "invalid_redirect_uri")
	// Loopback is not on this list.
	requireOAuthError(t, h.reg(t, app("Local", "http://127.0.0.1:5000/cb")), http.StatusBadRequest, "invalid_redirect_uri")

	require.NoError(t, h.adminSvc.SetRaw(ctx, admin.KeyMCPConnectionRedirectHosts, []byte(`["localhost"]`)))
	require.Equal(t, http.StatusCreated, h.reg(t, app("Local", "http://127.0.0.1:5000/cb")).Code)

	// An empty list is no restriction.
	require.NoError(t, h.adminSvc.SetRaw(ctx, admin.KeyMCPConnectionRedirectHosts, []byte(`[]`)))
	require.Equal(t, http.StatusCreated, h.reg(t, app("Open", "https://anywhere.example/cb")).Code)
}

// An allow-list nobody can read must never become no list: registration answers
// as if the feature were off, and the log names the setting.
func TestRegister_AllowListUnreadableFailsClosed(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()

	var logs bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	defer slog.SetDefault(old)

	// What "off" looks like, taken before the switch is turned on.
	wantOff := h.reg(t, app("x", "https://x.example/cb"))
	require.Equal(t, http.StatusNotFound, wantOff.Code)
	connectionsOn(t, h)

	const secretish = "zzz-not-for-the-log.example"
	for _, raw := range []string{`{"bad":1}`, `"a string"`, `["` + secretish + `/a b"]`, `[1]`} {
		require.NoError(t, h.adminSvc.SetRaw(ctx, admin.KeyMCPConnectionRedirectHosts, []byte(raw)))
		logs.Reset()
		rr := h.reg(t, app("x", "https://x.example/cb"))
		require.Equal(t, http.StatusNotFound, rr.Code, raw)
		require.Equal(t, wantOff.Body.String(), rr.Body.String(), raw)
		require.Contains(t, logs.String(), "level=ERROR")
		require.Contains(t, logs.String(), admin.KeyMCPConnectionRedirectHosts)
		require.NotContains(t, logs.String(), secretish, "the log must not carry the setting's value")
	}
	require.Equal(t, 0, len(rateRows(t, h, "oauth-register")), "nothing is counted while unavailable")
}

func TestRegister_OffIs404(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	rr := h.reg(t, app("x", "https://x.example/cb"))
	requireOAuthError(t, rr, http.StatusNotFound, "not_found")
	require.Empty(t, rateRows(t, h, "oauth-register"))
	// Any method is 404, not 405.
	require.Equal(t, http.StatusNotFound, h.oauth(t, oauthReq{path: "/oauth/register"}).Code)
}

func TestRegister_WrongMethodIs405WhileOn(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	rr := h.oauth(t, oauthReq{path: "/oauth/register"})
	require.Equal(t, http.StatusMethodNotAllowed, rr.Code)
	require.Equal(t, "POST", rr.Header().Get("Allow"))
}

// Limits: 20 an hour per (address, name), 200 an hour per address; both checked
// before any work; only a new row is charged.
func TestRegister_Limits(t *testing.T) {
	t.Run("per address and name", func(t *testing.T) {
		h, cleanup := newHarness(t)
		defer cleanup()
		connectionsOn(t, h)
		for i := 0; i < 20; i++ {
			rr := h.reg(t, app("Loop", fmt.Sprintf("https://x.example/cb%d", i)))
			require.Equal(t, http.StatusCreated, rr.Code, "registration %d: %s", i, rr.Body.String())
		}
		rr := h.reg(t, app("Loop", "https://x.example/cb-over"))
		requireOAuthError(t, rr, http.StatusTooManyRequests, "temporarily_unavailable")
		require.Equal(t, "3600", rr.Header().Get("Retry-After"), "register's Retry-After is the whole hourly window")
		// The name is trimmed and lower-cased for the key.
		requireOAuthError(t, h.reg(t, app("  LOOP ", "https://x.example/cb-over2")), http.StatusTooManyRequests, "temporarily_unavailable")
		// Another name from the same address is a bucket of its own.
		require.Equal(t, http.StatusCreated, h.reg(t, app("Other", "https://x.example/cb-over")).Code)
		// And so is another address.
		require.Equal(t, http.StatusCreated, h.reg(t, app("Loop", "https://x.example/cb-over"), from("192.0.2.77:1")).Code)
		// The refused ones charged nothing further.
		var max int
		for _, n := range rateRows(t, h, "oauth-register:") {
			max = max0(max, n)
		}
		require.Equal(t, 20, max)
	})

	t.Run("per address", func(t *testing.T) {
		h, cleanup := newHarness(t)
		defer cleanup()
		connectionsOn(t, h)
		ctx := context.Background()
		addrLimiter := h.srv.OAuthLimitersForTest()[1]
		for i := 0; i < 200; i++ {
			_, err := addrLimiter.Take(ctx, "192.0.2.1")
			require.NoError(t, err)
		}
		requireOAuthError(t, h.reg(t, app("Fresh", "https://x.example/cb")), http.StatusTooManyRequests, "temporarily_unavailable")
		require.Equal(t, http.StatusCreated, h.reg(t, app("Fresh", "https://x.example/cb"), from("192.0.2.50:1")).Code)
	})

	t.Run("refusals charge nothing", func(t *testing.T) {
		h, cleanup := newHarness(t)
		defer cleanup()
		connectionsOn(t, h)
		for i := 0; i < 30; i++ {
			requireOAuthError(t, h.reg(t, app("Bad", "http://x.example/cb")), http.StatusBadRequest, "invalid_redirect_uri")
		}
		// The attempt is charged first and given back, so a row may exist; what
		// matters is that nothing is spent.
		require.Zero(t, rowsCharged(t, h, "oauth-register"))
	})

	t.Run("a counter fault refuses", func(t *testing.T) {
		h, cleanup := newHarness(t)
		defer cleanup()
		connectionsOn(t, h)
		h.rateFault.err = fmt.Errorf("counter down")
		requireOAuthError(t, h.reg(t, app("x", "https://x.example/cb")), http.StatusInternalServerError, "server_error")
	})
}

func max0(a, b int) int {
	if b > a {
		return b
	}
	return a
}

// IPv6 addresses count per /64.
func TestRateLimit_IPv6Per64(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)

	for i := 0; i < 20; i++ {
		rr := h.reg(t, app("v6", fmt.Sprintf("https://x.example/cb%d", i)), from(fmt.Sprintf("[2001:db8:1:2::%x]:5555", i+1)))
		require.Equal(t, http.StatusCreated, rr.Code, "registration %d: %s", i, rr.Body.String())
	}
	// A new address in the same /64 is the same subscriber.
	requireOAuthError(t, h.reg(t, app("v6", "https://x.example/cb-over"), from("[2001:db8:1:2:ffff::9]:1")),
		http.StatusTooManyRequests, "temporarily_unavailable")
	// The next /64 is another one.
	require.Equal(t, http.StatusCreated, h.reg(t, app("v6", "https://x.example/cb-over"), from("[2001:db8:1:3::1]:1")).Code)
	// One counter for the /64, keyed by it.
	rows := rateRows(t, h, "oauth-register-addr:")
	require.Equal(t, 20, rows["oauth-register-addr:2001:db8:1:2::/64"], rows)
}

// At the cap, registration never fails: the oldest never-used client is deleted
// to make room.
func TestRegister_OverCapEvictsOldestUnusedNeverRefuses(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	ctx := context.Background()

	var first connection.Client
	for i := 0; i < connection.MaxUnusedClients; i++ {
		name := fmt.Sprintf("filler %d", i)
		c, created, err := h.connections.Register(ctx, connection.RegistrationInput{
			Name: &name, RedirectURIs: []string{fmt.Sprintf("https://filler.example/cb%d", i)},
		})
		require.NoError(t, err)
		require.True(t, created)
		if i == 0 {
			first = c
		}
	}
	// Everything above shares one transaction's clock; make the first the oldest.
	_, err := h.tx.Exec(`UPDATE oauth_public_clients SET created_at = now() - interval '1 day' WHERE client_id = $1`, first.ClientID)
	require.NoError(t, err)

	rr := h.reg(t, app("Newcomer", "https://newcomer.example/cb"))
	require.Equal(t, http.StatusCreated, rr.Code, rr.Body.String())

	_, err = h.connections.Client(ctx, first.ClientID)
	require.ErrorIs(t, err, connection.ErrUnknownClient, "the oldest never-used client made room")
	_, err = h.connections.Client(ctx, jsonOf(t, rr)["client_id"].(string))
	require.NoError(t, err)
	var n int
	require.NoError(t, h.tx.QueryRow(`SELECT count(*) FROM oauth_public_clients WHERE last_used_at IS NULL`).Scan(&n))
	require.Equal(t, connection.MaxUnusedClients, n)
}

// A secret never reaches the log, whatever the outcome.
func TestRegister_LogsNothingItWasSent(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	connectionsOn(t, h)
	var logs bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	defer slog.SetDefault(old)

	body := app("Very Secret Name", "https://secret-host.example/secret-path")
	body["software_id"] = "secret-sw"
	h.reg(t, body)
	h.reg(t, `{"client_name": "Very Secret Name", broken`)
	for _, s := range []string{"Very Secret Name", "secret-host", "secret-path", "secret-sw"} {
		require.NotContains(t, logs.String(), s)
	}
}
