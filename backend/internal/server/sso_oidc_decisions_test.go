package server_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// The owner's OIDC decisions (the reuse programme, decision 6) as tests. Each
// one is true of SAML already or is a fix OIDC needs, and each carries the stage
// that makes it pass: see sso_parity_test.go for the stage names and for how a
// pending test is run.
//
// Codes the owner's decision does not spell out are named here, once, so the
// stage that implements them has one place to read and change them:
const (
	// invalid_grant at the token endpoint: the code was rejected (tampered,
	// swapped for another client's, already used). Shown like invalid_state.
	codeRejectedByIdP = "code_rejected"
	// The authorization response named another issuer than the one configured
	// (RFC 9207), or the ID token's azp is another client.
	codeWrongIssuer = "invalid_id_token"
	// A save whose discovery fails (PUT /admin/oidc, 400).
	codeInvalidOIDCConfig = "invalid_oidc_config"
	// The security warnings this stage adds, mirroring saml_metadata_refresh.
	warnOIDCIssuerHTTP   = "oidc_issuer_http"
	warnOIDCRedirectURL  = "oidc_redirect_url_differs"
	oidcAdminPath        = "/api/v1/admin/oidc"
	securityWarningsPath = "/api/v1/admin/security-warnings"
	// The refusal text that is logged is cut at this many bytes (the SAML cap).
	logReasonMax = 200
)

// tlsIdP is an https identity provider the app trusts: the test harness gives
// every OIDC fetch a client that trusts the certificate all httptest TLS servers
// share (Server.SetOIDCHTTPClientForTest).
func tlsIdP(t *testing.T) *fakeOIDC {
	t.Helper()
	return newFakeOIDCTLS(t)
}

func putOIDC(t *testing.T, sess *session, issuer string, enabled bool) (*http.Response, []byte) {
	t.Helper()
	return sess.send(t, http.MethodPut, oidcAdminPath, map[string]any{
		"enabled": enabled, "issuer_url": issuer, "client_id": "srv-test-client", "client_secret": "srv-test-client-secret",
	})
}

// liveOIDC saves a working configuration over https and returns the provider.
func liveOIDC(t *testing.T, h *harness, sess *session) *fakeOIDC {
	t.Helper()
	idp := tlsIdP(t)
	res, body := putOIDC(t, sess, idp.issuer(), true)
	require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)
	require.Equal(t, true, adminGet(t, sess, oidcAdminPath)["live"], "precondition")
	return idp
}

func errorCodeOf(t *testing.T, body []byte) string {
	t.Helper()
	var out struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	require.NoError(t, json.Unmarshal(body, &out))
	return out.Error.Code
}

// ── The callback: logging and the small fixes (S1, MISC) ─────────────────────

// Owner decision 6: IdP error text is capped at 200 bytes and every line is
// bounded. Anyone can get a state from GET /oidc/login and then write whatever
// the query string holds (audit F6: one 1,040,137-byte WARN line).
func TestOIDCCallback_RefusalLogIsBounded(t *testing.T) {
	huge := strings.Repeat("A", 512<<10)
	cases := []struct {
		name  string
		query func(state string) url.Values
		idp   func(idp *fakeOIDC)
		level string
	}{
		{"a huge error_description", func(state string) url.Values {
			return url.Values{"state": {state}, "error": {"access_denied"}, "error_description": {huge}}
		}, nil, "level=WARN"},
		{"a huge error", func(state string) url.Values {
			return url.Values{"state": {state}, "error": {huge}}
		}, nil, "level=WARN"},
		{"a refused code with a huge body", func(state string) url.Values {
			return url.Values{"state": {state}, "code": {"junk"}}
		}, func(idp *fakeOIDC) {
			idp.tokenOverride = func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(map[string]string{"error": "invalid_client", "error_description": huge[:100<<10]})
			}
		}, "level=ERROR"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			oh, cleanup := newOIDCHarness(t)
			defer cleanup()
			if tc.idp != nil {
				tc.idp(oh.idp)
			}
			logs := captureLogs(t)
			state, _, cookies := oh.startOIDCLoginFull(t, nil)
			res := oh.callback(t, tc.query(state), cookies)
			res.Body.Close()
			require.Equal(t, http.StatusSeeOther, res.StatusCode)

			out := logs.String()
			for _, line := range strings.Split(out, "\n") {
				require.Less(t, len(line), 1024, "every log line is bounded")
			}
			require.NotContains(t, out, strings.Repeat("A", logReasonMax+1), "what the IdP wrote is cut at %d bytes", logReasonMax)
			require.Contains(t, out, tc.level)
		})
	}
}

