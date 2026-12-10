package server

import (
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	chimw "github.com/go-chi/chi/v5/middleware"

	authmw "github.com/publiciallc/go-help-desk/backend/internal/middleware"
)

// authorizePath is the one OAuth route that answers no foreign origin: it is a
// browser navigation, not a fetch.
const authorizePath = "/oauth/authorize"

// OAuthHandler is the router for the MCP connection endpoints that live at the
// root: /.well-known/* and /oauth/*. NewRootMux mounts it.
//
// Its outer stack is the one every root handler gets: the client address
// (authmw.ClientAddress: the connecting address, or the visitor behind a proxy
// listed in TRUSTED_PROXIES; oauthLimitKey reads it), security headers, request
// id, panic guard, request logger. Then CORS on every route but authorize.
//
// It has no originGuard and reads no session: these endpoints are called from
// any origin by design and none of them is cookie-authenticated, so a foreign
// Origin cannot borrow anything.
//
// Routes are answered in the OAuth error shape (oauthError). Every route that
// exists only while connections are effective checks that itself, so an
// unavailable feature and a path that does not exist look the same.
func (s *Server) OAuthHandler() http.Handler {
	r := chi.NewRouter()
	// Outermost, as on /api and /mcp: the address is decided once, before
	// anything that keys on it (oauthLimitKey reads it through authmw.ClientAddr).
	r.Use(authmw.ClientAddress(s.cfg.TrustedProxies))
	r.Use(securityHeaders(s.cfg.BaseURL))
	r.Use(chimw.RequestID)
	r.Use(jsonRecoverer)
	r.Use(oauthRequestLogger)
	r.Use(oauthCORS)

	r.NotFound(oauthNotFound)
	r.MethodNotAllowed(s.oauthMethodNotAllowed)

	// Discovery (oauth_metadata.go).
	r.Get("/.well-known/oauth-protected-resource", s.handleProtectedResource(""))
	r.Get("/.well-known/oauth-protected-resource/mcp", s.handleProtectedResource("/mcp"))
	r.Get("/.well-known/oauth-protected-resource/mcp/", s.handleProtectedResource("/mcp/"))
	r.Get("/.well-known/oauth-protected-resource/mcp/sse", s.handleProtectedResource("/mcp/sse"))
	r.Get("/.well-known/oauth-authorization-server", s.handleAuthorizationServer)

	// Registration (oauth_register.go).
	r.Post("/oauth/register", s.handleOAuthRegister)

	// The flow (oauth_authorize.go, oauth_token.go, oauth_revoke.go).
	r.Get(authorizePath, s.handleConnectionAuthorize)
	r.Post("/oauth/token", s.handleConnectionToken)
	r.Post("/oauth/revoke", s.handleConnectionRevoke)
	return r
}

// oauthRequestLogger is requestLogger without its cookie fields. requestLogger
// writes the Set-Cookie header into a debug line to help diagnose sessions; on
// this router that header carries the consent binding, a secret of the browser
// that started the request, and the log must never hold one. The path is
// logged and never the query, which holds the app's state and challenge.
func oauthRequestLogger(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		start := time.Now()
		next.ServeHTTP(rec, r)
		slog.Info("request",
			"method", r.Method,
			"path", r.URL.Path,
			"status", rec.status,
			"ms", time.Since(start).Milliseconds(),
		)
	})
}

// oauthNotFound is the answer for a path that does not exist and for one that
// exists while connections are off. They must be the same bytes.
func oauthNotFound(w http.ResponseWriter, _ *http.Request) {
	oauthError(w, http.StatusNotFound, "not_found", "")
}

// oauthMethodNotAllowed is 405 for a known path with the wrong method, but only
// while connections are effective: while off, every method is 404.
func (s *Server) oauthMethodNotAllowed(w http.ResponseWriter, r *http.Request) {
	on, err := s.connectionsState(r.Context())
	if err != nil {
		oauthConnectionsFault(r.Context(), w, err)
		return
	}
	if !on {
		oauthNotFound(w, r)
		return
	}
	switch {
	case r.URL.Path == "/oauth/register", r.URL.Path == "/oauth/token", r.URL.Path == "/oauth/revoke":
		w.Header().Set("Allow", "POST")
	default:
		w.Header().Set("Allow", "GET")
	}
	oauthError(w, http.StatusMethodNotAllowed, "invalid_request", "method not allowed")
}

// oauthCORS lets browser-based clients (MCP Inspector) call discovery,
// registration, token and revocation from their own origin. Any origin, never
// with credentials: none of these endpoints reads a cookie. Authorize is left
// out, and so is anything outside this router.
func oauthCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.TrimSuffix(r.URL.Path, "/") == authorizePath {
			next.ServeHTTP(w, r)
			return
		}
		h := w.Header()
		h.Set("Access-Control-Allow-Origin", "*")
		// Without this a browser client cannot read the wait on a 429 or the
		// challenge on a 401.
		h.Set("Access-Control-Expose-Headers", "Retry-After, WWW-Authenticate")
		if r.Method == http.MethodOptions {
			h.Set("Access-Control-Allow-Methods", "GET, POST")
			h.Set("Access-Control-Allow-Headers", "Content-Type, Authorization, MCP-Protocol-Version")
			h.Set("Access-Control-Max-Age", "600")
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}
