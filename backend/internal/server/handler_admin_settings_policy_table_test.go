package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/publiciallc/go-help-desk/backend/internal/config"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	authmw "github.com/publiciallc/go-help-desk/backend/internal/middleware"
)

// GET /admin/settings/policy is the table's two columns the settings pages need:
// which keys ask for a fresh proof, and which the server keeps. Read from the
// table, sorted, and arrays even when empty. The route itself is WP-R's; this
// calls the handler, which needs nothing from the Server but its configuration
// (BASE_URL, for connections_base_url).
func TestSettingsPolicy_MatchesTable(t *testing.T) {
	rr := httptest.NewRecorder()
	(&Server{cfg: &config.Config{BaseURL: "https://help.example.com"}}).handleGetSettingsPolicy(rr, httptest.NewRequest(http.MethodGet, "/api/v1/admin/settings/policy", nil))
	if rr.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rr.Code, rr.Body)
	}
	var got struct {
		StepUp     []string `json:"step_up"`
		ServerKept []string `json:"server_kept"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got.StepUp, admin.StepUpKeys()) {
		t.Errorf("step_up = %v, want %v", got.StepUp, admin.StepUpKeys())
	}
	if !slices.Equal(got.ServerKept, admin.ServerKeptKeys()) {
		t.Errorf("server_kept = %v, want %v", got.ServerKept, admin.ServerKeptKeys())
	}
	if !slices.IsSorted(got.StepUp) || !slices.IsSorted(got.ServerKept) {
		t.Error("the lists are not sorted")
	}
}

// plainText keeps a stranger's bytes from being anything but text: no control
// characters of any kind, and none that only change how neighbouring text is
// drawn. A right-to-left override in a refused origin makes an administrator
// read "http://moc.evil" for "http://evil.com"; a zero-width character makes
// two different origins look like one.
func TestPlainText_StripsWhatOnlyChangesHowTextIsDrawn(t *testing.T) {
	cases := []struct {
		name, in, want string
	}{
		{"plain", "http://helpdesk.example:8080", "http://helpdesk.example:8080"},
		{"C0 and DEL", "a\x00b\tc\nd\x7fe", "abcde"},
		{"C1 controls", "a\u0080b\u0085c\u009fd", "abcd"},
		{"a right-to-left override", "http://evil\u202e.com", "http://evil.com"},
		{"the isolates", "a\u2066b\u2067c\u2068d\u2069e", "abcde"},
		{"a zero-width space, joiner and BOM", "ex\u200bam\u200dple\ufeff.com", "example.com"},
		{"a line and a paragraph separator", "a\u2028b\u2029c", "abc"},
		{"the replacement character", "a\ufffdb", "ab"},
		{"text that is not Latin survives", "http://bücher.example", "http://bücher.example"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := plainText(tc.in, 200); got != tc.want {
				t.Errorf("plainText(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

// The handler refuses an OAuth client itself, whatever the route does (C-04).
// Through the router a service user never gets this far: it holds no
// administrator role (the schema forbids it), so the route's role check answers
// first and a test of that would not notice the handler losing its own
// refusal. So BearerAuth wraps the handler directly, with a lookup that hands
// back a service user whose role the route WOULD let in, and the handler must
// still answer session_required, before it has read the body.
func TestUpdateSettings_RefusesAnOAuthClientItself(t *testing.T) {
	const jwtSecret = "a-test-secret-that-is-long-enough-to-sign"
	client := auth.OAuthClient{ID: uuid.New(), ClientID: "settings-writer", HashedSecret: "hashed", Scopes: []string{"settings:write"}}
	svcUser := user.User{ID: uuid.New(), Role: user.RoleAdmin, ServiceAccount: true}
	lookup := authmw.OAuthClientLookupFunc(func(context.Context, string) (auth.OAuthClient, user.User, bool, error) {
		return client, svcUser, true, nil
	})
	token, err := auth.IssueAccessToken(client, client.Scopes, jwtSecret)
	if err != nil {
		t.Fatal(err)
	}

	h := authmw.BearerAuth(jwtSecret, lookup)(http.HandlerFunc((&Server{}).handleUpdateSettings))
	req := httptest.NewRequest(http.MethodPatch, "/api/v1/admin/settings", strings.NewReader(`{"site_name":"Evil Desk"}`))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)

	if rr.Code != http.StatusForbidden {
		t.Fatalf("status %d, want 403: %s", rr.Code, rr.Body)
	}
	var e struct {
		Error struct{ Code string } `json:"error"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &e); err != nil || e.Error.Code != "session_required" {
		t.Fatalf("code %q (%v), want session_required: %s", e.Error.Code, err, rr.Body)
	}
}
