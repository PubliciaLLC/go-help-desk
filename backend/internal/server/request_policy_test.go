package server_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/config"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/mcp"
	"github.com/publiciallc/go-help-desk/backend/internal/server"
)

// The request policy of the 1.3.0 hardening (H1): the origin guard, the cache
// and transport headers, the log that never carries a session, the client
// address and the per-account write budget. Each is one function installed
// once; these tests drive the real router, which is the only place an
// ordering mistake shows.

// send serves a request built by hand and returns the response.
func (h *harness) send(req *http.Request) *http.Response {
	rr := httptest.NewRecorder()
	h.srv.ServeHTTP(rr, req)
	return rr.Result()
}

func newReq(method, path, body string, hdr map[string]string) *http.Request {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	return req
}

func requireOriginMessage(t *testing.T, res *http.Response, received string) {
	t.Helper()
	body := readBody(t, res)
	require.Equal(t, http.StatusForbidden, res.StatusCode, body)
	var env struct {
		Error struct{ Code, Message string } `json:"error"`
	}
	require.NoError(t, json.Unmarshal([]byte(body), &env), body)
	require.Equal(t, "origin_not_allowed", env.Error.Code)
	require.Equal(t, fmt.Sprintf("This request came from %s, but this help desk is configured as http://localhost:8080. "+
		"If that is not the address in your browser, the administrator must set BASE_URL to it.", received), env.Error.Message)
}

// The compose default: BASE_URL=http://localhost:8080, reached as
// http://helpdesk:8080. Browsers send Origin on a same-origin POST, so sign-in
// is refused, and the refusal says why.
func TestOriginGuard_LoginRefusedWithMismatchedBaseURL(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	res := h.send(newReq("POST", "/api/v1/auth/local/login", `{"email":"admin@test.local","password":"password"}`,
		map[string]string{"Content-Type": "application/json", "Origin": "http://helpdesk:8080"}))
	requireOriginMessage(t, res, "http://helpdesk:8080")
	require.Empty(t, res.Header.Get("Set-Cookie"), "nothing was signed in")

	// The same request from the configured address signs in.
	res = h.send(newReq("POST", "/api/v1/auth/local/login", `{"email":"admin@test.local","password":"password"}`,
		map[string]string{"Content-Type": "application/json", "Origin": "http://localhost:8080"}))
	require.Equal(t, http.StatusOK, res.StatusCode, readBody(t, res))
}

// The reviewers' probes (C-01, F8): each was a request a browser could make
// on a signed-in administrator's behalf from another origin of the same site.
func TestOriginGuard_RegressionProbes(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	admin := h.session(t, asAdmin)
	staff := h.session(t, asStaff)
	id := createTicketID(t, h, "probe")

	t.Run("C-01: text/plain POST /admin/users with an admin cookie", func(t *testing.T) {
		res := h.send(newReq("POST", "/api/v1/admin/users",
			`{"email":"evil@test.local","display_name":"Evil","role":"admin","password":"a-long-enough-password"}`,
			map[string]string{"Cookie": admin, "Content-Type": "text/plain", "Origin": "http://evil.localhost:9999"}))
		requireOriginMessage(t, res, "http://evil.localhost:9999")

		list := h.doAsAdmin(t, http.MethodGet, "/api/v1/admin/users?limit=200", nil)
		require.NotContains(t, readBody(t, list), "evil@test.local", "no user was made")
	})

	t.Run("C-01: a reply with a foreign Origin", func(t *testing.T) {
		res := h.send(newReq("POST", "/api/v1/tickets/"+id.String()+"/replies", `{"body":"hi"}`,
			map[string]string{"Cookie": admin, "Content-Type": "text/plain", "Origin": "https://evil.example"}))
		requireOriginMessage(t, res, "https://evil.example")
		replies := h.doAsAdmin(t, http.MethodGet, "/api/v1/tickets/"+id.String()+"/replies", nil)
		require.NotContains(t, readBody(t, replies), `"hi"`)
	})

	t.Run("F8: a body-less PUT /tickets/{id}/follow with a foreign Origin", func(t *testing.T) {
		res := h.send(newReq("PUT", followPath(id), "", map[string]string{"Cookie": staff, "Origin": "https://evil.example"}))
		requireOriginMessage(t, res, "https://evil.example")
		require.NotContains(t, h.followerIDs(t, staff, id), h.staffID.String(), "the staff member was not made a follower")

		// With the right Origin it does what it always did.
		res = h.send(newReq("PUT", followPath(id), "", map[string]string{"Cookie": staff, "Origin": "http://localhost:8080"}))
		require.Less(t, res.StatusCode, 300, readBody(t, res))
		require.Contains(t, h.followerIDs(t, staff, id), h.staffID.String())
	})

	t.Run("F8: a multipart POST /admin/settings/logo with a foreign Origin", func(t *testing.T) {
		var img bytes.Buffer
		require.NoError(t, png.Encode(&img, image.NewRGBA(image.Rect(0, 0, 4, 4))))
		body := &bytes.Buffer{}
		mw := multipart.NewWriter(body)
		fw, err := mw.CreateFormFile("logo", "logo.png")
		require.NoError(t, err)
		_, err = fw.Write(img.Bytes())
		require.NoError(t, err)
		require.NoError(t, mw.Close())

		req := httptest.NewRequest("POST", "/api/v1/admin/settings/logo", body)
		req.Header.Set("Content-Type", mw.FormDataContentType())
		req.Header.Set("Cookie", admin)
		req.Header.Set("Origin", "https://evil.example")
		requireOriginMessage(t, h.send(req), "https://evil.example")
	})

	t.Run("a cross-site unsafe request that sent no Origin is refused on Sec-Fetch-Site", func(t *testing.T) {
		res := h.send(newReq("DELETE", followPath(id), "", map[string]string{"Cookie": staff, "Sec-Fetch-Site": "same-site"}))
		requireOriginMessage(t, res, "Sec-Fetch-Site: same-site")
	})
}

