package maintenance

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"go/parser"
	"go/token"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// serve sends one request to a maintenance handler and returns the answer.
func serve(t *testing.T, opts Options, method, target string, hdr map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, target, nil)
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	Handler(opts).ServeHTTP(rec, req)
	return rec
}

// checkHeaders asserts the headers every maintenance answer carries.
func checkHeaders(t *testing.T, rec *httptest.ResponseRecorder, hsts bool) {
	t.Helper()
	h := rec.Header()
	require.Equal(t, "no-store", h.Get("Cache-Control"))
	require.Equal(t, "30", h.Get("Retry-After"))
	require.Equal(t, "nosniff", h.Get("X-Content-Type-Options"))
	require.Equal(t, "no-referrer", h.Get("Referrer-Policy"))
	require.Equal(t, "DENY", h.Get("X-Frame-Options"))
	require.NotEmpty(t, h.Get("Content-Security-Policy"))
	require.Empty(t, h.Values("Set-Cookie"), "no cookie is set")
	if hsts {
		require.Equal(t, "max-age=31536000", h.Get("Strict-Transport-Security"))
	} else {
		require.Empty(t, h.Get("Strict-Transport-Security"))
	}
}

func TestMaintenance_HTMLForEveryOtherPath(t *testing.T) {
	cases := []struct{ method, path string }{
		{http.MethodGet, "/"},
		{http.MethodGet, "/login"},
		{http.MethodGet, "/setup"},
		{http.MethodGet, "/assets/x.js"},
		{http.MethodGet, "/tickets/1"},
		{http.MethodPost, "/"},
		{http.MethodPost, "/login"},
		{http.MethodGet, "/apiary"},
		{http.MethodGet, "/api"},
	}
	for _, tc := range cases {
		t.Run(tc.method+" "+tc.path, func(t *testing.T) {
			rec := serve(t, Options{}, tc.method, tc.path, nil)
			require.Equal(t, http.StatusServiceUnavailable, rec.Code)
			require.Equal(t, "text/html; charset=utf-8", rec.Header().Get("Content-Type"))
			require.Contains(t, rec.Body.String(), "<h1>Maintenance in progress</h1>")
			checkHeaders(t, rec, false)
		})
	}
}

func TestMaintenance_JSONForAPIAndMCP(t *testing.T) {
	cases := []struct{ method, path string }{
		{http.MethodPost, "/api/v1/auth/local/login"},
		{http.MethodPost, "/api/v1/setup"},
		{http.MethodGet, "/api/v1/guest/tickets"},
		{http.MethodGet, "/api/v1/site"},
		{http.MethodPost, "/mcp"},
		{http.MethodGet, "/mcp/sse"},
	}
	for _, tc := range cases {
		t.Run(tc.method+" "+tc.path, func(t *testing.T) {
			rec := serve(t, Options{}, tc.method, tc.path, nil)
			require.Equal(t, http.StatusServiceUnavailable, rec.Code)
			require.Equal(t, "application/json", rec.Header().Get("Content-Type"))
			var body struct {
				Error struct {
					Code    string `json:"code"`
					Message string `json:"message"`
				} `json:"error"`
			}
			require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
			require.Equal(t, "maintenance", body.Error.Code)
			require.Equal(t, "Maintenance in progress. Try again later.", body.Error.Message)
			checkHeaders(t, rec, false)
		})
	}
}

func TestMaintenance_OAuthShape(t *testing.T) {
	for _, path := range []string{"/oauth/token", "/oauth/register", "/.well-known/oauth-authorization-server"} {
		t.Run(path, func(t *testing.T) {
			rec := serve(t, Options{}, http.MethodPost, path, nil)
			require.Equal(t, http.StatusServiceUnavailable, rec.Code)
			require.Equal(t, "application/json", rec.Header().Get("Content-Type"))
			require.JSONEq(t, `{"error":"temporarily_unavailable","error_description":"Maintenance in progress."}`, rec.Body.String())
			require.Equal(t, "no-store", rec.Header().Get("Cache-Control"))
			checkHeaders(t, rec, false)
		})
	}
}

