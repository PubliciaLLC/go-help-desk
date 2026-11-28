package server_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
)

// C-12: what a JSON body must be, proved through the router on routes the
// decoder sweep touched. The decoder's own rules are in respond_decode_test.go.

// sendAs sends body with the given Content-Type ("" sends none) as the key.
func (h *harness) sendAs(t *testing.T, key, method, path, contentType, body string) *http.Response {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if key != "" {
		req.Header.Set("Authorization", "ApiKey "+key)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	rr := httptest.NewRecorder()
	h.srv.ServeHTTP(rr, req)
	return rr.Result()
}

// The confirmed review probes, one request each.
func TestJSONHygiene_ProbesAreRefused(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ticketID := createTicketIDAsAdmin(t, h)

	cases := []struct {
		name        string
		path        string
		contentType string
		body        string
		wantStatus  int
		wantCode    string
	}{
		{"an unknown field on POST /admin/tags", "/api/v1/admin/tags", "application/json", `{"name":"t1","nmae":"x"}`, 400, "unknown_field"},
		{"bytes after the value on POST /admin/tags", "/api/v1/admin/tags", "application/json", `{"name":"t2"}{"name":"t3"}`, 400, "bad_request"},
		{"no Content-Type on POST /admin/tags", "/api/v1/admin/tags", "", `{"name":"t4"}`, 415, "unsupported_media_type"},
		{"a reply as text/plain", "/api/v1/tickets/" + ticketID + "/replies", "text/plain", `{"body":"hello"}`, 415, "unsupported_media_type"},
		{"a reply with a form type", "/api/v1/tickets/" + ticketID + "/replies", "application/x-www-form-urlencoded", `body=hello`, 415, "unsupported_media_type"},
		{"an unknown field in a reply", "/api/v1/tickets/" + ticketID + "/replies", "application/json", `{"body":"hello","internal_note":true}`, 400, "unknown_field"},
		{"over 1 MiB on a route the tag handlers do not own", "/api/v1/admin/groups", "application/json", `{"name":"` + strings.Repeat("a", 1<<20) + `"}`, 413, "request_too_large"},
		{"an unknown field on the ticket PATCH", "/api/v1/tickets/" + ticketID, "application/json", `{"subjecct":"x"}`, 400, "unknown_field"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			method := http.MethodPost
			if strings.HasSuffix(tc.path, ticketID) {
				method = http.MethodPatch
			}
			res := h.sendAs(t, h.adminKey, method, tc.path, tc.contentType, tc.body)
			require.Equal(t, tc.wantStatus, res.StatusCode)
			code, _ := envelopeOf(t, res)
			require.Equal(t, tc.wantCode, code)
		})
	}

	t.Run("nothing was written by the refused tag requests", func(t *testing.T) {
		res := h.doAsAdmin(t, http.MethodGet, "/api/v1/admin/tags", nil)
		defer res.Body.Close()
		var tags []struct {
			Name string `json:"name"`
		}
		decodeJSON(t, res, &tags)
		for _, tg := range tags {
			require.NotContains(t, []string{"t1", "t2", "t3", "t4"}, tg.Name)
		}
	})

	t.Run("a good request through the same routes still works", func(t *testing.T) {
		res := h.sendAs(t, h.adminKey, http.MethodPost, "/api/v1/admin/tags", "application/json; charset=utf-8", `{"name":"fine"}`)
		res.Body.Close()
		require.Equal(t, http.StatusCreated, res.StatusCode)
	})
}

// The three routes that accept no body at all, and the decoder's other rules
// on them.
func TestJSONHygiene_EmptyBodyRoutes(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	require.NoError(t, h.adminSvc.SetBool(ctx, admin.KeyGuestSubmissionEnabled, true))
	ticketID := createTicketIDAsAdmin(t, h)

	cases := []struct {
		name   string
		method string
		path   string
		key    string
		ok     int
	}{
		{"PATCH /tickets/{id}", http.MethodPatch, "/api/v1/tickets/" + ticketID, h.apiKey, http.StatusOK},
		{"POST /tickets/{id}/resolve", http.MethodPost, "/api/v1/tickets/" + ticketID + "/resolve", h.apiKey, http.StatusOK},
		{"POST /guest/resend", http.MethodPost, "/api/v1/guest/resend", "", http.StatusAccepted},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			for _, ct := range []string{"", "application/json"} {
				res := h.sendAs(t, tc.key, tc.method, tc.path, ct, "")
				res.Body.Close()
				require.Equal(t, tc.ok, res.StatusCode, "an empty body, Content-Type %q", ct)
			}
		})
	}

	// White space alone is as empty as nothing, with or without a media type to
	// name for it.
	t.Run("white space alone is an empty body", func(t *testing.T) {
		for _, tc := range cases {
			for _, ct := range []string{"", "text/plain"} {
				res := h.sendAs(t, tc.key, tc.method, tc.path, ct, " \n")
				res.Body.Close()
				require.Equal(t, tc.ok, res.StatusCode, "%s: white space, Content-Type %q", tc.name, ct)
			}
		}
	})

	t.Run("a body on those routes is held to the rules", func(t *testing.T) {
		for _, tc := range cases {
			res := h.sendAs(t, tc.key, tc.method, tc.path, "text/plain", `{}`)
			require.Equal(t, http.StatusUnsupportedMediaType, res.StatusCode, tc.name)
			res.Body.Close()
			res = h.sendAs(t, tc.key, tc.method, tc.path, "application/json", `{"nope":1}`)
			require.Equal(t, http.StatusBadRequest, res.StatusCode, tc.name)
			code, _ := envelopeOf(t, res)
			require.Equal(t, "unknown_field", code, tc.name)
		}
	})
}

