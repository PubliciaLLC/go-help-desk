package server

import (
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strings"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/connection"
)

// connectCookie is the binding cookie's name and whether it is Secure. On https
// it carries the __Host- prefix, which browsers honour only for a Secure cookie
// with Path=/ and no Domain; on loopback http (development) the prefix cannot
// be had, so it is a plain name. The consent routes read it by the same name.
func connectCookie(baseURL string) (name string, secure bool) {
	if strings.HasPrefix(strings.ToLower(baseURL), "https://") {
		return "__Host-ghd_connect", true
	}
	return "ghd_connect", false
}

// connectPage is where the browser goes when the help desk shows the person an
// error of its own: /connect?error=<code>, code from connection.Page*.
func connectPage(code string) string { return "/connect?error=" + url.QueryEscape(code) }

// handleConnectionAuthorize is GET /oauth/authorize, a browser navigation.
//
// Every answer is a 302 to the help desk's own consent page, and none goes to
// the app: a page-level problem to /connect?error=<code>, a stored request
// (pending, or an error request holding the app's error) to
// /connect?request=<handle> with the binding cookie set. The Location is
// relative, so it never depends on the Host the browser used.
//
// Order: unavailable (the feature is off, or the allow-list cannot be read:
// fail closed, and before anything is counted) -> the address's budget -> the
// Service, which validates in RFC 6749 4.1.2.1 order and stores the request. No
// session is read.
func (s *Server) handleConnectionAuthorize(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("Pragma", "no-cache")

	on, err := s.connectionsState(ctx)
	if err != nil {
		// A fault is the server's: JSON, no redirect, no cookie.
		oauthConnectionsFault(ctx, w, err)
		return
	}
	if !on {
		http.Redirect(w, r, connectPage(connection.PageUnavailable), http.StatusFound)
		return
	}
	allow, err := s.redirectAllowList(ctx)
	if errors.Is(err, errAllowListUnusable) {
		http.Redirect(w, r, connectPage(connection.PageUnavailable), http.StatusFound)
		return
	}
	if err != nil {
		oauthConnectionsFault(ctx, w, err)
		return
	}

	key := s.oauthLimitKey(r)
	taken, err := s.oauthAuthorizeLimiter.Take(ctx, key)
	if err != nil {
		// A fault refuses: this endpoint stores rows. Logged here, at the
		// boundary; the browser is told nothing of the cause.
		slog.ErrorContext(ctx, "oauth rate limit could not be checked; refusing", "error", err)
		oauthError(w, http.StatusInternalServerError, "server_error", "")
		return
	}
	if !taken.Allowed {
		http.Redirect(w, r, connectPage(connection.PageRateLimited), http.StatusFound)
		return
	}

	q, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		http.Redirect(w, r, connectPage(connection.PageInvalidRequest), http.StatusFound)
		return
	}
	in := connection.AuthorizeInput{
		ClientID:            q.Get("client_id"),
		RedirectURI:         q.Get("redirect_uri"),
		ResponseType:        q.Get("response_type"),
		CodeChallenge:       q.Get("code_challenge"),
		CodeChallengeMethod: q.Get("code_challenge_method"),
		State:               q.Get("state"),
		Scope:               q.Get("scope"),
		Resource:            q.Get("resource"),
		OriginKey:           key,
		Allow:               allow,
	}
	_, in.HasRequestObject = q["request"]
	if _, uri := q["request_uri"]; uri {
		in.HasRequestObject = true
	}
	for _, v := range q {
		if len(v) > 1 {
			in.Repeated = true
		}
	}

	res, err := s.connections.Authorize(ctx, in)
	if err != nil {
		slog.ErrorContext(ctx, "authorizing a connection failed", "error", err)
		oauthError(w, http.StatusInternalServerError, "server_error", "")
		return
	}
	switch res.Kind {
	case connection.ResultPage:
		http.Redirect(w, r, connectPage(res.PageError), http.StatusFound)
	case connection.ResultErrorRequest, connection.ResultPending:
		name, secure := connectCookie(s.cfg.BaseURL)
		http.SetCookie(w, &http.Cookie{
			Name: name, Value: res.Binding, Path: "/", MaxAge: int(connection.RequestTTL.Seconds()),
			HttpOnly: true, Secure: secure, SameSite: http.SameSiteLaxMode,
		})
		http.Redirect(w, r, "/connect?request="+url.QueryEscape(res.Handle), http.StatusFound)
	default:
		slog.ErrorContext(ctx, "authorize returned no result", "kind", int(res.Kind))
		oauthError(w, http.StatusInternalServerError, "server_error", "")
	}
}
