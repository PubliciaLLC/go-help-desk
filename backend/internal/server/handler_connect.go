package server

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
	"golang.org/x/net/publicsuffix"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/connection"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	authmw "github.com/publiciallc/go-help-desk/backend/internal/middleware"
)

// The consent page's three routes (DESIGN "The consent page"). An app has
// sent a person's browser to /connect?request=<handle>; the page asks the help
// desk what the request is (request), and the person allows it (approve) or
// cancels it (deny).
//
// The handle names the request and travels in the JSON body, never in a path,
// because a path lands in the request log. The binding is a cookie only the
// browser that started the request holds (oauth_authorize.go sets it), so a link
// forwarded to somebody else is useless. Neither is ever logged.
//
// Request and deny answer 404 "unavailable" while connections are off or the
// redirect allow-list cannot be read, before anything else is looked at,
// whatever the caller holds; a key or an OAuth client is refused after that (it
// is not the person at the browser), and then each address's budget is taken.
// They are public routes whose answers depend on the row, which is why they
// check what they need in here and not in the router. Approve is behind the
// session-only chain of routes.go (role, machine, second factor, fresh proof),
// which answers first: a caller the chain refuses hears the chain's answer
// (401, 403 session_required, mfa_required, reauth_required), whatever the
// switch, and only a caller it lets through is told unavailable.

// connectHandleBody is the body of request and deny.
type connectHandleBody struct {
	Handle string `json:"handle"`
}

// connectRedirect is where the browser goes next, for approve and deny.
type connectRedirect struct {
	RedirectTo string `json:"redirect_to"`
}

// redirectBlock is the address the browser will be sent to, as the page shows
// it. Host, Kind and RegistrableDomain are derived from URI here, never stored
// beside it: what is said is where it goes.
type redirectBlock struct {
	Kind              string `json:"kind"`
	Host              string `json:"host"`
	RegistrableDomain string `json:"registrable_domain"`
	URI               string `json:"uri"`
}

type consentYou struct {
	DisplayName string    `json:"display_name"`
	Email       string    `json:"email"`
	Role        user.Role `json:"role"`
}

// consentDetails is the answer to a pending request, to a signed-in person.
type consentDetails struct {
	ClientName          string        `json:"client_name"`
	Redirect            redirectBlock `json:"redirect"`
	ScopesRequested     []string      `json:"scopes_requested"`
	DefaultScopes       []string      `json:"default_scopes"`
	FirstSeen           bool          `json:"first_seen"`
	ExistingConnections int           `json:"existing_connections"`
	ExpiresAt           time.Time     `json:"expires_at"`
	You                 consentYou    `json:"you"`
	SiteName            string        `json:"site_name"`
}

// consentError is the answer to an error request: the app's own error, kept for
// the person to carry back by clicking ReturnTo. It has no client_name, which is
// how the page tells the two answers apart.
type consentError struct {
	Error      string `json:"error"`
	ReturnTo   string `json:"return_to"`
	ReturnHost string `json:"return_host"`
}

// connectBinding is the value of the browser's binding cookie, and whether one
// was sent at all.
func (s *Server) connectBinding(r *http.Request) (string, bool) {
	name, _ := connectCookie(s.cfg.BaseURL)
	c, err := r.Cookie(name)
	if err != nil {
		return "", false
	}
	return c.Value, true
}

// expireConnectCookie ends the binding cookie once the person has answered: the
// same name, Path and attributes it was set with, Max-Age=0.
func (s *Server) expireConnectCookie(w http.ResponseWriter) {
	name, secure := connectCookie(s.cfg.BaseURL)
	http.SetCookie(w, &http.Cookie{
		Name: name, Value: "", Path: "/", MaxAge: -1,
		HttpOnly: true, Secure: secure, SameSite: http.SameSiteLaxMode,
	})
}

