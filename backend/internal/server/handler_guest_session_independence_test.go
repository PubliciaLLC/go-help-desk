package server_test

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// The guest routes are on the cleanup gate's allow-list (S1) by exact path,
// because they never read the session: the viewer comes from the guest token,
// or from nothing. This is the guard that keeps that true, and it runs the
// real handlers. Each route is called three times, with a restricted session,
// a signed-in one, and no cookie at all, each time with a real guest token and
// a valid body. The answers must agree: the same status, the same bytes where
// the answer is a read, and the same shape where it creates something (the
// ids and times differ between calls, the fields do not).

// guestCall is one guest route, made with the cookie the caller passes (nil for
// none). It creates whatever state it needs, so each call is a fresh request.
type guestCall struct {
	name       string
	wantStatus int
	read       bool // a read: the bytes must match exactly
	// do makes the call. token is the one guest token the test seeded for the
	// reads, so a read answers for the same ticket every time.
	do func(t *testing.T, h *harness, s *session, token string) (*http.Response, []byte)
}

// guestSend sends one request to the real server with the session's cookies
// (none when s is nil). A guest route must not write the session: a Set-Cookie
// for it is a failure, whatever else the answer was.
func guestSend(t *testing.T, h *harness, s *session, method, path, token, contentType string, body []byte) (*http.Response, []byte) {
	t.Helper()
	req := httptest.NewRequest(method, path, bytes.NewReader(body))
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if token != "" {
		req.Header.Set("Authorization", "Guest "+token)
	}
	if s != nil {
		for _, c := range s.jar {
			req.AddCookie(c)
		}
	}
	rr := httptest.NewRecorder()
	h.srv.ServeHTTP(rr, req)
	res := rr.Result()
	out, err := io.ReadAll(res.Body)
	require.NoError(t, err)
	res.Body.Close()
	for _, c := range res.Cookies() {
		require.NotEqual(t, auth.SessionName, c.Name, "%s %s wrote the session cookie", method, path)
	}
	return res, out
}