// Owner decision 6: every callback refusal is logged with its code, not only the
// account-level ones the parity table covers. The state, token and claim
// refusals are the ones an operator reads first (audit F5).
func TestOIDCCallback_EveryRefusalLogsItsCode(t *testing.T) {
	cases := []struct {
		name string
		want string
		run  func(t *testing.T, oh *oidcHarness) *http.Response
	}{
		{"a state that is not the session's", "invalid_state", func(t *testing.T, oh *oidcHarness) *http.Response {
			_, cookies := oh.startOIDCLogin(t, nil)
			return oh.callback(t, url.Values{"state": {"not-the-state"}, "code": {"c"}}, cookies)
		}},
		{"no session at all", "invalid_session", func(t *testing.T, oh *oidcHarness) *http.Response {
			return oh.callback(t, url.Values{"state": {"whatever"}, "code": {"c"}}, nil)
		}},
		{"a missing code", "missing_code", func(t *testing.T, oh *oidcHarness) *http.Response {
			state, cookies := oh.startOIDCLogin(t, nil)
			return oh.callback(t, url.Values{"state": {state}}, cookies)
		}},
		{"an ID token for another nonce", "invalid_id_token", func(t *testing.T, oh *oidcHarness) *http.Response {
			state, _, cookies := oh.startOIDCLoginFull(t, nil)
			oh.idp.staged = oh.idp.mint(t, fakeOIDCClaims{
				Subject: "nonce-sub", Email: "nonce@test.local", EmailVerified: true, Nonce: "some-other-login",
			})
			return oh.callback(t, url.Values{"state": {state}, "code": {"the-code"}}, cookies)
		}},
		{"an address the provider did not verify", "email_not_verified", func(t *testing.T, oh *oidcHarness) *http.Response {
			return oh.login(t, fakeOIDCClaims{Subject: "unv-sub", Email: "unv@test.local", EmailVerified: false})
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			oh, cleanup := newOIDCHarness(t)
			defer cleanup()
			logs := captureLogs(t)
			res := tc.run(t, oh)
			res.Body.Close()
			requireLoginRefused(t, oh.harness, res, tc.want)

			var found bool
			for _, line := range strings.Split(logs.String(), "\n") {
				if strings.Contains(line, "level=WARN") && strings.Contains(line, "code="+tc.want) {
					found = true
				}
			}
			require.True(t, found, "a WARN line names the code %q; log:\n%s", tc.want, logs.String())
		})
	}
}

