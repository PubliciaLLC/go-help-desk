// Package maintenance is the answer a process gives while its stored secrets
// are sealed under another key and wait for `server rotate-secrets`. It reads
// nothing: no database, no session, no cookie. Every route answers the same
// way, and the page is fixed text, so an anonymous visitor learns only that the
// site is in maintenance.
package maintenance

import (
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"net/http"
	"strings"

	"github.com/publiciallc/go-help-desk/backend/internal/apierr"
)

//go:embed maintenance.html
var page []byte

// retryAfter is the Retry-After value on every answer, in seconds.
const retryAfter = "30"

// oauthBody is the RFC 6749 shape the OAuth routes use for an error.
const oauthBody = `{"error":"temporarily_unavailable","error_description":"Maintenance in progress."}`

// healthBody is what /health says in maintenance. It is not "ok", so a monitor
// reads "maintenance", not "down".
const healthBody = `{"status":"maintenance"}`

// Options are the choices that depend on the deployment.
type Options struct {
	// HSTS sends Strict-Transport-Security. It is set when BASE_URL is https,
	// the same rule the application uses.
	HSTS bool
}

// Handler returns the maintenance answer for every request.
func Handler(o Options) http.Handler {
	return &handler{
		hsts: o.HSTS,
		csp:  contentSecurityPolicy(page),
	}
}

type handler struct {
	hsts bool
	csp  string
}

func (h *handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	hd := w.Header()
	hd.Set("Cache-Control", "no-store")
	hd.Set("Retry-After", retryAfter)
	hd.Set("X-Content-Type-Options", "nosniff")
	hd.Set("Referrer-Policy", "no-referrer")
	hd.Set("X-Frame-Options", "DENY")
	hd.Set("Content-Security-Policy", h.csp)
	if h.hsts {
		hd.Set("Strict-Transport-Security", "max-age=31536000")
	}

	p := r.URL.Path
	switch {
	case p == "/health":
		writeJSON(w, healthBody)
	case strings.HasPrefix(p, "/api/") || p == "/mcp" || strings.HasPrefix(p, "/mcp/"):
		apierr.Write(w, http.StatusServiceUnavailable, "maintenance", "Maintenance in progress. Try again later.")
	case strings.HasPrefix(p, "/oauth/") || strings.HasPrefix(p, "/.well-known/"):
		writeJSON(w, oauthBody)
	default:
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write(page)
	}
}

// writeJSON answers 503 with one of the fixed JSON bodies above.
func writeJSON(w http.ResponseWriter, body string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusServiceUnavailable)
	_, _ = w.Write([]byte(body))
}

// contentSecurityPolicy pins the page's two inline blocks by hash. Nothing else
// may run: no remote script, no frame, no form, no image.
func contentSecurityPolicy(html []byte) string {
	style := inlineHash(string(html), "style")
	script := inlineHash(string(html), "script")
	return "default-src 'none'; style-src '" + style + "'; script-src '" + script + "'; " +
		"connect-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'"
}

// inlineHash is the CSP source of the text between <tag> and </tag>. A page
// without that block gets a hash of the empty string, which matches nothing
// the page contains, so a broken page fails closed.
func inlineHash(html, tag string) string {
	block := ""
	if open := strings.Index(html, "<"+tag+">"); open >= 0 {
		start := open + len("<"+tag+">")
		if end := strings.Index(html[start:], "</"+tag+">"); end >= 0 {
			block = html[start : start+end]
		}
	}
	sum := sha256.Sum256([]byte(block))
	return "sha256-" + base64.StdEncoding.EncodeToString(sum[:])
}
