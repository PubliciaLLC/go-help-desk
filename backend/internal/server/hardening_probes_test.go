package server_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// The 1.3.0 hardening's confirmed probes (API hardening H1/H2), replayed through
// the real router, one subtest per review id, so that a regression names the
// finding it brings back.
//
// Where the package that built the control has a test of the exact probe, the
// subtest runs that test under the review's name (a thin wrapper: the build
// package's test is the evidence, this is the index) instead of writing a
// second copy that would drift from it. Where nothing equivalent existed, or
// the probe needs a route that only this package's routing makes real, the
// subtest is written here. The map:
//
//	wrapper of an existing test   C-01 F8 (B), C-03 C-13 (D, G), C-05 C-10 DE-8 (B),
//	                              C-08 DE-7 (G), C-09 (H), C-12 (A2), C-17 (H),
//	                              DE-9 (E), UXP-13 (C), F11 (A1)
//	written here                  C-02 (the three deferred probes and the
//	                              legacy session), C-04 (the next ticket and
//	                              /site), C-06, C-07, C-11 (200,000-deep body
//	                              through the router), C-15, C-18, stored
//	                              scopes {"*"}, alg: none
//
// C-16's concurrent setup keeps its own test: it needs real commits.
func TestHardeningProbes(t *testing.T) {
	t.Run("C-01", TestOriginGuard_RegressionProbes)
	t.Run("F8", TestOriginGuard_LeavesOthersAlone)
	t.Run("C-03", func(t *testing.T) {
		t.Run("a demoted owner's key stops", TestKeyLifecycle_Demotion)
		t.Run("a requester's key opens nothing", TestAPIKeyAuth_RequesterKeyIsRefusedByTheServer)
	})
	t.Run("C-04", probeC04)
	t.Run("C-05", TestClientAddress_TwoXFFClientsHaveTheirOwnBudgets)
	t.Run("C-06", TestCatalogue_NeedsTicketsReadFromAMachine)
	t.Run("C-07", probeC07)
	t.Run("C-08", TestWebhook_KeyCannotCreateOrEdit)
	t.Run("C-09", func(t *testing.T) {
		t.Run("form", TestOAuthToken_FormBody)
		t.Run("Basic", TestOAuthToken_BasicAuth)
	})
	t.Run("C-10", TestSecurityHeaders_NoStoreOnAPI)
	t.Run("C-11", probeC11)
	t.Run("C-12", TestJSONHygiene_ProbesAreRefused)
	t.Run("C-13", func(t *testing.T) {
		t.Run("the 26th key is a 409", TestCreateAPIKey_26thIs409)
		t.Run("names", TestCreateAPIKey_NameRules)
	})
	t.Run("C-15", probeC15)
	t.Run("C-17", TestSignup_LinkTokenIsHashedAtRest)
	t.Run("C-18", probeC18)
	t.Run("DE-7", TestWebhook_KeyReadsMaskedURL)
	t.Run("DE-8", TestRequestLogger_NeverLogsCookieValue)
	t.Run("DE-9", func(t *testing.T) {
		t.Run("site_logo_url is read-only", TestSettingsPatch_SiteLogoURLIsReadonly)
		t.Run("/site reports only a path on this site", probeDE9Site)
	})
	t.Run("UXP-13", func(t *testing.T) {
		t.Run("a key header wins over the cookie", TestSessionAuth_KeyHeaderWins)
		t.Run("a Basic header keeps the session", TestSessionAuth_BasicHeaderKeepsTheSession)
	})
	t.Run("F11", TestAddTicketTag_EmptyNameIs400)
	t.Run("stored scopes {\"*\"} grant nothing", probeWildcardScopes)
	t.Run("alg: none is refused", probeAlgNone)
	t.Run("C-02", probeC02)
}

// ── C-02: step-up (the three probes deferred to this package) ───────────────