// A form legitimately sends these, or the documentation promises they are
// ignored, so they are declared and stay ignored (never a 400).
func TestJSONHygiene_DeclaredFieldsAreAcceptedAndIgnored(t *testing.T) {
	t.Run("a guest reply's internal flag", func(t *testing.T) {
		h, cleanup := newHarness(t)
		defer cleanup()
		tk, token := seedGuestTicket(t, h)

		res := h.doGuest(t, http.MethodPost, "/api/v1/guest/replies", token,
			map[string]any{"body": "still jammed", "internal": true})
		res.Body.Close()
		require.Equal(t, http.StatusCreated, res.StatusCode)
		replies, err := h.ticketSvc.ListReplies(context.Background(), tk.ID)
		require.NoError(t, err)
		require.Len(t, replies, 1)
		require.False(t, replies[0].Internal, "a guest cannot file an internal note")
	})

	t.Run("a guest ticket's priority, type and item", func(t *testing.T) {
		h, cleanup := newHarness(t)
		defer cleanup()
		ctx := context.Background()
		require.NoError(t, h.adminSvc.SetBool(ctx, admin.KeyGuestSubmissionEnabled, true))

		res := h.doGuest(t, http.MethodPost, "/api/v1/guest/tickets", "", map[string]any{
			"subject": "S", "description": "d", "category_id": h.catID.String(),
			"guest_email": "walkin@test.local", "guest_name": "Sam",
			"priority": "critical", "type_id": "not-a-uuid", "item_id": 7,
		})
		defer res.Body.Close()
		require.Equal(t, http.StatusCreated, res.StatusCode)
		var out map[string]string
		decodeJSON(t, res, &out)
		tk, err := h.ticketSvc.GetByTrackingNumber(ctx, ticket.TrackingNumber(out["tracking_number"]))
		require.NoError(t, err)
		require.Equal(t, ticket.PriorityMedium, tk.Priority)
		require.Nil(t, tk.TypeID)
		require.Nil(t, tk.ItemID)
	})

	t.Run("a guest ticket still refuses a field nobody declared", func(t *testing.T) {
		h, cleanup := newHarness(t)
		defer cleanup()
		require.NoError(t, h.adminSvc.SetBool(context.Background(), admin.KeyGuestSubmissionEnabled, true))
		res := h.doGuest(t, http.MethodPost, "/api/v1/guest/tickets", "", map[string]any{
			"subject": "S", "description": "d", "category_id": h.catID.String(),
			"guest_email": "walkin@test.local", "guest_name": "Sam", "guest_nmae": "typo",
		})
		require.Equal(t, http.StatusBadRequest, res.StatusCode)
		code, _ := envelopeOf(t, res)
		require.Equal(t, "unknown_field", code)
	})

	// The documentation said a category_id (on a type) and a type_id (on an
	// item) in the PATCH body is ignored, so both stay accepted and ignored.
	t.Run("a type's category_id and an item's type_id", func(t *testing.T) {
		h, cleanup := newHarness(t)
		defer cleanup()
		ctx := context.Background()
		c, tp, it := mkCTI(t, h)
		other, otherType, _ := mkCTI(t, h)

		res := h.doAsAdmin(t, http.MethodPatch, ctiBase+"/"+c.ID.String()+"/types/"+tp.ID.String(),
			map[string]any{"name": "Renamed type", "category_id": other.ID.String()})
		res.Body.Close()
		require.Equal(t, http.StatusOK, res.StatusCode)
		gotType, err := h.categorySvc.GetType(ctx, tp.ID)
		require.NoError(t, err)
		require.Equal(t, "Renamed type", gotType.Name, "the rest of the body is applied")
		require.Equal(t, c.ID, gotType.CategoryID, "the category_id changed nothing")

		res = h.doAsAdmin(t, http.MethodPatch, ctiBase+"/"+c.ID.String()+"/types/"+tp.ID.String()+"/items/"+it.ID.String(),
			map[string]any{"name": "Renamed item", "type_id": otherType.ID.String()})
		res.Body.Close()
		require.Equal(t, http.StatusOK, res.StatusCode)
		gotItem, err := h.categorySvc.GetItem(ctx, it.ID)
		require.NoError(t, err)
		require.Equal(t, "Renamed item", gotItem.Name)
		require.Equal(t, tp.ID, gotItem.TypeID, "the type_id changed nothing")

		// Whatever the value is: it is ignored, not read.
		res = h.doAsAdmin(t, http.MethodPatch, ctiBase+"/"+c.ID.String()+"/types/"+tp.ID.String(),
			map[string]any{"category_id": 7})
		res.Body.Close()
		require.Equal(t, http.StatusOK, res.StatusCode)
	})

	t.Run("signup's password and display name", func(t *testing.T) {
		h, cleanup := newHarness(t)
		defer cleanup()
		ctx := context.Background()
		require.NoError(t, h.adminSvc.SetBool(ctx, admin.KeySelfSignupEnabled, true))
		require.NoError(t, h.adminSvc.SetBool(ctx, admin.KeyOpenRegistrationEnabled, true))
		res := h.doUnauth(t, http.MethodPost, "/api/v1/auth/signup",
			map[string]any{"email": "carol@signup.test", "display_name": "Carol", "password": "ignored-by-design"})
		res.Body.Close()
		require.Equal(t, http.StatusAccepted, res.StatusCode)

		res = h.doUnauth(t, http.MethodPost, "/api/v1/auth/signup",
			map[string]any{"email": "carol@signup.test", "full_name": "Carol"})
		require.Equal(t, http.StatusBadRequest, res.StatusCode)
		code, _ := envelopeOf(t, res)
		require.Equal(t, "unknown_field", code)
	})
}