// What the guard leaves alone: callers that are not a browser acting for
// someone, and every safe method.
func TestOriginGuard_LeavesOthersAlone(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	staff := h.session(t, asStaff)
	ticketBody := fmt.Sprintf(`{"subject":"s","description":"d","category_id":"%s","priority":"low"}`, h.catID)

	t.Run("an API key with no Origin and no Sec-Fetch-Site", func(t *testing.T) {
		res := h.send(newReq("POST", "/api/v1/tickets", ticketBody,
			map[string]string{"Authorization": "ApiKey " + h.apiKey, "Content-Type": "application/json"}))
		require.Equal(t, http.StatusCreated, res.StatusCode, readBody(t, res))
	})
	t.Run("a cross-site GET with a cookie is a safe method", func(t *testing.T) {
		res := h.send(newReq("GET", "/api/v1/me", "", map[string]string{"Cookie": staff, "Sec-Fetch-Site": "cross-site"}))
		require.Equal(t, http.StatusOK, res.StatusCode, readBody(t, res))
	})
	t.Run("the same-origin POST a browser makes", func(t *testing.T) {
		res := h.send(newReq("POST", "/api/v1/tickets", ticketBody,
			map[string]string{"Cookie": staff, "Content-Type": "application/json", "Origin": "http://localhost:8080", "Sec-Fetch-Site": "same-origin"}))
		require.Equal(t, http.StatusCreated, res.StatusCode, readBody(t, res))
	})
	t.Run("a foreign Origin is refused whatever the credential: an API key learns nothing from the answer", func(t *testing.T) {
		good := h.send(newReq("GET", "/api/v1/me", "", map[string]string{"Authorization": "ApiKey " + h.apiKey, "Origin": "https://evil.example"}))
		bad := h.send(newReq("GET", "/api/v1/me", "", map[string]string{"Authorization": "ApiKey not-a-key", "Origin": "https://evil.example"}))
		none := h.send(newReq("GET", "/api/v1/me", "", map[string]string{"Origin": "https://evil.example"}))
		bodies := []string{readBody(t, good), readBody(t, bad), readBody(t, none)}
		for i, res := range []*http.Response{good, bad, none} {
			require.Equal(t, http.StatusForbidden, res.StatusCode, bodies[i])
		}
		require.Equal(t, bodies[0], bodies[1])
		require.Equal(t, bodies[0], bodies[2])
	})
}