func probeC02(t *testing.T) {
	t.Run("a stale session cannot reset another account's password", func(t *testing.T) {
		h, cleanup := newHarness(t)
		defer cleanup()
		stale := h.staleAdmin(t)
		res, b := stale.send(t, http.MethodPost, "/api/v1/admin/users/"+h.staffID.String()+"/password",
			map[string]any{"new_password": "attacker-chosen-1"})
		require.Equal(t, http.StatusForbidden, res.StatusCode, "body: %s", b)
		require.Equal(t, "reauth_required", errCodeOf(t, b))
		// The old password still signs in: nothing was changed.
		login := h.send(newReq("POST", "/api/v1/auth/local/login", `{"email":"staff@test.local","password":"password"}`,
			map[string]string{"Content-Type": "application/json"}))
		require.Equal(t, http.StatusOK, login.StatusCode)
	})

	t.Run("B1: a stale session with no factor cannot enrol TOTP", func(t *testing.T) {
		// The chain: borrow a session, enrol an authenticator of your own (a first
		// enrolment needs no factor), verify it (which makes the session look
		// freshly proved), then make a key. The first step is where it stops.
		h, cleanup := newHarness(t)
		defer cleanup()
		s, _ := h.staleSessionFor(t, auth.SessionData{UserID: h.staffID, Role: user.RoleStaff, MFAPassed: true})
		res, b := s.send(t, http.MethodPost, "/api/v1/me/mfa/enroll", nil)
		require.Equal(t, http.StatusForbidden, res.StatusCode, "body: %s", b)
		require.Equal(t, "reauth_required", errCodeOf(t, b))
		u, err := h.userSvc.GetByID(context.Background(), h.staffID)
		require.NoError(t, err)
		require.False(t, u.MFAEnabled)
		// And the confirm step, with a code, is as closed.
		res, b = s.send(t, http.MethodPost, "/api/v1/me/mfa/enroll/confirm", map[string]any{"code": "123456"})
		require.Equal(t, http.StatusForbidden, res.StatusCode, "body: %s", b)
		require.Equal(t, "reauth_required", errCodeOf(t, b))
	})

	t.Run("a stale session with an old FactorVerified cannot register a passkey", func(t *testing.T) {
		h, cleanup := newHarness(t)
		defer cleanup()
		s, _ := h.staleSessionFor(t, auth.SessionData{UserID: h.staffID, Role: user.RoleStaff, MFAPassed: true, FactorVerified: true})
		for _, path := range []string{"/api/v1/me/passkeys/register/start", "/api/v1/me/passkeys/register/finish"} {
			res, b := s.send(t, http.MethodPost, path, nil)
			require.Equal(t, http.StatusForbidden, res.StatusCode, "%s: %s", path, b)
			require.Equal(t, "reauth_required", errCodeOf(t, b), path)
		}
	})

	t.Run("a session saved before the upgrade is asked once, then proves itself", func(t *testing.T) {
		h, cleanup := newHarness(t)
		defer cleanup()
		s := &session{h: h, jar: cookiesFrom(h.legacySessionCookieFor(t, auth.SessionData{
			UserID: h.staffID, Role: user.RoleStaff, MFAPassed: true,
		}))}
		res, b := s.send(t, http.MethodPost, "/api/v1/me/api-keys", map[string]any{"name": "k", "scopes": []string{"tickets:read"}})
		require.Equal(t, http.StatusForbidden, res.StatusCode, "body: %s", b)
		require.Equal(t, "reauth_required", errCodeOf(t, b))

		res, b = s.send(t, http.MethodPost, reauthPath, map[string]any{"password": "password"})
		require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", b)
		// Past the proof (the answer is whatever the key rules say, and not the step-up).
		res, b = s.send(t, http.MethodPost, "/api/v1/me/mfa/enroll", nil)
		require.False(t, res.StatusCode == http.StatusForbidden && errCodeOf(t, b) == "reauth_required", "body: %s", b)
	})
}

// ── C-04, DE-9: settings ───────────────────────────────────────────────────

func probeC04(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	before := h.adminSvc.TicketPrefix(ctx)
	name := h.adminSvc.SiteName(ctx)

	// The nine keys, with the administrator's key: refused, every one.
	for k, v := range map[string]any{
		"site_name": "Evil Desk", "site_logo_url": "/x", "ticket_prefix": "EVL", "sla_enabled": true,
		"sla_alerts_enabled": false, "reopen_window_days": 365, "reopen_target_status_name": "Closed",
		"staff_email_assigned_override": "off", "post_upgrade_130_seen": true,
	} {
		res := h.doAsAdmin(t, http.MethodPatch, "/api/v1/admin/settings", map[string]any{k: v})
		b := readAll(t, res)
		require.Equal(t, http.StatusForbidden, res.StatusCode, "%s: %s", k, b)
		require.Equal(t, "session_required", errCodeOf(t, b), k)
	}
	require.Equal(t, before, h.adminSvc.TicketPrefix(ctx), "the prefix did not move")

	// The next ticket keeps the prefix, and /site keeps the name.
	id := createTicketID(t, h, "after the probes")
	res := h.doAsAdmin(t, http.MethodGet, "/api/v1/tickets/"+id.String(), nil)
	var tk struct {
		TrackingNumber string `json:"tracking_number"`
	}
	require.NoError(t, json.Unmarshal(readAll(t, res), &tk))
	require.True(t, strings.HasPrefix(tk.TrackingNumber, before), "tracking number %q lost the prefix %q", tk.TrackingNumber, before)
	require.NotContains(t, tk.TrackingNumber, "EVL")
	require.Equal(t, name, siteConfig(t, h)["name"])
}

