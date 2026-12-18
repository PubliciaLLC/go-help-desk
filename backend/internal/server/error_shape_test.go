package server_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// envelopeOf reads the API's one error shape from a response and checks it was
// served as JSON. A refusal in any other shape is what C-11 removes.
func envelopeOf(t *testing.T, resp *http.Response) (code, message string) {
	t.Helper()
	defer resp.Body.Close()
	require.Equal(t, "application/json", resp.Header.Get("Content-Type"))
	raw, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	var env struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	require.NoError(t, json.Unmarshal(raw, &env), string(raw))
	require.NotEmpty(t, env.Error.Code, string(raw))
	return env.Error.Code, env.Error.Message
}

// The middleware's own refusals, reached through the router. The unit-level
// cases (every middleware, every branch) are in the middleware package; this
// proves the ones a request can reach are the envelope end to end.
func TestErrorShape_MiddlewareRefusalsAreJSON(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	t.Run("401 unauthorized", func(t *testing.T) {
		resp := h.doUnauth(t, http.MethodGet, "/api/v1/admin/users", nil)
		require.Equal(t, http.StatusUnauthorized, resp.StatusCode)
		code, _ := envelopeOf(t, resp)
		require.Equal(t, "unauthorized", code)
	})
	t.Run("403 forbidden", func(t *testing.T) {
		resp := h.doAsUser(t, http.MethodGet, "/api/v1/admin/users", nil)
		require.Equal(t, http.StatusForbidden, resp.StatusCode)
		code, _ := envelopeOf(t, resp)
		require.Equal(t, "forbidden", code)
	})
	t.Run("403 session_required for a key on a person-only route", func(t *testing.T) {
		resp := h.do(t, http.MethodPut, "/api/v1/tickets/"+createTicketIDAsAdmin(t, h)+"/follow", nil)
		require.Equal(t, http.StatusForbidden, resp.StatusCode)
		code, _ := envelopeOf(t, resp)
		require.Equal(t, "session_required", code)
	})
	t.Run("403 insufficient_scope", func(t *testing.T) {
		key := seedStaffKey(t, h, "tickets:read")
		req := httptest.NewRequest(http.MethodPost, "/api/v1/tickets", strings.NewReader(`{}`))
		req.Header.Set("Authorization", "ApiKey "+key)
		req.Header.Set("Content-Type", "application/json")
		rr := httptest.NewRecorder()
		h.srv.ServeHTTP(rr, req)
		require.Equal(t, http.StatusForbidden, rr.Code)
		code, msg := envelopeOf(t, rr.Result())
		require.Equal(t, "insufficient_scope", code)
		require.Equal(t, "this credential does not carry the tickets:write scope", msg)
	})
}

func TestErrorShape_UnknownPathIs404JSON(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ticketID := createTicketIDAsAdmin(t, h)

	// The router's own 404 is no_such_route; the ticket gate's 404 for an id
	// that names nothing is not_found. The two must stay apart: the SPA treats
	// not_found on a DELETE as "already gone" and no_such_route as a bug.
	const (
		routerCode = "no_such_route"
		routerMsg  = "no such route"
	)
	cases := []struct {
		name     string
		do       func() *http.Response
		wantCode string
		wantMsg  string
	}{
		{"unauthenticated /api/nope", func() *http.Response { return h.doUnauth(t, http.MethodGet, "/api/nope", nil) }, routerCode, routerMsg},
		{"unauthenticated /api/v1/nope", func() *http.Response { return h.doUnauth(t, http.MethodGet, "/api/v1/nope", nil) }, routerCode, routerMsg},
		{"staff /api/v1/nope", func() *http.Response { return h.do(t, http.MethodGet, "/api/v1/nope", nil) }, routerCode, routerMsg},
		{"staff under a ticket id that does not exist", func() *http.Response {
			return h.do(t, http.MethodGet, "/api/v1/tickets/x/nope", nil)
		}, "not_found", ""},
		{"staff under a real ticket", func() *http.Response {
			return h.do(t, http.MethodGet, "/api/v1/tickets/"+ticketID+"/nope", nil)
		}, routerCode, routerMsg},
		{"admin under /admin", func() *http.Response { return h.doAsAdmin(t, http.MethodGet, "/api/v1/admin/nope", nil) }, routerCode, routerMsg},
		{"POST to an unknown path", func() *http.Response {
			return h.doAsAdmin(t, http.MethodPost, "/api/v1/nope", map[string]string{"a": "b"})
		}, routerCode, routerMsg},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resp := tc.do()
			require.Equal(t, http.StatusNotFound, resp.StatusCode)
			code, msg := envelopeOf(t, resp)
			require.Equal(t, tc.wantCode, code)
			if tc.wantMsg != "" {
				require.Equal(t, tc.wantMsg, msg)
			} else {
				require.NotEqual(t, routerMsg, msg, "the gate's 404 must not read as the router's")
			}
		})
	}
}