// buildRouter's root chain also runs for a path no route answers and a method
// no route allows (the root NotFound and MethodNotAllowed sit inside it), so
// the guard and the per-account limit apply to those. That is intended: a
// foreign page learns nothing about which routes exist, and an unrouted write
// from a signed-in caller is a write for the budget's purposes. A caller with
// neither a foreign Origin nor an exhausted budget still sees 404 and 405.
func TestRequestPolicy_AppliesToUnroutedRequests(t *testing.T) {
	h, cleanup := newHarnessCfg(t, 0, "", func(c *config.Config) { c.ActorRateLimitPerMinute = 2 })
	defer cleanup()
	key := map[string]string{"Authorization": "ApiKey " + h.apiKey}
	with := func(extra map[string]string) map[string]string {
		m := map[string]string{}
		for k, v := range key {
			m[k] = v
		}
		for k, v := range extra {
			m[k] = v
		}
		return m
	}

	t.Run("a foreign Origin gets 403 for a path that is not a route and a method that is not allowed", func(t *testing.T) {
		requireOriginMessage(t, h.send(newReq("GET", "/api/v1/no/such/route", "", with(map[string]string{"Origin": "https://evil.example"}))), "https://evil.example")
		requireOriginMessage(t, h.send(newReq("PATCH", "/api/v1/auth/local/login", "", with(map[string]string{"Origin": "https://evil.example"}))), "https://evil.example")
	})

	t.Run("no Origin: still the JSON 404 and 405 with Allow", func(t *testing.T) {
		res := h.send(newReq("GET", "/api/v1/no/such/route", "", key))
		require.Equal(t, http.StatusNotFound, res.StatusCode)
		require.Equal(t, "no_such_route", errCode(t, []byte(readBody(t, res))))
		res = h.send(newReq("GET", "/api/v1/auth/local/login", "", nil))
		require.Equal(t, http.StatusMethodNotAllowed, res.StatusCode)
		require.Equal(t, "POST", res.Header.Get("Allow"))
	})

	t.Run("an unrouted write by a signed-in caller spends its budget; an unrouted read does not", func(t *testing.T) {
		for i := 0; i < 5; i++ {
			res := h.send(newReq("GET", "/api/v1/no/such/route", "", key))
			require.Equal(t, http.StatusNotFound, res.StatusCode)
		}
		for i := 0; i < 2; i++ {
			res := h.send(newReq("POST", "/api/v1/no/such/route", "", key))
			require.Equal(t, http.StatusNotFound, res.StatusCode, "write %d is within the budget of 2", i+1)
		}
		res := h.send(newReq("POST", "/api/v1/no/such/route", "", key))
		require.Equal(t, http.StatusTooManyRequests, res.StatusCode, "the third unrouted write is refused")
	})
}

// The identity provider posts the assertion from its own origin: the one
// route the guard does not cover, by an exact comparison.
func TestOriginGuard_SAMLACSIsExempt(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	res := h.send(newReq("POST", "/api/v1/auth/saml/acs", "SAMLResponse=x",
		map[string]string{"Content-Type": "application/x-www-form-urlencoded", "Origin": "https://idp.example"}))
	body := readBody(t, res)
	require.NotEqual(t, "origin_not_allowed", errCode(t, []byte(body)), "reached the handler: %d %s", res.StatusCode, body)
	// Not configured here, which the handler says itself.
	require.Equal(t, http.StatusServiceUnavailable, res.StatusCode, body)

	// The route next door is covered.
	res = h.send(newReq("GET", "/api/v1/auth/saml/login", "", map[string]string{"Origin": "https://idp.example"}))
	requireOriginMessage(t, res, "https://idp.example")
}

// The single-logout landing is outside the check as well: an identity provider
// posts to it from its own origin, and it reads nothing and answers a constant.
func TestOriginGuard_SAMLSLOIsExempt(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	res := h.send(newReq("POST", "/api/v1/auth/saml/slo", "SAMLRequest=x",
		map[string]string{"Content-Type": "application/x-www-form-urlencoded", "Origin": "https://idp.example"}))
	body := readBody(t, res)
	require.NotContains(t, body, "origin_not_allowed", "reached the handler: %d", res.StatusCode)
	require.Equal(t, http.StatusSeeOther, res.StatusCode, body)
}

// MCP: the same guard, with the Sec-Fetch-Site rule added.
func TestMCPOrigin_CrossSiteWithoutOriginIsRefused(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	reached := false
	handler := h.srv.ProtectMCP(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached = true }))

	for site, want := range map[string]int{"cross-site": 403, "same-site": 403, "same-origin": 200, "none": 200, "": 200} {
		t.Run("Sec-Fetch-Site "+site, func(t *testing.T) {
			reached = false
			req := httptest.NewRequest("POST", "/mcp", strings.NewReader(`{}`))
			req.Header.Set("Authorization", "ApiKey "+h.apiKey)
			if site != "" {
				req.Header.Set("Sec-Fetch-Site", site)
			}
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			require.Equal(t, want, rec.Code, rec.Body.String())
			require.Equal(t, want == 200, reached)
			if want == 403 {
				requireOriginMessage(t, rec.Result(), "Sec-Fetch-Site: "+site)
			}
		})
	}
	t.Run("a cross-site GET is a safe method", func(t *testing.T) {
		req := httptest.NewRequest("GET", "/mcp/sse", nil)
		req.Header.Set("Authorization", "ApiKey "+h.apiKey)
		req.Header.Set("Sec-Fetch-Site", "cross-site")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		require.Equal(t, 200, rec.Code)
	})
}

