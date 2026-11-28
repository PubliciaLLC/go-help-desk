package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const guardBase = "http://localhost:8080"

// guardServe runs one request through a guard for guardBase and returns the
// recorder and whether the handler behind it ran.
func guardServe(g *originGuard, method, path string, hdr map[string]string) (*httptest.ResponseRecorder, bool) {
	reached := false
	h := g.wrap(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		reached = true
		w.WriteHeader(http.StatusNoContent)
	}))
	req := httptest.NewRequest(method, path, nil)
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec, reached
}

func refusalMessage(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var env struct {
		Error struct{ Code, Message string } `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("not the envelope: %q", rec.Body.String())
	}
	if env.Error.Code != "origin_not_allowed" {
		t.Fatalf("code %q, want origin_not_allowed", env.Error.Code)
	}
	return env.Error.Message
}

// DESIGN -> One request policy -> 1: the rule, case by case.
func TestOriginGuard_Allows(t *testing.T) {
	const acs = "/api/v1/auth/saml/acs"
	cases := []struct {
		name   string
		method string
		path   string
		hdr    map[string]string
		want   int // 204: reached; 403: refused
	}{
		{"same origin POST", "POST", "/api/v1/x", map[string]string{"Origin": guardBase}, 204},
		{"foreign Origin POST", "POST", "/api/v1/x", map[string]string{"Origin": "https://evil.example"}, 403},
		{"foreign Origin GET is refused too", "GET", "/api/v1/x", map[string]string{"Origin": "https://evil.example"}, 403},
		{"a sibling port of the same host", "POST", "/api/v1/x", map[string]string{"Origin": "http://localhost:9999"}, 403},
		{"a sibling subdomain", "POST", "/api/v1/x", map[string]string{"Origin": "http://evil.localhost:8080"}, 403},
		{"null Origin", "POST", "/api/v1/x", map[string]string{"Origin": "null"}, 403},
		{"null Origin on GET", "GET", "/api/v1/x", map[string]string{"Origin": "null"}, 403},
		{"no Origin, Sec-Fetch-Site same-site, POST", "POST", "/api/v1/x", map[string]string{"Sec-Fetch-Site": "same-site"}, 403},
		{"no Origin, Sec-Fetch-Site cross-site, POST", "POST", "/api/v1/x", map[string]string{"Sec-Fetch-Site": "cross-site"}, 403},
		{"no Origin, Sec-Fetch-Site cross-site, DELETE", "DELETE", "/api/v1/x", map[string]string{"Sec-Fetch-Site": "cross-site"}, 403},
		{"no Origin, Sec-Fetch-Site cross-site, PUT", "PUT", "/api/v1/x", map[string]string{"Sec-Fetch-Site": "cross-site"}, 403},
		{"no Origin, Sec-Fetch-Site same-origin, POST", "POST", "/api/v1/x", map[string]string{"Sec-Fetch-Site": "same-origin"}, 204},
		{"no Origin, Sec-Fetch-Site none, POST", "POST", "/api/v1/x", map[string]string{"Sec-Fetch-Site": "none"}, 204},
		{"an unknown Sec-Fetch-Site value is not same-origin", "POST", "/api/v1/x", map[string]string{"Sec-Fetch-Site": "whatever"}, 403},
		{"neither header (curl, an SDK)", "POST", "/api/v1/x", nil, 204},
		{"cross-site GET is a safe method", "GET", "/api/v1/x", map[string]string{"Sec-Fetch-Site": "cross-site"}, 204},
		{"cross-site HEAD", "HEAD", "/api/v1/x", map[string]string{"Sec-Fetch-Site": "cross-site"}, 204},
		{"cross-site OPTIONS", "OPTIONS", "/api/v1/x", map[string]string{"Sec-Fetch-Site": "cross-site"}, 204},
		{"a right Origin outranks Sec-Fetch-Site", "POST", "/api/v1/x", map[string]string{"Origin": guardBase, "Sec-Fetch-Site": "same-site"}, 204},
		// The identity provider posts the assertion from its own origin.
		{"SAML ACS POST with a foreign Origin", "POST", acs, map[string]string{"Origin": "https://idp.example"}, 204},
		{"SAML ACS POST with Origin null (a redirect chain)", "POST", acs, map[string]string{"Origin": "null"}, 204},
		{"SAML ACS POST cross-site, no Origin", "POST", acs, map[string]string{"Sec-Fetch-Site": "cross-site"}, 204},
		{"the exemption is that one method and path", "GET", acs, map[string]string{"Origin": "https://idp.example"}, 403},
		{"not a prefix match", "POST", acs + "/x", map[string]string{"Origin": "https://idp.example"}, 403},
		{"not a sibling route", "POST", "/api/v1/auth/saml/login", map[string]string{"Origin": "https://idp.example"}, 403},
	}
	g := newOriginGuard(guardBase)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec, reached := guardServe(g, tc.method, tc.path, tc.hdr)
			if reached != (tc.want == 204) || (tc.want == 403 && rec.Code != 403) {
				t.Fatalf("status %d reached=%v, want %d", rec.Code, reached, tc.want)
			}
			if tc.want == 403 {
				refusalMessage(t, rec)
				if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
					t.Errorf("Content-Type %q", ct)
				}
			}
		})
	}
}

// Two Origin lines are not one origin: the policy refuses a repeated header.
func TestOriginGuard_RepeatedOriginIsRefused(t *testing.T) {
	g := newOriginGuard(guardBase)
	req := httptest.NewRequest("POST", "/api/v1/x", nil)
	req.Header.Add("Origin", guardBase)
	req.Header.Add("Origin", guardBase)
	rec := httptest.NewRecorder()
	g.wrap(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Fatal("reached") })).ServeHTTP(rec, req)
	if rec.Code != 403 {
		t.Fatalf("status %d", rec.Code)
	}
}

// The message says what is wrong and who can fix it, naming both origins.
func TestOriginGuard_MessageNamesBothOrigins(t *testing.T) {
	g := newOriginGuard("http://localhost:8080/ignored/path")
	rec, _ := guardServe(g, "POST", "/api/v1/x", map[string]string{"Origin": "http://helpdesk:8080"})
	want := "This request came from http://helpdesk:8080, but this help desk is configured as http://localhost:8080. " +
		"If that is not the address in your browser, the administrator must set BASE_URL to it."
	if got := refusalMessage(t, rec); got != want {
		t.Fatalf("message\n got: %s\nwant: %s", got, want)
	}

	t.Run("no Origin: Sec-Fetch-Site is named", func(t *testing.T) {
		rec, _ := guardServe(g, "POST", "/api/v1/x", map[string]string{"Sec-Fetch-Site": "same-site"})
		if got := refusalMessage(t, rec); !strings.Contains(got, "came from Sec-Fetch-Site: same-site, but") {
			t.Fatalf("message %q", got)
		}
	})

	t.Run("what the caller sent is truncated and carries no control characters", func(t *testing.T) {
		hostile := "https://evil.example/" + strings.Repeat("a", 500) + "\x01\x1b[31mred"
		rec, _ := guardServe(g, "POST", "/api/v1/x", map[string]string{"Origin": hostile})
		got := refusalMessage(t, rec)
		for _, r := range got {
			if r < 0x20 || r == 0x7f {
				t.Fatalf("control character %q in %q", r, got)
			}
		}
		if len(got) > 200+len("This request came from , but this help desk is configured as http://localhost:8080. If that is not the address in your browser, the administrator must set BASE_URL to it.") {
			t.Fatalf("the message is %d bytes", len(got))
		}
	})

	t.Run("a BASE_URL with no usable origin is named as it was written", func(t *testing.T) {
		g := newOriginGuard("ftp://helpdesk.example.com")
		rec, _ := guardServe(g, "POST", "/api/v1/x", map[string]string{"Origin": "https://helpdesk.example.com"})
		if got := refusalMessage(t, rec); !strings.Contains(got, "configured as ftp://helpdesk.example.com.") {
			t.Fatalf("message %q", got)
		}
	})
}

func captureLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })
	return &buf
}

// A script on a foreign page can refuse itself a hundred times a second; the
// log carries one record a minute per distinct origin.
func TestOriginGuard_WarnRateLimited(t *testing.T) {
	buf := captureLog(t)
	g := newOriginGuard(guardBase)
	now := time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC)
	g.now = func() time.Time { return now }

	refuse := func(origin string) {
		if rec, _ := guardServe(g, "POST", "/api/v1/auth/local/login", map[string]string{"Origin": origin}); rec.Code != 403 {
			t.Fatalf("status %d", rec.Code)
		}
	}
	count := func() int { return strings.Count(buf.String(), `msg="origin refused"`) }

	refuse("http://helpdesk:8080")
	now = now.Add(30 * time.Second)
	refuse("http://helpdesk:8080")
	if got := count(); got != 1 {
		t.Fatalf("two refusals in a minute wrote %d records, want 1:\n%s", got, buf)
	}
	refuse("http://other:8080")
	if got := count(); got != 2 {
		t.Fatalf("a different origin has its own minute: %d records", got)
	}
	now = now.Add(31 * time.Second)
	refuse("http://helpdesk:8080")
	if got := count(); got != 3 {
		t.Fatalf("a minute later it is logged again: %d records", got)
	}
	out := buf.String()
	for _, want := range []string{"level=WARN", "received=http://helpdesk:8080", "expected=http://localhost:8080", "method=POST", "path=/api/v1/auth/local/login"} {
		if !strings.Contains(out, want) {
			t.Errorf("the record lacks %q:\n%s", want, out)
		}
	}
}

func TestOriginGuard_RecentRefusals(t *testing.T) {
	g := newOriginGuard(guardBase)
	now := time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC)
	g.now = func() time.Time { return now }
	refuse := func(origin string, n int) {
		for i := 0; i < n; i++ {
			guardServe(g, "POST", "/api/v1/x", map[string]string{"Origin": origin})
		}
	}

	if got := g.recentRefusals(now); len(got) != 0 {
		t.Fatalf("a guard that refused nothing reports %v", got)
	}

	refuse("http://a:1", 2)
	refuse("http://b:1", 5)
	refuse("http://c:1", 1)
	got := g.recentRefusals(now)
	if len(got) != 3 || got[0].Received != "http://b:1" || got[0].Count != 5 || got[1].Count != 2 || got[2].Count != 1 {
		t.Fatalf("by count, most first: %+v", got)
	}
	if !got[0].Last.Equal(now) {
		t.Errorf("Last %v", got[0].Last)
	}

	// Only the last 24 hours, and at most five.
	now = now.Add(25 * time.Hour)
	if got := g.recentRefusals(now); len(got) != 0 {
		t.Fatalf("older than a day is not reported: %+v", got)
	}
	for i := 0; i < 8; i++ {
		refuse(fmt.Sprintf("http://n%d:1", i), i+1)
	}
	got = g.recentRefusals(now)
	if len(got) != 5 || got[0].Count != 8 || got[4].Count != 4 {
		t.Fatalf("up to five: %+v", got)
	}
}

// The map is bounded: a page that varies its Origin cannot grow memory.
func TestOriginGuard_SeenIsBounded(t *testing.T) {
	g := newOriginGuard(guardBase)
	now := time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC)
	g.now = func() time.Time { return now }
	captureLog(t)
	for i := 0; i < 200; i++ {
		now = now.Add(time.Second)
		guardServe(g, "POST", "/api/v1/x", map[string]string{"Origin": fmt.Sprintf("http://n%d:1", i)})
	}
	if n := len(g.seen); n != 32 {
		t.Fatalf("%d entries, want 32", n)
	}
	// The oldest went; the newest stayed.
	if _, ok := g.seen["http://n199:1"]; !ok {
		t.Error("the newest was evicted")
	}
	if _, ok := g.seen["http://n0:1"]; ok {
		t.Error("the oldest stayed")
	}
}
