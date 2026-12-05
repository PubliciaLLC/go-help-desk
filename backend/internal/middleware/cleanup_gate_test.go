package middleware

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
)

// The allow-list the gate is tested with. It is a stub: the server pins its
// real contents, and these tests are about the matching.
var gateStubAllow = []string{
	"GET /api/v1/me",
	"POST /api/v1/auth/local/logout",
	"GET /api/v1/branding/*",
}

// The gate's refusal, pinned: the code the client switches on and the words
// the person reads.
const (
	cleanupCode    = "mfa_cleanup_required"
	cleanupMessage = "The account's second step has changed, and this session has not proved it. Verify with a factor the account has now, or end this session."
)

func TestCleanupOnlyGate_PassesEverythingWhenNotRestricted(t *testing.T) {
	cases := []struct {
		name  string
		actor *Actor
	}{
		{"no actor", nil},
		{"ordinary session", &Actor{MFAPassed: true, FactorVerified: true}},
		{"pending sign-in", &Actor{MFAPassed: false}},
		{"machine credential", &Actor{Machine: true, Scopes: []string{"tickets:read"}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			for _, probe := range []struct{ method, path string }{
				{http.MethodGet, "/api/v1/tickets"},
				{http.MethodPost, "/api/v1/me/mfa/enroll"},
				{http.MethodGet, "/api/v1/me"},
			} {
				reached := false
				next := http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached = true })
				req := httptest.NewRequest(probe.method, probe.path, nil)
				if tc.actor != nil {
					req = setActor(req, tc.actor)
				}
				rr := httptest.NewRecorder()
				CleanupOnlyGate(gateStubAllow)(next).ServeHTTP(rr, req)
				require.True(t, reached, "%s %s was refused by the gate", probe.method, probe.path)
			}
		})
	}
}

func TestCleanupOnlyGate_RestrictedSessionReachesOnlyTheAllowList(t *testing.T) {
	cases := []struct {
		name    string
		method  string
		path    string
		allowed bool
	}{
		{"exact entry", http.MethodGet, "/api/v1/me", true},
		{"exact entry, other method", http.MethodPost, "/api/v1/me", false},
		{"exact entry, longer path", http.MethodGet, "/api/v1/me/connections", false},
		{"exact entry, trailing slash", http.MethodGet, "/api/v1/me/", false},
		{"exact entry, prefix of it", http.MethodGet, "/api/v1/m", false},
		{"logout by POST", http.MethodPost, "/api/v1/auth/local/logout", true},
		{"logout by GET", http.MethodGet, "/api/v1/auth/local/logout", false},
		{"prefix entry, one segment", http.MethodGet, "/api/v1/branding/manifest.webmanifest", true},
		{"prefix entry, nested", http.MethodGet, "/api/v1/branding/icons/favicon.png", true},
		{"prefix entry, wrong method", http.MethodPost, "/api/v1/branding/icons/favicon.png", false},
		{"prefix entry, not a segment boundary", http.MethodGet, "/api/v1/brandingx", false},
		// The gate compares RawPath when the request has one: an encoded slash
		// is one segment to chi, so it is not under the prefix. Compared by Path
		// it would be (Path decodes %2F to /), and the gate would let it through.
		{"prefix entry, encoded slash in place of the boundary", http.MethodGet, "/api/v1/branding%2Ficons%2Ffavicon.png", false},
		{"ticket list", http.MethodGet, "/api/v1/tickets", false},
		{"factor enrolment", http.MethodPost, "/api/v1/me/mfa/enroll", false},
		{"MCP", http.MethodPost, "/mcp", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			reached := false
			next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				reached = true
				w.WriteHeader(http.StatusNoContent)
			})
			req := setActor(httptest.NewRequest(tc.method, tc.path, nil), &Actor{CleanupOnly: true, MFAPassed: true})
			rr := httptest.NewRecorder()
			CleanupOnlyGate(gateStubAllow)(next).ServeHTTP(rr, req)

			if tc.allowed {
				require.True(t, reached, "the gate refused an allow-listed route")
				require.Equal(t, http.StatusNoContent, rr.Code)
				return
			}
			require.False(t, reached, "the gate let a route outside the allow-list reach its handler")
			require.Equal(t, http.StatusForbidden, rr.Code)
			require.Equal(t, "application/json", rr.Header().Get("Content-Type"))
			var body struct {
				Error struct {
					Code    string `json:"code"`
					Message string `json:"message"`
				} `json:"error"`
			}
			require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &body))
			require.Equal(t, cleanupCode, body.Error.Code)
			require.Equal(t, cleanupMessage, body.Error.Message)
		})
	}
}

func TestCleanupOnlyGate_EmptyAllowListRefusesEverything(t *testing.T) {
	next := http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Fatal("nothing is on the allow-list, so nothing may reach the handler")
	})
	req := setActor(httptest.NewRequest(http.MethodGet, "/api/v1/me", nil), &Actor{CleanupOnly: true})
	rr := httptest.NewRecorder()
	CleanupOnlyGate(nil)(next).ServeHTTP(rr, req)
	require.Equal(t, http.StatusForbidden, rr.Code)
}