func TestServer_AcceptedOrigin(t *testing.T) {
	// One harness at a time: each holds its seed rows in an open transaction.
	t.Run("usable", func(t *testing.T) {
		h, cleanup := newHarness(t)
		defer cleanup()
		require.Equal(t, "http://localhost:8080", h.srv.AcceptedOrigin())
	})
	t.Run("no usable origin", func(t *testing.T) {
		h, cleanup := newHarnessCfg(t, 0, "", func(c *config.Config) { c.BaseURL = "ftp://helpdesk.example.com" })
		defer cleanup()
		require.Equal(t, "", h.srv.AcceptedOrigin())
	})
}

// ── C-10: headers ──────────────────────────────────────────────────────────

func TestSecurityHeaders_NoStoreOnAPI(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	noStore := func(t *testing.T, res *http.Response) {
		t.Helper()
		require.Equal(t, "no-store", res.Header.Get("Cache-Control"), "%s %d", res.Request.URL.Path, res.StatusCode)
	}
	get := func(path string, hdr map[string]string) *http.Response {
		req := newReq("GET", path, "", hdr)
		res := h.send(req)
		res.Request = req
		return res
	}

	t.Run("/api/v1/me", func(t *testing.T) {
		res := get("/api/v1/me", map[string]string{"Authorization": "ApiKey " + h.apiKey})
		require.Equal(t, http.StatusOK, res.StatusCode)
		noStore(t, res)
	})
	t.Run("sign-in", func(t *testing.T) {
		req := newReq("POST", "/api/v1/auth/local/login", `{"email":"admin@test.local","password":"password"}`, map[string]string{"Content-Type": "application/json"})
		res := h.send(req)
		res.Request = req
		require.Equal(t, http.StatusOK, res.StatusCode)
		noStore(t, res)
	})
	t.Run("a new API key, whose secret is in the body", func(t *testing.T) {
		req := newReq("POST", "/api/v1/me/api-keys", `{"name":"k","scopes":["tickets:read"],"expires_at":"2027-06-01T00:00:00Z"}`,
			map[string]string{"Cookie": h.session(t, asAdmin), "Content-Type": "application/json"})
		res := h.send(req)
		res.Request = req
		require.Equal(t, http.StatusCreated, res.StatusCode, readBody(t, res))
		noStore(t, res)
	})
	t.Run("a refusal", func(t *testing.T) {
		noStore(t, get("/api/v1/me", nil))
		noStore(t, get("/api/v1/no/such/route", nil))
	})
	t.Run("/mcp", func(t *testing.T) {
		handler := h.srv.ProtectMCP(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(200) }))
		for _, tc := range []struct {
			path string
			hdr  map[string]string
		}{
			{"/mcp", map[string]string{"Authorization": "ApiKey " + h.apiKey}},
			{"/mcp/sse", map[string]string{"Authorization": "ApiKey " + h.apiKey}},
			{"/mcp", nil}, // the 401
		} {
			req := newReq("GET", tc.path, "", tc.hdr)
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			require.Equal(t, "no-store", rec.Header().Get("Cache-Control"), "%s %d", tc.path, rec.Code)
		}
	})
}

func spa(t *testing.T, baseURL string) http.Handler {
	t.Helper()
	ui := fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("<html></html>")}}
	return server.NewSPAHandler(ui, nil, baseURL)
}

// The logo is public and cached five minutes on purpose; a handler that wants
// another value sets over the default.
func TestSecurityHeaders_LogoKeepsItsCache(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	var img bytes.Buffer
	require.NoError(t, png.Encode(&img, image.NewRGBA(image.Rect(0, 0, 4, 4))))
	res := uploadLogo(t, h, "logo.png", img.Bytes())
	require.Equal(t, http.StatusOK, res.StatusCode, readBody(t, res))

	res = h.send(newReq("GET", "/api/v1/logo", "", nil))
	require.Equal(t, http.StatusOK, res.StatusCode)
	require.Equal(t, "public, max-age=300", res.Header.Get("Cache-Control"))
}