// shapeOf is the JSON value with every scalar replaced by its type and every
// array by its first element's shape: two creations agree when their shapes do.
// An empty answer has the shape "empty".
func shapeOf(t *testing.T, b []byte) string {
	t.Helper()
	if len(b) == 0 {
		return "empty"
	}
	var v any
	require.NoError(t, json.Unmarshal(b, &v), string(b))
	var walk func(any) string
	walk = func(v any) string {
		switch x := v.(type) {
		case map[string]any:
			keys := make([]string, 0, len(x))
			for k := range x {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			var sb strings.Builder
			sb.WriteString("{")
			for _, k := range keys {
				sb.WriteString(k + ":" + walk(x[k]) + ",")
			}
			return sb.String() + "}"
		case []any:
			if len(x) == 0 {
				return "[]"
			}
			return "[" + walk(x[0]) + "]"
		case string:
			return "string"
		case float64:
			return "number"
		case bool:
			return "bool"
		default:
			return "null"
		}
	}
	return walk(v)
}

func guestTicketBody(h *harness) []byte {
	b, _ := json.Marshal(map[string]any{
		"subject": "Dock dead", "description": "x", "category_id": h.catID,
		"guest_email": "visitor@test.local", "guest_name": "Visitor",
	})
	return b
}

func guestCalls() []guestCall {
	return []guestCall{
		{name: "GET /api/v1/guest/fields", wantStatus: http.StatusOK, read: true,
			do: func(t *testing.T, h *harness, s *session, token string) (*http.Response, []byte) {
				return guestSend(t, h, s, http.MethodGet, "/api/v1/guest/fields?category_id="+h.catID.String(), "", "", nil)
			}},
		{name: "POST /api/v1/guest/tickets", wantStatus: http.StatusCreated,
			do: func(t *testing.T, h *harness, s *session, token string) (*http.Response, []byte) {
				return guestSend(t, h, s, http.MethodPost, "/api/v1/guest/tickets", "", "application/json", guestTicketBody(h))
			}},
		{name: "POST /api/v1/guest/resend", wantStatus: http.StatusAccepted,
			do: func(t *testing.T, h *harness, s *session, token string) (*http.Response, []byte) {
				tk, _ := seedGuestTicket(t, h)
				b, _ := json.Marshal(map[string]any{"tracking_number": string(tk.TrackingNumber), "email": "guest@test.local"})
				return guestSend(t, h, s, http.MethodPost, "/api/v1/guest/resend", "", "application/json", b)
			}},
		{name: "GET /api/v1/guest/ticket", wantStatus: http.StatusOK, read: true,
			do: func(t *testing.T, h *harness, s *session, token string) (*http.Response, []byte) {
				return guestSend(t, h, s, http.MethodGet, "/api/v1/guest/ticket", token, "", nil)
			}},
		{name: "GET /api/v1/guest/ccs", wantStatus: http.StatusOK, read: true,
			do: func(t *testing.T, h *harness, s *session, token string) (*http.Response, []byte) {
				return guestSend(t, h, s, http.MethodGet, "/api/v1/guest/ccs", token, "", nil)
			}},
		{name: "POST /api/v1/guest/ccs", wantStatus: http.StatusOK,
			do: func(t *testing.T, h *harness, s *session, token string) (*http.Response, []byte) {
				_, own := seedGuestTicket(t, h)
				b, _ := json.Marshal(map[string]any{"emails": []string{"copied@test.local"}})
				return guestSend(t, h, s, http.MethodPost, "/api/v1/guest/ccs", own, "application/json", b)
			}},
		{name: "DELETE /api/v1/guest/ccs/{ccId}", wantStatus: http.StatusNoContent,
			do: func(t *testing.T, h *harness, s *session, token string) (*http.Response, []byte) {
				tk, own := seedGuestTicket(t, h)
				id, _ := ccLinkOn(t, h, tk.ID, "copied@test.local")
				return guestSend(t, h, s, http.MethodDelete, "/api/v1/guest/ccs/"+id.String(), own, "", nil)
			}},
		{name: "POST /api/v1/guest/follow-up", wantStatus: http.StatusCreated,
			do: func(t *testing.T, h *harness, s *session, token string) (*http.Response, []byte) {
				tk, token := seedGuestTicket(t, h)
				closeGuestTicket(t, h, tk)
				return guestSend(t, h, s, http.MethodPost, "/api/v1/guest/follow-up", token, "", nil)
			}},
		{name: "POST /api/v1/guest/replies", wantStatus: http.StatusCreated,
			do: func(t *testing.T, h *harness, s *session, token string) (*http.Response, []byte) {
				_, own := seedGuestTicket(t, h)
				b, _ := json.Marshal(map[string]any{"body": "any news?"})
				return guestSend(t, h, s, http.MethodPost, "/api/v1/guest/replies", own, "application/json", b)
			}},
		{name: "POST /api/v1/guest/attachments", wantStatus: http.StatusCreated,
			do: func(t *testing.T, h *harness, s *session, token string) (*http.Response, []byte) {
				setGuestUploads(t, h, true)
				_, own := seedGuestTicket(t, h)
				var buf bytes.Buffer
				mw := multipart.NewWriter(&buf)
				fw, err := mw.CreateFormFile("file", "note.txt")
				require.NoError(t, err)
				_, err = fw.Write([]byte("hello"))
				require.NoError(t, err)
				require.NoError(t, mw.Close())
				return guestSend(t, h, s, http.MethodPost, "/api/v1/guest/attachments", own, mw.FormDataContentType(), buf.Bytes())
			}},
	}
}

func TestGuestRoutes_AnswerTheSameWhateverTheSessionCookie(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	enableGuests(t, h)
	mfaOptionalForStaff(t, h)
	directTOTP(t, h) // the account holds a factor, so a password-only session is restricted

	restricted := &session{h: h, jar: cookiesFrom(h.sessionCookieFor(t, auth.SessionData{
		UserID: h.staffID, Role: user.RoleStaff, MFAPassed: true, ProvedWith: "password"}))}
	require.True(t, isRestricted(t, restricted), "precondition: the password-only session is restricted")
	signedIn := verifiedSession(t, h, h.staffID, user.RoleStaff)
	require.False(t, isRestricted(t, signedIn), "precondition: the verified session is not restricted")

	setTicketCC(t, h, true) // the copy routes answer 404 while copy recipients are off
	_, token := seedGuestTicket(t, h)
	for _, tc := range guestCalls() {
		t.Run(tc.name, func(t *testing.T) {
			rRes, rBody := tc.do(t, h, restricted, token)
			sRes, sBody := tc.do(t, h, signedIn, token)
			aRes, aBody := tc.do(t, h, nil, token)
			require.Equal(t, tc.wantStatus, rRes.StatusCode, "restricted: %s", rBody)
			require.Equal(t, tc.wantStatus, sRes.StatusCode, "signed in: %s", sBody)
			require.Equal(t, tc.wantStatus, aRes.StatusCode, "no cookie: %s", aBody)
			if tc.read {
				require.Equal(t, string(sBody), string(rBody), "a restricted session changes the answer")
				require.Equal(t, string(aBody), string(rBody), "no cookie changes the answer")
				return
			}
			require.Equal(t, shapeOf(t, sBody), shapeOf(t, rBody), "a restricted session changes the answer's shape")
			require.Equal(t, shapeOf(t, aBody), shapeOf(t, rBody), "no cookie changes the answer's shape")
		})
	}
}

// The static half: a guest handler that reads the session (an actor, or the
// session store) would be admitted to a restricted browser by the exact
// allow-list above and would only show up in the answers if a test happened to
// make the difference visible. Refuse it in the source.
func TestGuestHandlers_DoNotReadTheSession(t *testing.T) {
	// Every guest handler file, not only handler_guest.go: a guest CC handler
	// in its own file that read the session would otherwise pass the
	// allow-list unseen (WP-10, M1).
	files, err := filepath.Glob("handler_guest*.go")
	require.NoError(t, err)
	require.Contains(t, files, "handler_guest.go")
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		src, err := os.ReadFile(f)
		require.NoError(t, err)
		for _, banned := range []string{"GetActor(", "sessions.Get(", "s.sessions", "SessionName"} {
			require.False(t, strings.Contains(string(src), banned),
				"%s refers to %q: a guest route that reads the session must not be on the cleanup allow-list", f, banned)
		}
	}
}