func probeDE9Site(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	for stored, want := range map[string]string{
		"/api/v1/logo":                  "/api/v1/logo",
		"/api/v1/logo?v=3":              "/api/v1/logo?v=3",
		"https://evil.example/logo.png": "",
		"//evil.example/logo.png":       "",
		"/\\evil.example":               "",
		"/\t/evil.example":              "",
		"/other":                        "",
	} {
		require.NoError(t, h.adminSvc.SetString(ctx, admin.KeySiteLogoURL, stored))
		require.Equal(t, want, siteConfig(t, h)["logo_url"], "stored %q", stored)
	}
}

// ── C-06, C-07, C-18 ───────────────────────────────────────────────────────

func probeC07(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	c := h.newServiceClient(t, "doomed", "tickets:read")
	// A key with every scope cannot delete a client (and so cannot cut off its
	// own successor or a rival integration).
	res := h.doAsAdmin(t, http.MethodDelete, "/api/v1/admin/oauth-clients/"+c.ID.String(), nil)
	b := readAll(t, res)
	require.Equal(t, http.StatusForbidden, res.StatusCode, string(b))
	require.Equal(t, "session_required", errCodeOf(t, b))
	require.Equal(t, http.StatusOK, h.doWithBearer(t, c.Token, "/api/v1/tickets").StatusCode, "the client still works")
	// The person can.
	res = h.doAsAdminSession(t, http.MethodDelete, "/api/v1/admin/oauth-clients/"+c.ID.String(), nil)
	require.Equal(t, http.StatusNoContent, res.StatusCode)
}

func probeC18(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ticket := createTicketID(t, h, "reputation")
	path := "/api/v1/tickets/" + ticket.String() + "/attachments/" + uuid.NewString() + "/reputation"
	// A key holding tickets:write cannot loop the provider lookups that spend the
	// operator's allowance; the person's session reaches the handler (404: no such file).
	res := h.do(t, http.MethodPost, path, nil)
	b := readAll(t, res)
	require.Equal(t, http.StatusForbidden, res.StatusCode, string(b))
	require.Equal(t, "session_required", errCodeOf(t, b))
	res = h.doSession(t, h.session(t, asStaff), http.MethodPost, path, nil)
	require.Equal(t, http.StatusNotFound, res.StatusCode)
}

// ── C-11: a body nested 200,000 deep is a 400, not a 500 ───────────────────

func probeC11(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	const depth = 200_000
	deep := strings.Repeat("[", depth) + strings.Repeat("]", depth)
	cookie := h.session(t, asAdmin)
	for name, body := range map[string]string{
		"as a field":    `{"subject":` + deep + `}`,
		"as an unknown": `{"nested":` + deep + `}`,
		"as the body":   deep,
	} {
		t.Run(name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/api/v1/tickets", strings.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Cookie", cookie)
			res := h.serve(req)
			b := readAll(t, res)
			require.Equal(t, http.StatusBadRequest, res.StatusCode, "body: %.200s", b)
		})
	}
	t.Run("an unknown path and a wrong method are the envelope", func(t *testing.T) {
		res := h.serve(httptest.NewRequest(http.MethodGet, "/api/v1/nope", nil))
		b := readAll(t, res)
		require.Equal(t, http.StatusNotFound, res.StatusCode)
		require.Equal(t, "no_such_route", errCodeOf(t, b))
		res = h.serve(httptest.NewRequest(http.MethodPut, "/api/v1/site", nil))
		b = readAll(t, res)
		require.Equal(t, http.StatusMethodNotAllowed, res.StatusCode)
		require.Equal(t, "method_not_allowed", errCodeOf(t, b))
		require.Contains(t, res.Header.Values("Allow"), "GET")
	})
}

// ── C-15 ───────────────────────────────────────────────────────────────────