// connectOpen is what every consent route asks first: connections are on, the
// allow-list can be read, and the caller is not a machine credential. When it
// is not so it has written the answer.
func (s *Server) connectOpen(w http.ResponseWriter, r *http.Request) (connection.AllowList, bool) {
	ctx := r.Context()
	on, err := s.connectionsState(ctx)
	if err != nil {
		slog.ErrorContext(ctx, "reading whether MCP connections are on failed", "error", err)
		Error(w, http.StatusInternalServerError, "internal_error", "an internal error occurred")
		return connection.AllowList{}, false
	}
	if !on {
		connectUnavailable(w)
		return connection.AllowList{}, false
	}
	allow, err := s.redirectAllowList(ctx)
	if errors.Is(err, errAllowListUnusable) {
		connectUnavailable(w)
		return connection.AllowList{}, false
	}
	if err != nil {
		slog.ErrorContext(ctx, "reading the redirect allow-list failed", "error", err)
		Error(w, http.StatusInternalServerError, "internal_error", "an internal error occurred")
		return connection.AllowList{}, false
	}
	if a := authmw.GetActor(r); a != nil && a.Machine {
		Error(w, http.StatusForbidden, "session_required", authmw.SessionRequiredMessage)
		return connection.AllowList{}, false
	}
	return allow, true
}

// connectLimit is the per-address budget of the two public consent routes
// (request and deny), taken after connectOpen and before any row is read. Over
// it: 429 rate_limited with Retry-After. A counter that cannot be read refuses.
func (s *Server) connectLimit(w http.ResponseWriter, r *http.Request) bool {
	t, err := s.connectPageLimiter.Take(r.Context(), s.oauthLimitKey(r))
	if err != nil {
		handleError(w, fmt.Errorf("checking the consent page's rate limit: %w", err))
		return false
	}
	if !t.Allowed {
		tooManyAttempts(w, t.RetryAfter)
		return false
	}
	return true
}

func connectUnavailable(w http.ResponseWriter) {
	Error(w, http.StatusNotFound, "unavailable", "connecting apps is turned off, or cannot be used right now")
}

// readHandle decodes {"handle"} and reports whether to go on. An empty handle is
// the caller's mistake (400); any other one that names nothing is not found.
func readHandle(w http.ResponseWriter, r *http.Request) (string, bool) {
	var body connectHandleBody
	if !decodeJSON(w, r, &body) {
		return "", false
	}
	return checkHandle(w, body.Handle)
}

func checkHandle(w http.ResponseWriter, handle string) (string, bool) {
	if handle == "" {
		Error(w, http.StatusBadRequest, "bad_request", "handle is required")
		return "", false
	}
	return handle, true
}

func connectNotFound(w http.ResponseWriter) {
	Error(w, http.StatusNotFound, "request_not_found",
		"This request has expired, was replaced by a newer one, or was already used. Start again from the app.")
}

// connectError is the answer for an error the connection service returned. A
// request that is live but whose binding is not this browser's is "another
// browser" when no cookie came at all, and "replaced in this browser" when one
// did: a second authorize here replaced the cookie, and what the person has to
// do about it is different. Anything else is a fault, logged by handleError.
func connectError(w http.ResponseWriter, err error, cookieSent bool) {
	switch {
	case errors.Is(err, connection.ErrRequestNotFound):
		connectNotFound(w)
	case errors.Is(err, connection.ErrOtherBrowser) && cookieSent:
		Error(w, http.StatusForbidden, "request_replaced",
			"This request was replaced by a newer one in this browser. Start again from the app.")
	case errors.Is(err, connection.ErrOtherBrowser):
		Error(w, http.StatusForbidden, "request_other_browser",
			"Start the connection again from the app on this device.")
	case errors.Is(err, connection.ErrRoleChanged):
		Error(w, http.StatusBadRequest, "role_changed", "Your access changed while this page was open; review it again.")
	case errors.Is(err, connection.ErrTooManyConnections):
		Error(w, http.StatusBadRequest, "too_many_connections", "Disconnect an app on your Account page first.")
	case errors.Is(err, connection.ErrInvalidScope):
		Error(w, http.StatusBadRequest, "invalid_scope", "The access chosen is not what the app asked for.")
	case errors.Is(err, connection.ErrRedirectNotAllowed):
		Error(w, http.StatusForbidden, "redirect_not_allowed",
			"An administrator does not allow apps to return to the address this app asked for.")
	case errors.Is(err, connection.ErrSessionEnded):
		Error(w, http.StatusUnauthorized, "session_ended", "Your session has ended. Sign in again.")
	case errors.Is(err, connection.ErrUserNotEligible):
		Error(w, http.StatusForbidden, "forbidden", "This account cannot connect apps.")
	default:
		handleError(w, err)
	}
}