func TestSecurityHeaders_AttachmentIsPrivateNoCache(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ticketID := ticketForUpload(t, h)
	up := uploadAttachment(t, h, ticketID, "notes.txt", []byte("hello"))
	require.Equal(t, http.StatusCreated, up.StatusCode, readBody(t, up))
	id := attachmentIDNamed(t, h, ticketID, "notes.txt")

	res := h.do(t, http.MethodGet, "/api/v1/tickets/"+ticketID+"/attachments/"+id, nil)
	require.Equal(t, http.StatusOK, res.StatusCode)
	require.Equal(t, "private, no-cache", res.Header.Get("Cache-Control"),
		"a browser may keep it but must ask before showing it to someone whose access was removed")
}

func TestSecurityHeaders_HSTSOnlyForHTTPS(t *testing.T) {
	for _, tc := range []struct {
		baseURL string
		want    string
	}{
		{"https://helpdesk.example.com", "max-age=31536000"},
		{"http://localhost:8080", ""},
	} {
		t.Run(tc.baseURL, func(t *testing.T) {
			h, cleanup := newHarnessCfg(t, 0, "", func(c *config.Config) { c.BaseURL = tc.baseURL })
			defer cleanup()

			// The API, an answer and a refusal.
			for _, path := range []string{"/api/v1/site", "/api/v1/me", "/api/v1/no/such/route"} {
				res := h.send(newReq("GET", path, "", nil))
				require.Equal(t, tc.want, res.Header.Get("Strict-Transport-Security"), path)
			}
			// MCP.
			rec := httptest.NewRecorder()
			h.srv.ProtectMCP(http.NotFoundHandler()).ServeHTTP(rec, httptest.NewRequest("GET", "/mcp", nil))
			require.Equal(t, tc.want, rec.Header().Get("Strict-Transport-Security"), "/mcp")
			// The SPA shell, which is outside the router.
			rec = httptest.NewRecorder()
			spa(t, tc.baseURL).ServeHTTP(rec, httptest.NewRequest("GET", "/some/page", nil))
			require.Equal(t, tc.want, rec.Header().Get("Strict-Transport-Security"), "the SPA shell")
			if tc.want != "" {
				require.NotContains(t, rec.Header().Get("Strict-Transport-Security"), "includeSubDomains")
				require.NotContains(t, rec.Header().Get("Strict-Transport-Security"), "preload")
			}
		})
	}
}

// The no-store default is set before the handler runs and not by wrapping the
// writer, so the real SSE transport still flushes its first event to a client
// while the stream is open.
func TestMCPSSE_StillFlushes(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	mcpSrv := mcp.New(h.ticketSvc, h.srv, h.categorySvc)
	ts := httptest.NewServer(h.srv.ProtectMCP(mcpSrv.Handler()))
	defer ts.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/mcp/sse", nil)
	require.NoError(t, err)
	req.Header.Set("Authorization", "ApiKey "+h.apiKey)
	res, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer res.Body.Close()

	require.Equal(t, http.StatusOK, res.StatusCode)
	// The SSE transport chooses its own Cache-Control, which is what a handler
	// that wants another value does; the point here is that the stream flushes.
	line, err := bufio.NewReader(res.Body).ReadString('\n')
	require.NoError(t, err, "an event reached the client while the stream was still open")
	require.True(t, strings.HasPrefix(line, "event:"), line)
}

// ── DE-8 ───────────────────────────────────────────────────────────────────

// The debug line wrote the whole Set-Cookie value, a live session, to a log
// that is read by more people and kept longer than the session lives.
func TestRequestLogger_NeverLogsCookieValue(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(prev) })

	res := h.send(newReq("POST", "/api/v1/auth/local/login", `{"email":"admin@test.local","password":"password"}`,
		map[string]string{"Content-Type": "application/json"}))
	require.Equal(t, http.StatusOK, res.StatusCode)
	var value string
	for _, c := range res.Cookies() {
		if c.Name == auth.SessionName {
			value = c.Value
		}
	}
	require.NotEmpty(t, value, "the sign-in set a session cookie")

	logged := buf.String()
	require.Contains(t, logged, "session_cookie_out=true", "the line still says a cookie was set")
	require.NotContains(t, logged, value, "the cookie's value is in the log")
	require.NotContains(t, logged, url.QueryEscape(value))
	require.NotContains(t, logged, "set-cookie")
}

// ── C-05 ───────────────────────────────────────────────────────────────────