// GET /tickets and GET /admin/audit refuse a limit or offset that is not a
// number they can use, as MCP does; a limit above the maximum is clamped.
func TestPaging_RefusedThroughTheRouter(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	for _, base := range []string{"/api/v1/tickets", "/api/v1/admin/audit"} {
		for query, wantCode := range map[string]string{
			"?limit=abc":  "invalid_limit",
			"?limit=-5":   "invalid_limit",
			"?limit=0":    "invalid_limit",
			"?offset=xyz": "invalid_offset",
			"?offset=-1":  "invalid_offset",
		} {
			t.Run(base+query, func(t *testing.T) {
				res := h.doAsAdmin(t, http.MethodGet, base+query, nil)
				require.Equal(t, http.StatusBadRequest, res.StatusCode)
				code, _ := envelopeOf(t, res)
				require.Equal(t, wantCode, code)
			})
		}
		t.Run(base+" a limit above the maximum is clamped, not refused", func(t *testing.T) {
			res := h.doAsAdmin(t, http.MethodGet, base+"?limit=100000&offset=0", nil)
			res.Body.Close()
			require.Equal(t, http.StatusOK, res.StatusCode)
		})
	}
}

// C-14: GET /admin/users without page is page 1 of 50, with the total, and
// reads nothing else from the query (the parameters an old client sent that did
// nothing still do nothing).
func TestListUsers_UnpagedIsFirstPageOf50(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	seedBulkUsers(t, h, 205) // plus the three seeded accounts: 208

	for _, q := range []string{"", "?limit=5", "?limit=200&offset=0", "?offset=10", "?role=admin", "?q=Bulk%201", "?per_page=200"} {
		got := listUsersAt(t, h, q)
		require.Equal(t, http.StatusOK, got.status, q)
		require.Len(t, got.users, 50, "unpaged is the first 50 (%q)", q)
		require.Equal(t, "208", got.total, "with the total (%q)", q)
	}

	t.Run("it is the same answer as page=1", func(t *testing.T) {
		require.Equal(t, listUsersAt(t, h, "?page=1").raw, listUsersAt(t, h, "").raw)
	})
	t.Run("a bad parameter on an unpaged request is not read", func(t *testing.T) {
		require.Equal(t, http.StatusOK, listUsersAt(t, h, "?role=owner&per_page=x").status)
	})
	t.Run("a client that wants more asks for it", func(t *testing.T) {
		require.Len(t, listUsersAt(t, h, "?page=1&per_page=200").users, 200)
	})
}

// No handler may decode a request body any other way than decodeJSON or
// decodeOptionalJSON: a raw json.NewDecoder over the body would skip the
// media-type, unknown-field and trailing-data rules, and 413.
func TestJSONHygiene_NoHandlerDecodesABodyItself(t *testing.T) {
	files, err := filepath.Glob("*.go")
	require.NoError(t, err)
	require.NotEmpty(t, files)
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		src, err := os.ReadFile(f)
		require.NoError(t, err)
		text := string(src)
		require.NotContains(t, text, "DecodeJSON(", f+" still calls the old DecodeJSON")
		require.NotContains(t, text, "NewDecoder(r.Body", f)
		require.NotContains(t, text, "NewDecoder(http.MaxBytesReader", f)
	}
}