func TestErrorShape_WrongMethodIs405JSONWithAllow(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ticketID := createTicketIDAsAdmin(t, h)

	cases := []struct {
		name      string
		method    string
		path      string
		wantAllow []string
	}{
		{"collection", http.MethodDelete, "/api/v1/tickets", []string{"GET", "POST"}},
		{"public GET-only route", http.MethodPost, "/api/v1/site", []string{"GET"}},
		{"route inside a sub-router", http.MethodPut, "/api/v1/tickets/" + ticketID + "/tags", []string{"GET", "POST"}},
		{"route under /admin", http.MethodPut, "/api/v1/admin/tags", []string{"GET", "POST"}},
		{"health", http.MethodPost, "/health", []string{"GET"}},
		// chi routes on RawPath when it is set, so the Allow lookup must too:
		// %2F is one segment (/{id}, DELETE only), not two (/{id}/restore).
		{"encoded slash in a param", http.MethodGet, "/api/v1/admin/tags/a%2Frestore", []string{"DELETE"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resp := h.doAsAdmin(t, tc.method, tc.path, nil)
			require.Equal(t, http.StatusMethodNotAllowed, resp.StatusCode)
			require.ElementsMatch(t, tc.wantAllow, resp.Header.Values("Allow"), "one Allow line per method")
			code, _ := envelopeOf(t, resp)
			require.Equal(t, "method_not_allowed", code)
		})
	}
}

// A body over the 1 MiB cap is 413 request_too_large, not 400. Reached through
// the two tag routes; every other JSON route has it too since the decoder sweep
// (TestJSONHygiene_ProbesAreRefused, TestDecodeJSON_Refusals).
func TestDecodeJSON_OversizeIs413(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ticketID := createTicketIDAsAdmin(t, h)
	big := `{"name":"` + strings.Repeat("a", 1<<20) + `"}`

	for _, path := range []string{"/api/v1/admin/tags", "/api/v1/tickets/" + ticketID + "/tags"} {
		t.Run(path, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(big))
			req.Header.Set("Authorization", "ApiKey "+h.adminKey)
			req.Header.Set("Content-Type", "application/json")
			rr := httptest.NewRecorder()
			h.srv.ServeHTTP(rr, req)
			require.Equal(t, http.StatusRequestEntityTooLarge, rr.Code)
			code, _ := envelopeOf(t, rr.Result())
			require.Equal(t, "request_too_large", code)
		})
	}

	t.Run("control: an ordinary small body is still read", func(t *testing.T) {
		resp := h.doAsAdmin(t, http.MethodPost, "/api/v1/admin/tags", map[string]string{"name": "fine-" + uuid.NewString()})
		resp.Body.Close()
		require.Equal(t, http.StatusCreated, resp.StatusCode)
	})

	// The cap itself: a body of exactly maxJSONBody bytes is read, one byte
	// more is 413. Leading whitespace pads it, so the decoder has to read all
	// of it before it reaches the value.
	const maxJSONBody = 1 << 20
	post := func(t *testing.T, size int) *httptest.ResponseRecorder {
		value := `{"name":"edge-` + uuid.NewString() + `"}`
		body := strings.Repeat(" ", size-len(value)) + value
		require.Len(t, body, size)
		req := httptest.NewRequest(http.MethodPost, "/api/v1/admin/tags", strings.NewReader(body))
		req.Header.Set("Authorization", "ApiKey "+h.adminKey)
		req.Header.Set("Content-Type", "application/json")
		rr := httptest.NewRecorder()
		h.srv.ServeHTTP(rr, req)
		return rr
	}
	t.Run("exactly the cap is accepted", func(t *testing.T) {
		require.Equal(t, http.StatusCreated, post(t, maxJSONBody).Code)
	})
	t.Run("one byte over the cap is 413", func(t *testing.T) {
		rr := post(t, maxJSONBody+1)
		require.Equal(t, http.StatusRequestEntityTooLarge, rr.Code)
		code, _ := envelopeOf(t, rr.Result())
		require.Equal(t, "request_too_large", code)
	})
}