// With TRUSTED_PROXIES naming the connecting address, two clients behind it
// each have their own address-keyed budget; without it they share the proxy's.
func TestClientAddress_TwoXFFClientsHaveTheirOwnBudgets(t *testing.T) {
	signup := func(h *harness, xff string, i int) int {
		hdr := map[string]string{"Content-Type": "application/json"}
		if xff != "" {
			hdr["X-Forwarded-For"] = xff
		}
		res := h.send(newReq("POST", "/api/v1/auth/signup", fmt.Sprintf(`{"email":"p%d@test.local"}`, i), hdr))
		res.Body.Close()
		return res.StatusCode
	}
	// httptest connects every request from 192.0.2.1.
	t.Run("trusted proxy", func(t *testing.T) {
		h, cleanup := newHarnessCfg(t, 2, "", func(c *config.Config) {
			c.TrustedProxies = config.PrefixList{netip.MustParsePrefix("192.0.2.1/32")}
		})
		defer cleanup()
		require.NoError(t, h.adminSvc.SetBool(context.Background(), admin.KeySelfSignupEnabled, true))
		for i := 0; i < 2; i++ {
			require.NotEqual(t, http.StatusTooManyRequests, signup(h, "198.51.100.7", i))
		}
		require.Equal(t, http.StatusTooManyRequests, signup(h, "198.51.100.7", 2), "client A spent its budget")
		for i := 0; i < 2; i++ {
			require.NotEqual(t, http.StatusTooManyRequests, signup(h, "198.51.100.8", i), "client B has its own")
		}
		require.Equal(t, http.StatusTooManyRequests, signup(h, "198.51.100.8", 2))
		// A forged left-hand entry does not give a fresh budget.
		require.Equal(t, http.StatusTooManyRequests, signup(h, "203.0.113.9, 198.51.100.8", 3))
	})
	t.Run("no trusted proxies: the header is ignored, one budget", func(t *testing.T) {
		h, cleanup := newHarnessWithRateLimit(t, 2)
		defer cleanup()
		require.NoError(t, h.adminSvc.SetBool(context.Background(), admin.KeySelfSignupEnabled, true))
		for i := 0; i < 2; i++ {
			require.NotEqual(t, http.StatusTooManyRequests, signup(h, "198.51.100.7", i))
		}
		require.Equal(t, http.StatusTooManyRequests, signup(h, "198.51.100.8", 2))
	})
}

// ── C-05: per account ──────────────────────────────────────────────────────

func newActorHarness(t *testing.T, limit int) (*harness, func()) {
	t.Helper()
	return newHarnessCfg(t, 0, "", func(c *config.Config) { c.ActorRateLimitPerMinute = limit })
}

// A write the staff account may attempt on any credential; the handler's own
// answer does not matter, only whether the budget refused it first.
func writeAs(h *harness, hdr map[string]string) *http.Response {
	return h.send(newReq("DELETE", followPath(uuid.New()), "", hdr))
}