// ownHost is the help desk's own host and port, which a redirect may not name.
func (s *Server) ownHost() string {
	u, err := url.Parse(s.connections.Issuer())
	if err != nil {
		return ""
	}
	return u.Host
}

// redirectOf describes where a stored redirect URI sends the browser. It reads
// the URI again, as the Service does: a row that no longer parses is not shown.
func (s *Server) redirectOf(uri string) (redirectBlock, bool) {
	red, err := connection.ParseRedirect(uri, s.ownHost())
	if err != nil {
		return redirectBlock{}, false
	}
	u, err := url.Parse(uri)
	if err != nil {
		return redirectBlock{}, false
	}
	host := displayHost(u)
	b := redirectBlock{Kind: string(red.Kind), Host: host, URI: uri}
	if red.Kind == connection.RedirectWeb {
		b.RegistrableDomain = registrableDomain(strings.ToLower(u.Hostname()))
	}
	return b, true
}

// displayHost is the host as a browser's URL.hostname spells it: lower case, an
// IPv6 address in brackets.
func displayHost(u *url.URL) string {
	h := strings.ToLower(u.Hostname())
	if strings.Contains(h, ":") {
		return "[" + h + "]"
	}
	return h
}

// registrableDomain is the part of a host its owner registered, from the public
// suffix list WITH its private entries, so a tenant of a shared host
// (evil.github.io) is the tenant and not the service. An address, a host that is
// itself a suffix and a single label have none.
func registrableDomain(host string) string {
	d, err := publicsuffix.EffectiveTLDPlusOne(host)
	if err != nil {
		return ""
	}
	return d
}

// defaultScopes is what is ticked to begin with: what the app asked for for a
// requester, read only for staff and administrators, whose connection holds
// private data and reads untrusted text (DESIGN, "What the page shows"). The page
// decides this from the role itself; the field says the same.
func defaultScopes(role user.Role, requested []string) []string {
	if role == user.RoleUser {
		return requested
	}
	return []string{"tickets:read"}
}