// F14: a code the provider will not exchange is the provider refusing, not an
// internal error. WARN, its own code, and the code in the log line.
func TestOIDCCallback_InvalidGrantHasItsOwnCode(t *testing.T) {
	oh, cleanup := newOIDCHarness(t)
	defer cleanup()
	oh.idp.tokenOverride = func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"invalid_grant","error_description":"Code not valid"}`))
	}
	logs := captureLogs(t)
	state, _, cookies := oh.startOIDCLoginFull(t, nil)
	res := oh.callback(t, url.Values{"state": {state}, "code": {"tampered"}}, cookies)
	res.Body.Close()
	requireLoginRefused(t, oh.harness, res, codeRejectedByIdP)

	require.Contains(t, logs.String(), "level=WARN")
	require.NotContains(t, logs.String(), "level=ERROR", "a rejected code is not a server fault")
}

// Any other refusal at the token endpoint is a fault an operator must see: a
// wrong or expired client secret (invalid_client) or a token endpoint that is
// down stops every OIDC sign-in, and nobody outside can cause it. One ERROR
// line, no WARN, the provider's error code and the HTTP status but not the body.
func TestOIDCCallback_OtherTokenRefusalsAreOneErrorLine(t *testing.T) {
	cases := []struct {
		name     string
		status   int
		body     string
		wantText string
	}{
		{"a wrong client secret", http.StatusUnauthorized, `{"error":"invalid_client","error_description":"SECRET-BODY-TEXT"}`, "invalid_client"},
		{"an unauthorised client", http.StatusBadRequest, `{"error":"unauthorized_client","error_description":"SECRET-BODY-TEXT"}`, "unauthorized_client"},
		{"a token endpoint that is down", http.StatusBadGateway, `SECRET-BODY-TEXT`, "502"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			oh, cleanup := newOIDCHarness(t)
			defer cleanup()
			oh.idp.tokenOverride = func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}
			logs := captureLogs(t)
			state, _, cookies := oh.startOIDCLoginFull(t, nil)
			res := oh.callback(t, url.Values{"state": {state}, "code": {"x"}}, cookies)
			res.Body.Close()
			requireLoginRefused(t, oh.harness, res, "internal_error")

			out := logs.String()
			require.Equal(t, 1, strings.Count(out, "level=ERROR"), "one ERROR line; log:\n%s", out)
			require.NotContains(t, out, "level=WARN", "a fault is not also a refusal")
			require.Contains(t, out, "OIDC sign-in failed")
			require.Contains(t, out, tc.wantText)
			require.Contains(t, out, "status="+strconv.Itoa(tc.status))
			require.NotContains(t, out, "SECRET-BODY-TEXT", "the body of the answer is not logged")
		})
	}
}

// F8: Cognito and others send email_verified as a string. Anything that is not
// true counts as false and is never an error.
func TestOIDCCallback_EmailVerifiedAsAString(t *testing.T) {
	cases := []struct {
		name string
		raw  any
		want string // "" = signed in
	}{
		{"the string true", "true", ""},
		{"the string false", "false", "email_not_verified"},
		{"some other string", "yes", "email_not_verified"},
		{"a number", 1, "email_not_verified"},
		{"null", json.RawMessage("null"), "email_not_verified"},
		{"the boolean true", true, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			oh, cleanup := newOIDCHarness(t)
			defer cleanup()
			res := oh.login(t, fakeOIDCClaims{
				Subject: "str-sub", Email: "str@test.local", Name: "Str", EmailVerifiedRaw: tc.raw,
			})
			res.Body.Close()
			if tc.want == "" {
				require.Equal(t, "/", res.Header.Get("Location"))
				return
			}
			requireLoginRefused(t, oh.harness, res, tc.want)
		})
	}
}

// F13: azp and the authorization response's iss are checked when present.
func TestOIDCCallback_ChecksAZPAndIssWhenPresent(t *testing.T) {
	cases := []struct {
		name string
		azp  string
		iss  func(idp *fakeOIDC) string // "" = the parameter is absent
		want string                     // "" = signed in
	}{
		{"no azp and no iss", "", func(*fakeOIDC) string { return "" }, ""},
		{"azp is this client", "srv-test-client", func(*fakeOIDC) string { return "" }, ""},
		{"azp is another client", "other-app", func(*fakeOIDC) string { return "" }, codeWrongIssuer},
		{"iss is the issuer", "", func(i *fakeOIDC) string { return i.issuer() }, ""},
		{"iss is another issuer", "", func(*fakeOIDC) string { return "https://evil.example" }, codeWrongIssuer},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			oh, cleanup := newOIDCHarness(t)
			defer cleanup()
			state, nonce, cookies := oh.startOIDCLoginFull(t, nil)
			oh.idp.staged = oh.idp.mint(t, fakeOIDCClaims{
				Subject: "azp-sub", Email: "azp@test.local", EmailVerified: true, Name: "Azp", Nonce: nonce, AZP: tc.azp,
			})
			q := url.Values{"state": {state}, "code": {"the-code"}}
			if iss := tc.iss(oh.idp); iss != "" {
				q.Set("iss", iss)
			}
			res := oh.callback(t, q, cookies)
			res.Body.Close()
			if tc.want == "" {
				require.Equal(t, "/", res.Header.Get("Location"))
				return
			}
			requireLoginRefused(t, oh.harness, res, tc.want)
		})
	}
}

// F12: ten minutes of "403 insufficient permissions" for a browser that has
// only started a sign-in. A session with no user is unauthenticated.
func TestOIDCPreLoginSession_AnswersUnauthorized(t *testing.T) {
	oh, cleanup := newOIDCHarness(t)
	defer cleanup()
	_, _, cookies := oh.startOIDCLoginFull(t, nil)
	for _, path := range []string{"/api/v1/me", "/api/v1/tickets", "/api/v1/admin/oidc"} {
		res := oh.rawGet(t, path, cookies)
		res.Body.Close()
		require.Equal(t, http.StatusUnauthorized, res.StatusCode, path)
	}
}

// ── Configuration: https only, a save that loads, a sweep that retries (S3) ──

// Owner decision 6: https only, no loopback exception, and a refusal before
// anything is fetched or stored.
func TestSaveOIDCConfig_RefusesAnIssuerThatIsNotHTTPS(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	sess := adminSession(t, h)
	good := liveOIDC(t, h, sess)

	plain := newFakeOIDC(t)
	host := strings.TrimPrefix(plain.issuer(), "http://")
	cases := []struct{ name, url string }{
		{"plain http", plain.issuer()},
		{"plain http on 127.0.0.1", "http://127.0.0.1:9"},
		{"plain http on localhost", "http://localhost:9"},
		{"upper-case HTTP scheme", "HTTP://" + host},
		{"ftp", "ftp://" + host},
		{"no scheme", "idp.example.com"},
		{"scheme-relative", "//" + host},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res, body := putOIDC(t, sess, tc.url, true)
			require.Equal(t, http.StatusBadRequest, res.StatusCode, "body: %s", body)
			require.Equal(t, "invalid_url", errorCodeOf(t, body))
			require.Contains(t, string(body), "https")
			require.Zero(t, plain.hits.Load(), "nothing is fetched from a refused URL")

			after := adminGet(t, sess, oidcAdminPath)
			require.Equal(t, good.issuer(), after["issuer_url"], "nothing was stored")
			require.Equal(t, true, after["live"])
		})
	}

	t.Run("the settings PATCH refuses it too", func(t *testing.T) {
		res, body := sess.send(t, http.MethodPatch, "/api/v1/admin/settings", map[string]any{"oidc_issuer_url": plain.issuer()})
		require.Equal(t, http.StatusBadRequest, res.StatusCode, "body: %s", body)
		require.Equal(t, "invalid_url", errorCodeOf(t, body))
		require.Contains(t, string(body), "oidc_issuer_url")
		require.Contains(t, string(body), "https")
		require.Zero(t, plain.hits.Load())
		require.Equal(t, good.issuer(), adminGet(t, sess, oidcAdminPath)["issuer_url"])
	})
}

// A 1.2 install may hold an http issuer. It keeps loading and is warned about,
// as a stored http SAML metadata URL is (#746); a save that does not set the
// issuer is not refused over it.
func TestSaveOIDCConfig_AStoredHTTPIssuerIsKeptWithAWarning(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	sess := adminSession(t, h)

	plain := newFakeOIDC(t)
	require.NoError(t, h.adminSvc.SetOIDCConfig(ctx, nil, auth.OIDCConfig{
		Enabled: true, IssuerURL: plain.issuer(), ClientID: plain.clientID, ClientSecret: plain.clientSecret,
	}))
	require.NoError(t, h.srv.InitOIDC(ctx))
	require.Equal(t, true, adminGet(t, sess, oidcAdminPath)["live"], "a stored legacy issuer still loads")

	res, body := sess.send(t, http.MethodPatch, "/api/v1/admin/settings", map[string]any{"site_name": "Parity"})
	require.NotEqual(t, http.StatusBadRequest, res.StatusCode, "body: %s", body)

	warnings := adminGet(t, sess, securityWarningsPath)
	w, ok := warnings[warnOIDCIssuerHTTP].(map[string]any)
	require.True(t, ok, "the http issuer is reported: %v", warnings)
	require.Equal(t, "http_url", w["problem"])
}

// The discovery document decides where the client secret and the code go (the
// token endpoint) and whose ID tokens verify (the key set), so an https issuer
// that names an http endpoint is refused.
func TestSaveOIDCConfig_RefusesADiscoveryDocumentWithEndpointsThatAreNotHTTPS(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	sess := adminSession(t, h)
	good := liveOIDC(t, h, sess)

	for _, field := range []string{"token_endpoint", "jwks_uri", "authorization_endpoint"} {
		t.Run(field, func(t *testing.T) {
			bad := tlsIdP(t)
			bad.discoveryPatch = func(doc map[string]any) { doc[field] = "http://idp.example.test/" + field }
			res, body := putOIDC(t, sess, bad.issuer(), true)
			require.Equal(t, http.StatusBadRequest, res.StatusCode, "body: %s", body)
			require.Equal(t, codeInvalidOIDCConfig, errorCodeOf(t, body))
			require.Equal(t, good.issuer(), adminGet(t, sess, oidcAdminPath)["issuer_url"], "nothing was stored")
		})
	}
}

// An https issuer that redirects its discovery document to http is not followed:
// the document would then come from a place nobody vouched for.
func TestSaveOIDCConfig_DoesNotFollowAnHTTPSToHTTPRedirect(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	sess := adminSession(t, h)
	good := liveOIDC(t, h, sess)

	var hits atomic.Int64
	var front *httptest.Server
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"issuer":                                front.URL,
			"authorization_endpoint":                front.URL + "/authorize",
			"token_endpoint":                        front.URL + "/token",
			"jwks_uri":                              front.URL + "/keys",
			"id_token_signing_alg_values_supported": []string{"RS256"},
			"response_types_supported":              []string{"code"},
			"subject_types_supported":               []string{"public"},
		})
	}))
	t.Cleanup(plain.Close)
	front = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, plain.URL+r.URL.Path, http.StatusFound)
	}))
	t.Cleanup(front.Close)

	res, body := putOIDC(t, sess, front.URL, true)
	require.Equal(t, http.StatusBadRequest, res.StatusCode, "body: %s", body)
	require.Equal(t, codeInvalidOIDCConfig, errorCodeOf(t, body))
	require.Zero(t, hits.Load(), "the http hop was never made")
	require.Equal(t, good.issuer(), adminGet(t, sess, oidcAdminPath)["issuer_url"])
}

// F2, as f7 did for SAML: a save whose discovery fails is refused with 400, and
// nothing is stored, so the stored settings are never ones that cannot load at
// the next restart.
func TestSaveOIDCConfig_RefusesAnIssuerThatCannotBeLoaded(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	sess := adminSession(t, h)
	good := liveOIDC(t, h, sess)

	broken := tlsIdP(t)
	broken.down.Store(true)

	t.Run("PUT", func(t *testing.T) {
		res, body := putOIDC(t, sess, broken.issuer(), true)
		require.Equal(t, http.StatusBadRequest, res.StatusCode, "body: %s", body)
		require.Equal(t, codeInvalidOIDCConfig, errorCodeOf(t, body))
		require.NotContains(t, string(body), strings.TrimPrefix(broken.issuer(), "https://"),
			"what the fetch said about the URL is not echoed")
		after := adminGet(t, sess, oidcAdminPath)
		require.Equal(t, good.issuer(), after["issuer_url"], "nothing was stored")
		require.Equal(t, true, after["live"])
	})

	t.Run("PATCH is atomic", func(t *testing.T) {
		res, body := sess.send(t, http.MethodPatch, "/api/v1/admin/settings",
			map[string]any{"site_name": "Written", "oidc_issuer_url": broken.issuer()})
		require.Equal(t, http.StatusBadRequest, res.StatusCode, "body: %s", body)
		require.Equal(t, codeInvalidOIDCConfig, errorCodeOf(t, body))
		require.NotContains(t, string(body), strings.TrimPrefix(broken.issuer(), "https://"))
		require.Equal(t, good.issuer(), adminGet(t, sess, oidcAdminPath)["issuer_url"])
		name, err := h.adminSvc.GetString(context.Background(), admin.KeySiteName)
		require.NoError(t, err)
		require.NotEqual(t, "Written", name, "nothing else in the body was written")
	})

	// True today and to stay true: no pending marker.
	t.Run("switching it off needs no discovery", func(t *testing.T) {
		res, body := putOIDC(t, sess, broken.issuer(), false)
		require.Equal(t, http.StatusOK, res.StatusCode, "body: %s", body)
	})
}

// F2, the other half: "live" says a provider built from the saved settings is
// loaded. A stored issuer the running provider was not built from is not live.
func TestGetOIDCConfig_LiveIsHonest(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	sess := adminSession(t, h)
	liveOIDC(t, h, sess)

	other := tlsIdP(t)
	require.NoError(t, h.adminSvc.SetOIDCConfig(ctx, nil, auth.OIDCConfig{
		Enabled: true, IssuerURL: other.issuer(), ClientID: other.clientID, ClientSecret: other.clientSecret,
	}))
	require.Equal(t, false, adminGet(t, sess, oidcAdminPath)["live"],
		"the loaded provider was not built from the stored issuer")
}

// F3: an issuer that was down at boot comes back, and OIDC with it, without a
// restart or an administrator pressing Save. The hourly sweep (the one that
// refreshes SAML metadata) retries while OIDC is enabled and not loaded.
func TestOIDCSweep_LoadsAConfigThatIsNotLive(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	sess := adminSession(t, h)

	idp := tlsIdP(t)
	idp.down.Store(true)
	require.NoError(t, h.adminSvc.SetOIDCConfig(ctx, nil, auth.OIDCConfig{
		Enabled: true, IssuerURL: idp.issuer(), ClientID: idp.clientID, ClientSecret: idp.clientSecret,
	}))
	require.Error(t, h.srv.InitOIDC(ctx), "the provider is down at boot")
	require.Equal(t, false, adminGet(t, sess, oidcAdminPath)["live"])

	idp.down.Store(false)
	h.srv.RefreshSSO(ctx) // the hourly sweep: SAML metadata, and OIDC while it is enabled and not loaded
	require.Equal(t, true, adminGet(t, sess, oidcAdminPath)["live"], "the sweep loaded it")
}

func TestOIDCSweep_LeavesAConfigThatIsNotEnabledAlone(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()

	idp := tlsIdP(t)
	require.NoError(t, h.adminSvc.SetOIDCConfig(ctx, nil, auth.OIDCConfig{
		Enabled: false, IssuerURL: idp.issuer(), ClientID: idp.clientID, ClientSecret: idp.clientSecret,
	}))
	h.srv.RefreshSSO(ctx)
	require.Zero(t, idp.hits.Load(), "a disabled configuration is not fetched")
}

// F4: the default redirect URL is computed from BASE_URL when the provider is
// built, never stored, so moving the instance moves it too. A stored one that
// differs (set by an administrator, or frozen by 1.3 betas) is warned about.
func TestSaveOIDCConfig_DoesNotFreezeTheRedirectURL(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	sess := adminSession(t, h)
	liveOIDC(t, h, sess)

	require.Empty(t, oidcSettings(t, h.adminSvc, ctx).RedirectURL, "the default is not stored")

	res := h.rawGet(t, "/api/v1/auth/oidc/login", nil)
	res.Body.Close()
	require.Equal(t, http.StatusFound, res.StatusCode)
	loc, err := url.Parse(res.Header.Get("Location"))
	require.NoError(t, err)
	require.Equal(t, h.cfgBaseURL()+"/api/v1/auth/oidc/callback", loc.Query().Get("redirect_uri"),
		"the redirect URI is computed from BASE_URL")
}

func TestSecurityWarnings_AStoredRedirectURLThatIsNotBaseURLs(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	sess := adminSession(t, h)

	idp := tlsIdP(t)
	cfg := auth.OIDCConfig{Enabled: true, IssuerURL: idp.issuer(), ClientID: idp.clientID, ClientSecret: idp.clientSecret}
	require.NoError(t, h.adminSvc.SetOIDCConfig(ctx, nil, cfg))
	require.NotContains(t, adminGet(t, sess, securityWarningsPath), warnOIDCRedirectURL, "no stored redirect, nothing to say")

	cfg.RedirectURL = "https://old.example.test/api/v1/auth/oidc/callback"
	require.NoError(t, h.adminSvc.SetOIDCConfig(ctx, nil, cfg))
	require.Contains(t, adminGet(t, sess, securityWarningsPath), warnOIDCRedirectURL)

	cfg.RedirectURL = h.cfgBaseURL() + "/api/v1/auth/oidc/callback"
	require.NoError(t, h.adminSvc.SetOIDCConfig(ctx, nil, cfg))
	require.NotContains(t, adminGet(t, sess, securityWarningsPath), warnOIDCRedirectURL, "it matches BASE_URL")
}

// F11: "Require SAML" also stops OIDC for staff and users. The warning that
// says SAML is not loaded says nothing about that, and a switch that is turned
// on with both providers loaded warns of nothing.
func TestPatchSettings_RequireSAMLWarnsThatOIDCStopsForNonAdministrators(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	sess := adminSession(t, h)
	loadSAML(t, h, sess)

	// True today and to stay true: no pending marker.
	t.Run("OIDC is not configured: nothing to add", func(t *testing.T) {
		res, body := sess.send(t, http.MethodPatch, "/api/v1/admin/settings", map[string]any{"saml_enabled": true})
		require.Empty(t, warningOf(t, res.StatusCode, body))
		res, body = sess.send(t, http.MethodPatch, "/api/v1/admin/settings", map[string]any{"saml_enabled": false})
		require.Empty(t, warningOf(t, res.StatusCode, body))
	})

	t.Run("OIDC is live: the warning says so", func(t *testing.T) {
		idp := tlsIdP(t)
		require.NoError(t, h.adminSvc.SetOIDCConfig(ctx, nil, auth.OIDCConfig{
			Enabled: true, IssuerURL: idp.issuer(), ClientID: idp.clientID, ClientSecret: idp.clientSecret,
		}))
		require.NoError(t, h.srv.InitOIDC(ctx))

		res, body := sess.send(t, http.MethodPatch, "/api/v1/admin/settings", map[string]any{"saml_enabled": true})
		w := warningOf(t, res.StatusCode, body)
		require.Contains(t, w, "OIDC")
		require.Contains(t, w, "administrators", "who is not affected")

		res, body = sess.send(t, http.MethodPatch, "/api/v1/admin/settings", map[string]any{"saml_enabled": false})
		require.Empty(t, warningOf(t, res.StatusCode, body), "switching it off warns of nothing")
	})
}

// ── Owner decision 7: an administrator clears an SSO binding (ADMIN) ─────────

const ssoBindingPath = "/api/v1/admin/users/%s/sso-binding"

// An account bound to one provider that signs in through the other is still
// refused. The way out is an administrator: DELETE /admin/users/{id}/sso-binding
// clears the account's SSO subjects (audited, administrators only, session
// only, with a fresh sign-in), after which the next sign-in links it.
//
// What the owner has not decided is answered the safe way and listed as OWNER
// QUESTIONS in the stage report: it asks for a fresh proof like every route that
// changes how someone signs in; it does not end sessions or move the security
// epoch (a link does neither, and a clear is the same kind of change); and it is
// refused for an administrator whose only way in it is (no password), which the
// next sign-in could not repair, because an administrator is never linked.
func ssoBindingURL(id uuid.UUID) string { return strings.Replace(ssoBindingPath, "%s", id.String(), 1) }

func TestAdminClearsAnSSOBinding(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()

	bound, err := h.userSvc.Create(ctx, user.CreateUserInput{
		Email: "bound@test.local", DisplayName: "Bound", Role: user.RoleStaff, OIDCSubject: "the-oidc-subject", OIDCProvider: testIDP,
	})
	require.NoError(t, err)
	path := ssoBindingURL(bound.ID)

	t.Run("a staff member cannot", func(t *testing.T) {
		staff, _ := loginAs(t, h, "staff@test.local")
		res, body := staff.send(t, http.MethodDelete, path, nil)
		require.Equal(t, http.StatusForbidden, res.StatusCode, "body: %s", body)
		got, err := h.userSvc.GetByIDAdmin(ctx, bound.ID)
		require.NoError(t, err)
		require.Equal(t, "the-oidc-subject", got.OIDCSubject)
	})

	t.Run("a machine credential cannot", func(t *testing.T) {
		res := h.doAsAdmin(t, http.MethodDelete, path, nil)
		res.Body.Close()
		require.Equal(t, http.StatusForbidden, res.StatusCode, "session only")
		got, err := h.userSvc.GetByIDAdmin(ctx, bound.ID)
		require.NoError(t, err)
		require.Equal(t, "the-oidc-subject", got.OIDCSubject)
	})

	t.Run("a session without a fresh proof is asked for one", func(t *testing.T) {
		stale, _ := h.staleSessionFor(t, auth.SessionData{UserID: h.adminID, Role: user.RoleAdmin, MFAPassed: true})
		res, body := stale.send(t, http.MethodDelete, path, nil)
		require.Equal(t, http.StatusForbidden, res.StatusCode, "body: %s", body)
		require.Equal(t, "reauth_required", errorCodeOf(t, body))
		got, err := h.userSvc.GetByIDAdmin(ctx, bound.ID)
		require.NoError(t, err)
		require.Equal(t, "the-oidc-subject", got.OIDCSubject, "nothing was cleared")
		require.Empty(t, auditActionsOf(h.entriesFor(t, "user", bound.ID), "sso_binding_cleared"))
	})

	t.Run("a proof through single sign-on is not enough, whichever provider the link is at", func(t *testing.T) {
		sd := auth.SessionData{UserID: h.adminID, Role: user.RoleAdmin, MFAPassed: true, ProvedAt: time.Now(), ProvedBySSO: true}
		sess := &session{h: h, jar: cookiesFrom(h.sessionCookieFor(t, sd))}
		res, body := sess.send(t, http.MethodDelete, path, nil)
		require.Equal(t, http.StatusForbidden, res.StatusCode, "body: %s", body)
		require.Equal(t, "reauth_required", errorCodeOf(t, body))
		got, err := h.userSvc.GetByIDAdmin(ctx, bound.ID)
		require.NoError(t, err)
		require.Equal(t, "the-oidc-subject", got.OIDCSubject, "nothing was cleared")
	})

	t.Run("an administrator can, and it is audited", func(t *testing.T) {
		sess := adminSession(t, h)
		epoch := bound.SessionEpoch
		res, body := sess.send(t, http.MethodDelete, path, nil)
		require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", body)

		got, err := h.userSvc.GetByIDAdmin(ctx, bound.ID)
		require.NoError(t, err)
		require.Empty(t, got.OIDCSubject)
		require.Empty(t, got.SAMLSubject)
		require.Equal(t, user.RoleStaff, got.Role, "nothing else about the account changed")
		require.Equal(t, epoch, got.SessionEpoch, "no session is ended")

		entries := auditActionsOf(h.entriesFor(t, "user", bound.ID), "sso_binding_cleared")
		require.Len(t, entries, 1)
		require.NotNil(t, entries[0].ActorID)
		require.Equal(t, h.adminID, *entries[0].ActorID, "the actor is the administrator")
		require.Equal(t, map[string]any{"oidc_subject_changed": true}, entries[0].After, "it says which provider's binding went")
		require.NotContains(t, h.rawAudit(t, bound.ID), "the-oidc-subject", "the subject is never in the trail")
	})

	t.Run("clearing what is not there is a no-op and writes no entry", func(t *testing.T) {
		sess := adminSession(t, h)
		res, body := sess.send(t, http.MethodDelete, path, nil)
		require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", body)
		require.Len(t, auditActionsOf(h.entriesFor(t, "user", bound.ID), "sso_binding_cleared"), 1, "still the one entry")
	})

	t.Run("the next sign-in through the other provider links the account", func(t *testing.T) {
		idp := samlIdPFor(t, h)
		res := samlParityIdP{h: h, idp: idp}.signIn(t, ssoPerson{Subject: "the-saml-subject", Email: "bound@test.local", Name: "Bound"})
		require.Equal(t, "/", res.Location)
		got, err := h.userSvc.GetByIDAdmin(ctx, bound.ID)
		require.NoError(t, err)
		require.Equal(t, "the-saml-subject", got.SAMLSubject)
	})

	t.Run("both providers' bindings go, and the entry says so", func(t *testing.T) {
		both, err := h.userSvc.Create(ctx, user.CreateUserInput{
			Email: "both@test.local", DisplayName: "Both", Role: user.RoleUser, SAMLSubject: "saml-b", OIDCSubject: "oidc-b", SAMLProvider: testIDP, OIDCProvider: testIDP,
		})
		require.NoError(t, err)
		res, body := adminSession(t, h).send(t, http.MethodDelete, ssoBindingURL(both.ID), nil)
		require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", body)
		got, err := h.userSvc.GetByIDAdmin(ctx, both.ID)
		require.NoError(t, err)
		require.Empty(t, got.SAMLSubject)
		require.Empty(t, got.OIDCSubject)
		entries := auditActionsOf(h.entriesFor(t, "user", both.ID), "sso_binding_cleared")
		require.Len(t, entries, 1)
		require.Equal(t, map[string]any{"saml_subject_changed": true, "oidc_subject_changed": true}, entries[0].After)
	})

	t.Run("an administrator whose only way in is the binding is refused", func(t *testing.T) {
		only, err := h.userSvc.Create(ctx, user.CreateUserInput{
			Email: "sso-only-admin@test.local", DisplayName: "SSO Only", Role: user.RoleAdmin, OIDCSubject: "oidc-only-admin", OIDCProvider: testIDP,
		})
		require.NoError(t, err)
		res, body := adminSession(t, h).send(t, http.MethodDelete, ssoBindingURL(only.ID), nil)
		require.Equal(t, http.StatusBadRequest, res.StatusCode, "body: %s", body)
		got, err := h.userSvc.GetByIDAdmin(ctx, only.ID)
		require.NoError(t, err)
		require.Equal(t, "oidc-only-admin", got.OIDCSubject, "nothing was cleared")
	})

	t.Run("an administrator with a password can have the binding cleared", func(t *testing.T) {
		withPw, err := h.userSvc.Create(ctx, user.CreateUserInput{
			Email: "pw-admin@test.local", DisplayName: "PW Admin", Role: user.RoleAdmin, Password: "password", OIDCSubject: "oidc-pw-admin", OIDCProvider: testIDP,
		})
		require.NoError(t, err)
		res, body := adminSession(t, h).send(t, http.MethodDelete, ssoBindingURL(withPw.ID), nil)
		require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", body)
		got, err := h.userSvc.GetByIDAdmin(ctx, withPw.ID)
		require.NoError(t, err)
		require.Empty(t, got.OIDCSubject)
	})

	t.Run("an unknown account is 404", func(t *testing.T) {
		sess := adminSession(t, h)
		res, body := sess.send(t, http.MethodDelete, ssoBindingURL(uuid.MustParse("00000000-0000-0000-0000-000000000001")), nil)
		require.Equal(t, http.StatusNotFound, res.StatusCode, "body: %s", body)
		// Without the route the router answers 404 too; the handler's answer is
		// the named not_found.
		require.Equal(t, "not_found", errorCodeOf(t, body), "the account is unknown, not the route")
	})

	t.Run("a malformed id is 400", func(t *testing.T) {
		res, body := adminSession(t, h).send(t, http.MethodDelete, "/api/v1/admin/users/not-a-uuid/sso-binding", nil)
		require.Equal(t, http.StatusBadRequest, res.StatusCode, "body: %s", body)
	})
}

// Clearing an administrator's binding does not lead to a new link: an
// administrator is never linked by address, so the next single sign-on is
// refused and they sign in with their password. The admin user page says so.
func TestAdminSSOSignInAfterAClearIsRefused(t *testing.T) {
	for _, d := range ssoDrivers {
		t.Run(d.name, func(t *testing.T) {
			h, cleanup := newHarness(t)
			defer cleanup()
			ctx := context.Background()
			idp := d.setup(t, h)

			in := user.CreateUserInput{
				Email: "pw-admin@test.local", DisplayName: "PW Admin", Role: user.RoleAdmin, Password: "password",
			}
			d.bindOwn(&in, h.srv.SSOProvidersForTest(), "the-old-subject")
			u, err := h.userSvc.Create(ctx, in)
			require.NoError(t, err)

			res, body := adminSession(t, h).send(t, http.MethodDelete, ssoBindingURL(u.ID), nil)
			require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", body)

			got := idp.signIn(t, ssoPerson{Subject: "the-old-subject", Email: u.Email, Name: u.DisplayName})
			require.Equal(t, codeLinkRefused, got.code(), "location: %s", got.Location)
			after, err := h.userSvc.GetByIDAdmin(ctx, u.ID)
			require.NoError(t, err)
			require.Empty(t, d.own(after), "nothing was linked")
		})
	}
}

// auditActionsOf is the entries with this action.
func auditActionsOf(entries []audit.Entry, action string) []audit.Entry {
	var out []audit.Entry
	for _, en := range entries {
		if en.Action == action {
			out = append(out, en)
		}
	}
	return out
}