func TestMaintenance_HealthSaysMaintenance(t *testing.T) {
	rec := serve(t, Options{}, http.MethodGet, "/health", nil)
	require.Equal(t, http.StatusServiceUnavailable, rec.Code)
	require.JSONEq(t, `{"status":"maintenance"}`, rec.Body.String())
	require.Equal(t, "application/json", rec.Header().Get("Content-Type"))
	checkHeaders(t, rec, false)
}

func TestMaintenance_HeadersOnEveryAnswer(t *testing.T) {
	cases := []string{"/", "/api/v1/site", "/health", "/oauth/token"}
	for _, p := range cases {
		t.Run(p, func(t *testing.T) {
			checkHeaders(t, serve(t, Options{}, http.MethodGet, p, nil), false)
		})
	}
}

func TestMaintenance_HSTSOnlyWhenSecure(t *testing.T) {
	checkHeaders(t, serve(t, Options{HSTS: true}, http.MethodGet, "/", nil), true)
	checkHeaders(t, serve(t, Options{HSTS: true}, http.MethodGet, "/health", nil), true)
	checkHeaders(t, serve(t, Options{HSTS: false}, http.MethodGet, "/", nil), false)
}

// TestMaintenance_CSPHashesMatchThePage: the page's two inline blocks are the
// only script and style it may run, pinned by hash in the header.
func TestMaintenance_CSPHashesMatchThePage(t *testing.T) {
	rec := serve(t, Options{}, http.MethodGet, "/", nil)
	csp := rec.Header().Get("Content-Security-Policy")
	page := rec.Body.String()

	style := inlineBlock(t, page, "style")
	script := inlineBlock(t, page, "script")
	require.Contains(t, csp, "style-src 'sha256-"+hashOf(style)+"'")
	require.Contains(t, csp, "script-src 'sha256-"+hashOf(script)+"'")

	for _, want := range []string{"default-src 'none'", "connect-src 'self'", "base-uri 'none'",
		"form-action 'none'", "frame-ancestors 'none'"} {
		require.Contains(t, csp, want)
	}
	require.NotContains(t, csp, "unsafe-inline")
	require.NotContains(t, csp, "unsafe-eval")
}

// TestMaintenance_PageIsAccessible: the page has the language, the title, the
// heading, and a link that works without script.
func TestMaintenance_PageIsAccessible(t *testing.T) {
	page := serve(t, Options{}, http.MethodGet, "/", nil).Body.String()
	require.Contains(t, page, `<html lang="en">`)
	require.Contains(t, page, "<title>Maintenance in progress</title>")
	require.Contains(t, page, "<main>")
	require.Contains(t, page, "<h1>Maintenance in progress</h1>")
	require.Contains(t, page, `<a href="/">Check again</a>`)
	require.Contains(t, page, `aria-live="polite"`)
	require.Contains(t, page, "prefers-color-scheme: dark")
	require.NotContains(t, page, "<img")
}

// TestMaintenance_NoCookieSetOrRead: the answer sets no cookie, and a request
// carrying the app's session cookie gets the same answer as one without it.
func TestMaintenance_NoCookieSetOrRead(t *testing.T) {
	plain := serve(t, Options{}, http.MethodGet, "/", nil)
	withCookie := serve(t, Options{}, http.MethodGet, "/", map[string]string{
		"Cookie": "ghd_session=abc; ghd_csrf=def",
	})
	require.Equal(t, plain.Code, withCookie.Code)
	require.Equal(t, plain.Body.String(), withCookie.Body.String())
	require.Empty(t, withCookie.Header().Values("Set-Cookie"))
}

// keyIDPattern matches a key id: 16 lowercase hex characters, as atrest names them.
var keyIDPattern = regexp.MustCompile(`[0-9a-f]{16}`)

// TestMaintenance_PageLeaksNothing: the page is the same for every verdict and
// shows no key id, no reason, no command, no version and no config name.
func TestMaintenance_PageLeaksNothing(t *testing.T) {
	for _, path := range []string{"/", "/health", "/api/v1/site"} {
		body := serve(t, Options{}, http.MethodGet, path, nil).Body.String()
		require.False(t, keyIDPattern.MatchString(body), "%s: a key id-like value", path)
		for _, banned := range []string{"SESSION_SECRET", "rotate-secrets", "adopt-secrets-key",
			"secret", "version", "go-help-desk", "DATABASE", "stored"} {
			require.NotContains(t, strings.ToLower(body), strings.ToLower(banned), "%s: %q", path, banned)
		}
	}
}