// A name of the wrong type says which field is wrong (the decoder names it),
// where it used to answer with Go's own words or "invalid JSON".
func TestAddTicketTag_NameOfTheWrongTypeNamesTheField(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ticketID := createTicketIDAsAdmin(t, h)

	resp := h.doRawBody(t, http.MethodPost, "/api/v1/tickets/"+ticketID+"/tags", h.apiKey, `{"name":5}`)
	require.Equal(t, http.StatusBadRequest, resp.StatusCode)
	code, msg := envelopeOf(t, resp)
	require.Equal(t, "bad_request", code)
	require.Equal(t, `"name" must be a string`, msg)
}

// F11: a tag with no name is the caller's mistake, not a server fault.
func TestAddTicketTag_EmptyNameIs400(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ticketID := createTicketIDAsAdmin(t, h)

	for name, body := range map[string]string{
		"no name":         `{}`,
		"blank name":      `{"name":"  "}`,
		"empty string":    `{"name":""}`,
		"whitespace only": "{\"name\":\"\\t \\n\"}",
	} {
		t.Run(name, func(t *testing.T) {
			resp := h.doRawBody(t, http.MethodPost, "/api/v1/tickets/"+ticketID+"/tags", h.apiKey, body)
			require.Equal(t, http.StatusBadRequest, resp.StatusCode)
			code, _ := envelopeOf(t, resp)
			require.Equal(t, "bad_request", code)
		})
	}

	t.Run("a deleted tag is still 403 tag_deleted", func(t *testing.T) {
		resp := h.doAsAdmin(t, http.MethodPost, "/api/v1/admin/tags", map[string]string{"name": "gone"})
		var created struct {
			ID string `json:"id"`
		}
		decodeJSON(t, resp, &created)
		del := h.doAsAdmin(t, http.MethodDelete, "/api/v1/admin/tags/"+created.ID, nil)
		del.Body.Close()
		require.Equal(t, http.StatusNoContent, del.StatusCode)

		add := h.doAsAdmin(t, http.MethodPost, "/api/v1/tickets/"+ticketID+"/tags", map[string]string{"name": "gone"})
		require.Equal(t, http.StatusForbidden, add.StatusCode)
		code, _ := envelopeOf(t, add)
		require.Equal(t, "tag_deleted", code)
	})
}

// The Allow header of a 405 is built from a snapshot of the router. A route
// registered after the snapshot, or a mount the snapshot reads differently
// from the router, would send a wrong Allow with nothing else going red. So:
// walk the real router, and for every concrete path (each route with its
// parameters filled) and every method no route answers there, the 405 handler
// must name exactly the methods the walk found for that path. A concrete path
// can match more than one pattern (/custom-fields/order is also
// /custom-fields/{id}), so the oracle is the union over every pattern that
// matches, found by a regexp rather than by chi.
func TestErrorShape_AllowAgreesWithEveryRoute(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	type route struct {
		re       *regexp.Regexp
		method   string
		concrete string
	}
	param := regexp.MustCompile(`\{[^}]*\}|\*`)
	var routes []route
	err := chi.Walk(h.srv.RouterForTest(), func(method, pattern string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		// A mount root is answered with and without its trailing slash.
		pat := pattern
		if len(pat) > 1 {
			pat = strings.TrimSuffix(pat, "/")
		}
		parts := param.Split(pat, -1)
		for i, p := range parts {
			parts[i] = regexp.QuoteMeta(p)
		}
		routes = append(routes, route{
			re:       regexp.MustCompile("^" + strings.Join(parts, `[^/]+`) + "$"),
			method:   method,
			concrete: param.ReplaceAllString(pat, "ph0"),
		})
		return nil
	})
	require.NoError(t, err)
	require.Greater(t, len(routes), 100, "the walk should find the whole API")

	all := []string{
		http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut,
		http.MethodPatch, http.MethodDelete, http.MethodOptions,
	}
	seen := map[string]bool{}
	for _, rt := range routes {
		if seen[rt.concrete] {
			continue
		}
		seen[rt.concrete] = true

		have := map[string]bool{}
		for _, other := range routes {
			if other.re.MatchString(rt.concrete) {
				have[other.method] = true
			}
		}
		var want []string
		for _, m := range all {
			if have[m] {
				want = append(want, m)
			}
		}
		for _, m := range all {
			if have[m] {
				continue
			}
			rr := httptest.NewRecorder()
			h.srv.MethodNotAllowedForTest(rr, httptest.NewRequest(m, rt.concrete, nil))
			require.Equal(t, http.StatusMethodNotAllowed, rr.Code, "%s %s", m, rt.concrete)
			require.Equal(t, want, rr.Header().Values("Allow"), "%s %s", m, rt.concrete)
		}
	}
}