// The literals that parse as a public address in one library and as a private
// one on the wire (an IPv4-compatible 0.0.0.1, a 6to4 address embedding
// 127.0.0.1, a Teredo address) are refused as a webhook's address, on create
// and on edit, by a signed-in administrator who has just proved themselves (a
// fresh session, so the step-up is no excuse). A public literal is accepted.
func probeC15(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	for _, u := range []string{
		"http://0.0.0.1/",
		"http://[2002:7f00:1::]/",
		"http://[2001:0:4136:e378:8000:63bf:3fff:fdd2]/",
	} {
		res := h.doAsAdminSession(t, http.MethodPost, hooksPath, map[string]any{"url": u, "events": []string{"*"}})
		b := readAll(t, res)
		require.Equal(t, http.StatusBadRequest, res.StatusCode, "%s: %s", u, b)
		require.Equal(t, "invalid_url", errCodeOf(t, b), u)
	}

	res := h.doAsAdminSession(t, http.MethodPost, hooksPath, map[string]any{"url": "https://8.8.8.8/hook", "events": []string{"*"}})
	b := readAll(t, res)
	require.Equal(t, http.StatusCreated, res.StatusCode, "%s", b)
	var made struct{ ID string }
	require.NoError(t, json.Unmarshal(b, &made))

	res = h.doAsAdminSession(t, http.MethodPatch, hooksPath+"/"+made.ID, map[string]any{"url": "http://[2002:7f00:1::]/"})
	b = readAll(t, res)
	require.Equal(t, http.StatusBadRequest, res.StatusCode, "an edit may not point it there either: %s", b)
	require.Equal(t, "invalid_url", errCodeOf(t, b))
}

// ── tokens ─────────────────────────────────────────────────────────────────

// A key stored with the old wildcard grants nothing: scopes are named.
func probeWildcardScopes(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	raw, hashed, err := auth.GenerateToken()
	require.NoError(t, err)
	require.NoError(t, h.authStore.CreateAPIKey(context.Background(), auth.APIKey{
		ID: uuid.New(), Name: "star", HashedToken: hashed, UserID: h.adminID, Scopes: []string{"*"}, CreatedAt: time.Now(),
	}, user.RoleAdmin))
	for _, p := range []string{"/api/v1/admin/users", "/api/v1/tickets", "/api/v1/admin/settings"} {
		res := requestWithKey(t, h, raw, p)
		b := readAll(t, res)
		require.Equal(t, http.StatusForbidden, res.StatusCode, "%s: %s", p, b)
		require.Equal(t, "insufficient_scope", errCodeOf(t, b), p)
	}
}

// A token signed with "none", with another secret, or with an HMAC method the server does not issue, is no credential.
func probeAlgNone(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	c := h.newServiceClient(t, "forged", "tickets:read", "tickets:write")
	require.Equal(t, http.StatusOK, h.doWithBearer(t, c.Token, "/api/v1/tickets").StatusCode, "control: the real token works")

	claims := auth.Claims{
		ClientID: c.ClientID, Scopes: []string{"tickets:read", "tickets:write"},
		RegisteredClaims: jwt.RegisteredClaims{
			Subject: c.ID.String(), IssuedAt: jwt.NewNumericDate(time.Now()), ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour)),
		},
	}
	none, err := jwt.NewWithClaims(jwt.SigningMethodNone, claims).SignedString(jwt.UnsafeAllowNoneSignatureType)
	require.NoError(t, err)
	wrongKey, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte("not the server's secret"))
	require.NoError(t, err)
	hs384, err := jwt.NewWithClaims(jwt.SigningMethodHS384, claims).SignedString([]byte(h.cfg.JWTSecret))
	require.NoError(t, err)
	hs512, err := jwt.NewWithClaims(jwt.SigningMethodHS512, claims).SignedString([]byte(h.cfg.JWTSecret))
	require.NoError(t, err)
	// And one written out by hand, empty signature included.
	hdr := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"none","typ":"JWT"}`))
	payload, err := json.Marshal(claims)
	require.NoError(t, err)
	byHand := hdr + "." + base64.RawURLEncoding.EncodeToString(payload) + "."

	for name, tok := range map[string]string{"none": none, "another secret": wrongKey, "by hand": byHand, "HS384 under the key": hs384, "HS512 under the key": hs512} {
		res := h.doWithBearer(t, tok, "/api/v1/tickets")
		res.Body.Close()
		require.Equal(t, http.StatusUnauthorized, res.StatusCode, name)
	}
}