func TestActorLimit_HTTP(t *testing.T) {
	t.Run("the 301st write in a minute is refused, and reads are free", func(t *testing.T) {
		h, cleanup := newActorHarness(t, 300)
		defer cleanup()
		key := map[string]string{"Authorization": "ApiKey " + h.apiKey}
		for i := 1; i <= 300; i++ {
			res := writeAs(h, key)
			require.NotEqual(t, http.StatusTooManyRequests, res.StatusCode, "write %d", i)
			res.Body.Close()
		}
		res := writeAs(h, key)
		body := readBody(t, res)
		require.Equal(t, http.StatusTooManyRequests, res.StatusCode, body)
		require.Equal(t, "rate_limited", errCode(t, []byte(body)))
		secs, err := strconv.Atoi(res.Header.Get("Retry-After"))
		require.NoError(t, err)
		require.True(t, secs >= 1 && secs <= 60, secs)
		for i := 0; i < 5; i++ {
			get := h.send(newReq("GET", "/api/v1/me", "", key))
			require.Equal(t, http.StatusOK, get.StatusCode, "a read is never counted")
			get.Body.Close()
		}
	})

	t.Run("two keys of one account share the machine bucket; the session has its own", func(t *testing.T) {
		h, cleanup := newActorHarness(t, 3)
		defer cleanup()
		second, secondHash, err := auth.GenerateToken()
		require.NoError(t, err)
		require.NoError(t, h.authStore.CreateAPIKey(context.Background(), auth.APIKey{
			ID: uuid.New(), Name: "second", HashedToken: secondHash, UserID: h.staffID, Scopes: []string{"tickets:write"}, CreatedAt: time.Now(),
		}, user.RoleStaff))
		keys := []map[string]string{
			{"Authorization": "ApiKey " + h.apiKey},
			{"Authorization": "ApiKey " + second},
			{"Authorization": "ApiKey " + h.apiKey},
		}
		for _, c := range keys {
			res := writeAs(h, c)
			require.NotEqual(t, http.StatusTooManyRequests, res.StatusCode)
			res.Body.Close()
		}
		for _, c := range keys[:2] {
			res := writeAs(h, c)
			require.Equal(t, http.StatusTooManyRequests, res.StatusCode, "the machine budget is spent, on either key")
			res.Body.Close()
		}
		// The session is a bucket of its own, whole.
		for i := 0; i < 3; i++ {
			res := writeAs(h, map[string]string{"Cookie": h.session(t, asStaff)})
			require.NotEqual(t, http.StatusTooManyRequests, res.StatusCode, "session write %d", i)
			res.Body.Close()
		}
		res := writeAs(h, map[string]string{"Cookie": h.session(t, asStaff)})
		require.Equal(t, http.StatusTooManyRequests, res.StatusCode)
		res.Body.Close()
		// Another account is not affected.
		res = h.send(newReq("DELETE", followPath(uuid.New()), "", map[string]string{"Authorization": "ApiKey " + h.adminKey}))
		require.NotEqual(t, http.StatusTooManyRequests, res.StatusCode)
	})

	t.Run("a pending session is never counted", func(t *testing.T) {
		h, cleanup := newActorHarness(t, 1)
		defer cleanup()
		pending := h.sessionCookieFor(t, auth.SessionData{UserID: h.staffID, Role: user.RoleStaff, MFAPassed: false})
		owes := h.sessionCookieFor(t, auth.SessionData{UserID: h.staffID, Role: user.RoleStaff, MFAPassed: true, MustChangePassword: true})
		for i := 0; i < 4; i++ {
			for _, c := range []string{pending, owes} {
				res := writeAs(h, map[string]string{"Cookie": c})
				require.NotEqual(t, http.StatusTooManyRequests, res.StatusCode)
				res.Body.Close()
			}
		}
		// And the account's own budget is still whole.
		res := writeAs(h, map[string]string{"Authorization": "ApiKey " + h.apiKey})
		require.NotEqual(t, http.StatusTooManyRequests, res.StatusCode)
	})

	t.Run("anonymous requests are never counted", func(t *testing.T) {
		h, cleanup := newActorHarness(t, 1)
		defer cleanup()
		for i := 0; i < 4; i++ {
			res := h.send(newReq("POST", "/api/v1/auth/local/login", `{"email":"nobody@test.local","password":"x"}`, map[string]string{"Content-Type": "application/json"}))
			require.Equal(t, http.StatusUnauthorized, res.StatusCode)
			res.Body.Close()
		}
	})

	t.Run("MCP POSTs are counted, after the credential and MFA checks", func(t *testing.T) {
		h, cleanup := newActorHarness(t, 2)
		defer cleanup()
		reached := 0
		handler := h.srv.ProtectMCP(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { reached++; w.WriteHeader(200) }))
		post := func(hdr map[string]string) int {
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, newReq("POST", "/mcp", `{}`, hdr))
			return rec.Code
		}
		key := map[string]string{"Authorization": "ApiKey " + h.apiKey}

		// Refusals before the budget are not counted.
		for i := 0; i < 3; i++ {
			require.Equal(t, http.StatusUnauthorized, post(nil))
			pendingCode := post(map[string]string{"Cookie": h.sessionCookieFor(t, auth.SessionData{UserID: h.staffID, Role: user.RoleStaff, MFAPassed: false})})
			require.Contains(t, []int{http.StatusUnauthorized, http.StatusForbidden}, pendingCode, "a pending session is refused, not counted")
		}
		require.Equal(t, 200, post(key))
		require.Equal(t, 200, post(key))
		require.Equal(t, http.StatusTooManyRequests, post(key))
		// REST and MCP share the account's bucket.
		res := writeAs(h, key)
		require.Equal(t, http.StatusTooManyRequests, res.StatusCode)
		// A GET (the SSE stream) is not counted.
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, newReq("GET", "/mcp/sse", "", key))
		require.Equal(t, 200, rec.Code)
		require.Equal(t, 3, reached, "two POSTs and the stream GET reached the handler; the refused POST did not")
	})

	t.Run("0 is off", func(t *testing.T) {
		h, cleanup := newActorHarness(t, 0)
		defer cleanup()
		// A store that fails every count would refuse a limiter that is on.
		h.failRateCounts()
		for i := 0; i < 20; i++ {
			res := writeAs(h, map[string]string{"Authorization": "ApiKey " + h.apiKey})
			require.NotEqual(t, http.StatusTooManyRequests, res.StatusCode)
			require.NotEqual(t, http.StatusInternalServerError, res.StatusCode)
			res.Body.Close()
		}
	})

	t.Run("a counter that cannot be written is a 500", func(t *testing.T) {
		h, cleanup := newActorHarness(t, 10)
		defer cleanup()
		h.failRateCounts()
		res := writeAs(h, map[string]string{"Authorization": "ApiKey " + h.apiKey})
		body := readBody(t, res)
		require.Equal(t, http.StatusInternalServerError, res.StatusCode, body)
		require.Equal(t, "internal_error", errCode(t, []byte(body)))
		require.NotContains(t, body, "injected failure")
	})
}

