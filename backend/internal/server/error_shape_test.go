package server_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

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

	cases := []struct {
		name string
		do   func() *http.Response
	}{
		{"unauthenticated /api/nope", func() *http.Response { return h.doUnauth(t, http.MethodGet, "/api/nope", nil) }},
		{"unauthenticated /api/v1/nope", func() *http.Response { return h.doUnauth(t, http.MethodGet, "/api/v1/nope", nil) }},
		{"staff /api/v1/nope", func() *http.Response { return h.do(t, http.MethodGet, "/api/v1/nope", nil) }},
		{"staff under a ticket id that does not exist", func() *http.Response {
			return h.do(t, http.MethodGet, "/api/v1/tickets/x/nope", nil)
		}},
		{"staff under a real ticket", func() *http.Response {
			return h.do(t, http.MethodGet, "/api/v1/tickets/"+ticketID+"/nope", nil)
		}},
		{"admin under /admin", func() *http.Response { return h.doAsAdmin(t, http.MethodGet, "/api/v1/admin/nope", nil) }},
		{"POST to an unknown path", func() *http.Response {
			return h.doAsAdmin(t, http.MethodPost, "/api/v1/nope", map[string]string{"a": "b"})
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resp := tc.do()
			require.Equal(t, http.StatusNotFound, resp.StatusCode)
			code, msg := envelopeOf(t, resp)
			// A ticket id that names nothing is the ticket gate's own 404, which
			// is also the envelope; every other case is the router's.
			require.Equal(t, "not_found", code)
			require.NotEmpty(t, msg)
		})
	}

	t.Run("the router's 404 says no such route", func(t *testing.T) {
		resp := h.doAsAdmin(t, http.MethodGet, "/api/v1/admin/nope", nil)
		_, msg := envelopeOf(t, resp)
		require.Equal(t, "no such route", msg)
	})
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

	t.Run("a body just under the cap is still read", func(t *testing.T) {
		resp := h.doAsAdmin(t, http.MethodPost, "/api/v1/admin/tags", map[string]string{"name": "fine-" + uuid.NewString()})
		resp.Body.Close()
		require.Equal(t, http.StatusCreated, resp.StatusCode)
	})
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