// handleConnectRequest is POST /connect/request: what is this request?
//
//   - An error request (an app's error, stored to be carried back) answers
//     anyone who holds the binding: the link to click.
//   - A pending request answers a signed-in person only: the details the page
//     asks the question with. Without a session, 401.
func (s *Server) handleConnectRequest(w http.ResponseWriter, r *http.Request) {
	allow, ok := s.connectOpen(w, r)
	if !ok || !s.connectLimit(w, r) {
		return
	}
	handle, ok := readHandle(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	binding, sent := s.connectBinding(r)

	req, _, err := s.connections.Lookup(ctx, handle, binding, uuid.Nil)
	if err != nil {
		connectError(w, err, sent)
		return
	}
	to, ok := s.redirectOf(req.RedirectURI)
	if !ok {
		connectNotFound(w)
		return
	}

	if req.ErrorCode != nil {
		// The link is a click to the app's address: not one the allow-list
		// refuses now, whatever it admitted when the request was made.
		if red, err := connection.ParseRedirect(req.RedirectURI, s.ownHost()); err != nil || !allow.Admits(red) {
			connectError(w, connection.ErrRedirectNotAllowed, sent)
			return
		}
		p := url.Values{"error": {*req.ErrorCode}, "iss": {s.connections.Issuer()}}
		if req.State != nil {
			p.Set("state", *req.State)
		}
		JSON(w, http.StatusOK, consentError{
			Error:      *req.ErrorCode,
			ReturnTo:   connection.RedirectTo(req.RedirectURI, p),
			ReturnHost: to.Host,
		})
		return
	}

	a := authmw.GetActor(r)
	if a == nil {
		Error(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return
	}
	// A session that has not finished signing in (a second factor, a password
	// change) is refused as every session route refuses it.
	passed := false
	authmw.RequireMFA(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { passed = true })).ServeHTTP(w, r)
	if !passed {
		return
	}
	u, err := s.users.GetByID(ctx, a.UserID)
	if err != nil {
		handleError(w, err)
		return
	}
	req, view, err := s.connections.Lookup(ctx, handle, binding, a.UserID)
	if err != nil {
		connectError(w, err, sent)
		return
	}
	JSON(w, http.StatusOK, consentDetails{
		ClientName:          clientName(req.Client),
		Redirect:            to,
		ScopesRequested:     req.Scopes,
		DefaultScopes:       defaultScopes(u.Role, req.Scopes),
		FirstSeen:           view.FirstSeen,
		ExistingConnections: view.ExistingConnections,
		ExpiresAt:           req.ExpiresAt,
		You:                 consentYou{DisplayName: u.DisplayName, Email: u.Email, Role: u.Role},
		SiteName:            s.adminSvc.SiteName(ctx),
	})
}

// clientName is what an app called itself: empty when it gave no name. Nobody
// has checked it.
func clientName(c connection.Client) string {
	if c.Name == nil {
		return ""
	}
	return *c.Name
}

// handleConnectApprove is POST /connect/approve: the person's Allow. The router
// has already asked for a session that passed its second factor and proved
// itself in the last 15 minutes; the Service does the rest in one transaction.
func (s *Server) handleConnectApprove(w http.ResponseWriter, r *http.Request) {
	allow, ok := s.connectOpen(w, r)
	if !ok {
		return
	}
	var body struct {
		Handle          string   `json:"handle"`
		Scopes          []string `json:"scopes"`
		Role            string   `json:"role"`
		DisconnectOlder bool     `json:"disconnect_older"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	handle, ok := checkHandle(w, body.Handle)
	if !ok {
		return
	}
	role := user.Role(body.Role)
	switch role {
	case user.RoleAdmin, user.RoleStaff, user.RoleUser:
	default:
		Error(w, http.StatusBadRequest, "bad_request", "role must be one of: admin, staff, user")
		return
	}
	binding, sent := s.connectBinding(r)
	a := authmw.GetActor(r)

	to, err := s.connections.Approve(r.Context(), connection.ApproveInput{
		Handle: handle, Binding: binding, UserID: a.UserID, SessionID: a.SessionID, ShownRole: role,
		Scopes: body.Scopes, DisconnectOlder: body.DisconnectOlder, Allow: allow,
	})
	if err != nil {
		connectError(w, err, sent)
		return
	}
	s.expireConnectCookie(w)
	JSON(w, http.StatusOK, connectRedirect{RedirectTo: to})
}

// handleConnectDeny is POST /connect/deny: the person cancels. It needs no
// sign-in, only the browser's binding, and the app is told access_denied and
// nothing else. The redirect is the person's own action on a request whose
// address was matched exactly when it was stored.
func (s *Server) handleConnectDeny(w http.ResponseWriter, r *http.Request) {
	allow, ok := s.connectOpen(w, r)
	if !ok || !s.connectLimit(w, r) {
		return
	}
	handle, ok := readHandle(w, r)
	if !ok {
		return
	}
	binding, sent := s.connectBinding(r)
	to, err := s.connections.Deny(r.Context(), handle, binding, allow)
	if err != nil {
		connectError(w, err, sent)
		return
	}
	s.expireConnectCookie(w)
	JSON(w, http.StatusOK, connectRedirect{RedirectTo: to})
}