// The harness default: no per-account limit, so a suite that writes hundreds
// of times from one account is not an attack (H3-H5's parity matrix relies on it).
// Pinned two ways, each of which fails if the default were the production 300.
func TestActorLimit_HarnessDefaultIsOff(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	require.Equal(t, 0, h.cfg.ActorRateLimitPerMinute, "the harness config leaves the per-account limit off")
	// A limiter that is on would refuse this with a 500, because the count
	// cannot be taken; one that is off never asks.
	h.failRateCounts()
	for i := 0; i < 400; i++ {
		res := writeAs(h, map[string]string{"Authorization": "ApiKey " + h.apiKey})
		require.NotEqual(t, http.StatusTooManyRequests, res.StatusCode, "write %d", i+1)
		require.NotEqual(t, http.StatusInternalServerError, res.StatusCode, "write %d", i+1)
		res.Body.Close()
	}
}

// A leaked low-privilege key spends the machine budget as fast as it likes. It
// must not stop its owner from revoking it or from signing out: those are
// session requests, and the session's budget is not the key's.
func TestActorLimit_LeakedKeyCannotLockOutItsOwner(t *testing.T) {
	h, cleanup := newActorHarness(t, 5)
	defer cleanup()
	ro, roHash, err := auth.GenerateToken()
	require.NoError(t, err)
	roID := uuid.New()
	require.NoError(t, h.authStore.CreateAPIKey(context.Background(), auth.APIKey{
		ID: roID, Name: "ro", HashedToken: roHash, UserID: h.staffID, Scopes: []string{"tickets:read"}, CreatedAt: time.Now(),
	}, user.RoleStaff))
	leaked := map[string]string{"Authorization": "ApiKey " + ro, "Content-Type": "application/json"}
	for i := 1; i <= 5; i++ {
		res := h.send(newReq("POST", "/api/v1/tickets", `{}`, leaked))
		require.Equal(t, http.StatusForbidden, res.StatusCode, "write %d is refused by scope, and counted", i)
		res.Body.Close()
	}
	res := h.send(newReq("POST", "/api/v1/tickets", `{}`, leaked))
	require.Equal(t, http.StatusTooManyRequests, res.StatusCode, "the key's budget is spent")
	res.Body.Close()

	res = h.send(newReq("DELETE", "/api/v1/me/api-keys/"+roID.String(), "", map[string]string{"Cookie": h.session(t, asStaff)}))
	body := readBody(t, res)
	require.Less(t, res.StatusCode, 300, "the owner's session can still revoke the key: %s", body)
	res = h.send(newReq("POST", "/api/v1/auth/local/logout", "", map[string]string{"Cookie": h.session(t, asStaff)}))
	require.NotEqual(t, http.StatusTooManyRequests, res.StatusCode, "and sign out")
	res.Body.Close()
}

// Signing out is a session request: it spends the session's budget and leaves
// the machine bucket as it found it.
func TestActorLimit_LogoutIsNotCountedAgainstTheMachineBucket(t *testing.T) {
	h, cleanup := newActorHarness(t, 2)
	defer cleanup()
	key := map[string]string{"Authorization": "ApiKey " + h.apiKey}
	res := writeAs(h, key)
	require.NotEqual(t, http.StatusTooManyRequests, res.StatusCode)
	res.Body.Close()
	for i := 0; i < 2; i++ {
		res = h.send(newReq("POST", "/api/v1/auth/local/logout", "", map[string]string{"Cookie": h.session(t, asStaff)}))
		require.NotEqual(t, http.StatusTooManyRequests, res.StatusCode, "logout %d", i+1)
		res.Body.Close()
	}
	// One machine write used, one left: logout did not draw on it.
	res = writeAs(h, key)
	require.NotEqual(t, http.StatusTooManyRequests, res.StatusCode, "the machine bucket still has its second write")
	res.Body.Close()
	res = writeAs(h, key)
	require.Equal(t, http.StatusTooManyRequests, res.StatusCode)
	res.Body.Close()
}
