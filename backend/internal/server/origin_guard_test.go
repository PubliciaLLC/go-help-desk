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
	const slo = "/api/v1/auth/saml/slo"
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
		{"SAML SLO POST with a foreign Origin", "POST", slo, map[string]string{"Origin": "https://idp.example"}, 204},
		{"SAML SLO POST with Origin null", "POST", slo, map[string]string{"Origin": "null"}, 204},
		{"the SLO exemption is POST only", "GET", slo, map[string]string{"Origin": "https://idp.example"}, 403},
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

	// The default port is never shown: an operator reads this and edits BASE_URL
	// to match, and "https://x:443" invites writing exactly that. The comparison
	// stays on the canonical form, so both spellings still match.
	t.Run("the default port is not shown", func(t *testing.T) {
		for _, tc := range []struct{ base, want string }{
			{"https://help.example.com", "https://help.example.com"},
			{"https://help.example.com:443", "https://help.example.com"},
			{"http://help.example.com:80/path", "http://help.example.com"},
			{"https://help.example.com:8443", "https://help.example.com:8443"},
			{"http://localhost:8080", "http://localhost:8080"},
			{"https://[2001:db8::1]:443", "https://[2001:db8::1]"},
			{"https://[2001:db8::1]:8443", "https://[2001:db8::1]:8443"},
		} {
			g := newOriginGuard(tc.base)
			rec, _ := guardServe(g, "POST", "/api/v1/x", map[string]string{"Origin": "http://elsewhere:8080"})
			if got, want := refusalMessage(t, rec), "configured as "+tc.want+". If"; !strings.Contains(got, want) {
				t.Errorf("BASE_URL %q: message %q lacks %q", tc.base, got, want)
			}
			if got := g.accepted(); got != tc.want {
				t.Errorf("BASE_URL %q: accepted %q, want %q", tc.base, got, tc.want)
			}
		}
		buf := captureLog(t)
		g := newOriginGuard("https://help.example.com:443")
		guardServe(g, "POST", "/api/v1/x", map[string]string{"Origin": "http://elsewhere:8080"})
		if !strings.Contains(buf.String(), "expected=https://help.example.com ") {
			t.Errorf("the WARN record shows the default port:\n%s", buf)
		}
	})

	t.Run("both spellings of the default port still match", func(t *testing.T) {
		g := newOriginGuard("https://help.example.com")
		for _, o := range []string{"https://help.example.com", "https://help.example.com:443", "HTTPS://Help.Example.com"} {
			if _, reached := guardServe(g, "POST", "/api/v1/x", map[string]string{"Origin": o}); !reached {
				t.Errorf("Origin %q was refused", o)
			}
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

// What the guard remembers is for an administrator's page, so it must not be
// something a stranger can fill with text of their choosing or crowd out.
func TestOriginGuard_RefusedListCannotBeCrowdedOrPoisoned(t *testing.T) {
	newG := func() (*originGuard, *time.Time) {
		g := newOriginGuard(guardBase)
		now := time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC)
		g.now = func() time.Time { return now }
		captureLog(t)
		return g, &now
	}
	post := func(g *originGuard, hdr map[string]string) {
		t.Helper()
		if rec, _ := guardServe(g, "POST", "/api/v1/x", hdr); rec.Code != 403 {
			t.Fatalf("%v: status %d", hdr, rec.Code)
		}
	}

	t.Run("made-up origins cannot evict a genuine repeated one", func(t *testing.T) {
		g, now := newG()
		for i := 0; i < 3; i++ {
			post(g, map[string]string{"Origin": "http://helpdesk:8080"})
		}
		for i := 0; i < 100; i++ {
			*now = now.Add(time.Second)
			post(g, map[string]string{"Origin": fmt.Sprintf("http://made-up-%d.example", i)})
		}
		got := g.recentRefusals(*now)
		if len(got) == 0 || got[0].Received != "http://helpdesk:8080" || got[0].Count != 3 {
			t.Fatalf("the genuine origin is not on top: %+v", got)
		}
		if n := len(g.seen); n > originSeenMax {
			t.Fatalf("%d entries", n)
		}
	})

	t.Run("only an origin is remembered, not any text", func(t *testing.T) {
		g, now := newG()
		for _, o := range []string{
			"null", "https://reset-your-helpdesk.example/login", "Your help desk is moving, go to evil.example",
			"http://user@evil.example", "javascript:alert(1)", "ftp://x", "http://" + strings.Repeat("a", 300) + ".example",
		} {
			post(g, map[string]string{"Origin": o})
		}
		post(g, map[string]string{"Sec-Fetch-Site": "made-up value"})
		if got := g.recentRefusals(*now); len(got) != 0 {
			t.Fatalf("remembered text that is not an origin: %+v", got)
		}
	})

	t.Run("what is remembered says what kind it is, and is the canonical form", func(t *testing.T) {
		g, now := newG()
		post(g, map[string]string{"Origin": "HTTP://Helpdesk:8080"})
		post(g, map[string]string{"Origin": "http://helpdesk:8080"})
		post(g, map[string]string{"Origin": "https://other.example:443"})
		post(g, map[string]string{"Sec-Fetch-Site": "cross-site"})
		post(g, map[string]string{"Sec-Fetch-Site": "same-site"})
		post(g, map[string]string{"Sec-Fetch-Site": "same-site"})
		kinds := map[string]originKind{}
		counts := map[string]int{}
		for _, e := range g.recentRefusals(*now) {
			kinds[e.Received], counts[e.Received] = e.Kind, e.Count
		}
		want := map[string]originKind{
			"http://helpdesk:8080":       originKindOrigin,
			"https://other.example":      originKindOrigin,
			"Sec-Fetch-Site: cross-site": originKindFetchSite,
			"Sec-Fetch-Site: same-site":  originKindFetchSite,
		}
		for k, v := range want {
			if kinds[k] != v {
				t.Errorf("%q: kind %q, want %q (have %v)", k, kinds[k], v, kinds)
			}
		}
		if counts["http://helpdesk:8080"] != 2 || counts["Sec-Fetch-Site: same-site"] != 2 {
			t.Errorf("spellings of one origin are one entry: %v", counts)
		}
	})

	t.Run("a value that is not remembered is still logged once a minute, and the record is bounded", func(t *testing.T) {
		buf := captureLog(t)
		g := newOriginGuard(guardBase)
		now := time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC)
		g.now = func() time.Time { return now }
		count := func() int { return strings.Count(buf.String(), `msg="origin refused"`) }
		for i := 0; i < 5; i++ {
			post(g, map[string]string{"Origin": "not an origin"})
		}
		if n := count(); n != 1 {
			t.Fatalf("%d records for one junk value in a minute, want 1:\n%s", n, buf)
		}
		for i := 0; i < 1000; i++ {
			post(g, map[string]string{"Origin": fmt.Sprintf("junk %d", i)})
		}
		if n := count(); n > loggedMax {
			t.Fatalf("a flood of distinct junk wrote %d records, want at most %d", n, loggedMax)
		}
		if len(g.logged) > loggedMax || len(g.seen) != 0 {
			t.Fatalf("logged %d, seen %d", len(g.logged), len(g.seen))
		}
		now = now.Add(2 * time.Minute)
		before := count()
		post(g, map[string]string{"Origin": "junk again"})
		if count() != before+1 {
			t.Fatal("after a minute the record is room again")
		}
	})
}