// TestMaintenance_NothingReadsTheDatabase: the package imports no database,
// generated-query, server or SQL package, so the page cannot depend on the
// database.
func TestMaintenance_NothingReadsTheDatabase(t *testing.T) {
	fset := token.NewFileSet()
	for _, f := range []string{"maintenance.go", "maintenance_test.go"} {
		file, err := parser.ParseFile(fset, f, nil, parser.ImportsOnly)
		require.NoError(t, err)
		for _, imp := range file.Imports {
			path := strings.Trim(imp.Path.Value, `"`)
			require.NotContains(t, path, "/internal/database", "%s imports %s", f, path)
			require.NotContains(t, path, "/internal/dbgen", "%s imports %s", f, path)
			require.NotContains(t, path, "/internal/server", "%s imports %s", f, path)
			require.NotContains(t, path, "sql", "%s imports %s", f, path)
		}
	}
}

// TestMaintenance_StatusIsAlways503: no method and no path is answered 200.
func TestMaintenance_StatusIsAlways503(t *testing.T) {
	for _, m := range []string{http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodDelete} {
		for _, p := range []string{"/", "/health", "/api/v1/me", "/oauth/token", "/mcp"} {
			rec := serve(t, Options{}, m, p, nil)
			require.Equal(t, http.StatusServiceUnavailable, rec.Code, m+" "+p)
		}
	}
}

// inlineBlock returns the text between the first <tag> and </tag>, exactly as
// the browser hashes it.
func inlineBlock(t *testing.T, page, tag string) string {
	t.Helper()
	open := strings.Index(page, "<"+tag+">")
	require.GreaterOrEqual(t, open, 0, "page has no <%s>", tag)
	start := open + len("<"+tag+">")
	end := strings.Index(page[start:], "</"+tag+">")
	require.GreaterOrEqual(t, end, 0, "page has no </%s>", tag)
	return page[start : start+end]
}

func hashOf(s string) string {
	sum := sha256.Sum256([]byte(s))
	return base64.StdEncoding.EncodeToString(sum[:])
}

// allowedHeaders is every response header a maintenance answer may carry. Any
// other header, an X-* extra, a Set-Cookie, or a header that echoes the request,
// fails TestMaintenance_HeaderAllowlist.
var allowedHeaders = map[string]bool{
	"Cache-Control":             true,
	"Retry-After":               true,
	"X-Content-Type-Options":    true,
	"Referrer-Policy":           true,
	"X-Frame-Options":           true,
	"Content-Security-Policy":   true,
	"Strict-Transport-Security": true,
	"Content-Type":              true,
	"Content-Length":            true,
	"Date":                      true,
	"Transfer-Encoding":         true,
}

// TestMaintenance_HeaderAllowlist: every route, every method, with and without
// HSTS, sends only the allowed headers. The allowlist is the design's; a new
// header, such as one carrying a key id, is a failure here.
func TestMaintenance_HeaderAllowlist(t *testing.T) {
	paths := []string{"/", "/health", "/api/v1/site", "/mcp", "/oauth/token", "/.well-known/x", "/anything"}
	for _, hsts := range []bool{false, true} {
		for _, p := range paths {
			for _, m := range []string{http.MethodGet, http.MethodPost} {
				rec := serve(t, Options{HSTS: hsts}, m, p, map[string]string{"Cookie": "ghd_session=s3cr3t"})
				for name := range rec.Header() {
					require.True(t, allowedHeaders[name], "%s %s: unexpected header %s", m, p, name)
				}
				require.Empty(t, rec.Header().Values("Set-Cookie"))
			}
		}
	}
}

// TestMaintenance_RequestCookieNotEchoed: the request's cookie values appear in
// no response header or body.
func TestMaintenance_RequestCookieNotEchoed(t *testing.T) {
	const secret = "ghd_session=unique-cookie-value-7f3a"
	for _, p := range []string{"/", "/health", "/api/v1/site", "/oauth/token"} {
		rec := serve(t, Options{}, http.MethodGet, p, map[string]string{"Cookie": secret})
		for _, vs := range rec.Header() {
			for _, v := range vs {
				require.NotContains(t, v, "unique-cookie-value")
			}
		}
		require.NotContains(t, rec.Body.String(), "unique-cookie-value")
	}
}
