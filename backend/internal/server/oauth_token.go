package server

import (
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"net/url"
	"strings"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/connection"
)

// maxTokenBody is the most a token or revocation request may weigh (DESIGN: 64 KiB).
const maxTokenBody = 64 << 10

// invalidGrantDesc is the one description of every refused grant. A wrong code,
// a spent one, a replayed one and a refresh token in its grace all get these
// exact bytes: the answer is no oracle.
const invalidGrantDesc = "the authorization grant is invalid, expired or already used"

// readOAuthForm reads a form-encoded body: application/x-www-form-urlencoded
// only, at most 64 KiB, no repeated parameter. Parameters in the query string
// are not read. When it cannot, it has written the 400 invalid_request.
func readOAuthForm(w http.ResponseWriter, r *http.Request) (url.Values, bool) {
	if mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mt != "application/x-www-form-urlencoded" {
		oauthError(w, http.StatusBadRequest, "invalid_request", "send the request as application/x-www-form-urlencoded")
		return nil, false
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxTokenBody))
	if err != nil {
		oauthError(w, http.StatusBadRequest, "invalid_request", "the request is too large or could not be read")
		return nil, false
	}
	f, err := url.ParseQuery(string(raw))
	if err != nil {
		oauthError(w, http.StatusBadRequest, "invalid_request", "the request is not a valid form")
		return nil, false
	}
	for _, v := range f {
		if len(v) > 1 {
			oauthError(w, http.StatusBadRequest, "invalid_request", "a parameter was repeated")
			return nil, false
		}
	}
	return f, true
}

// oauthClientID is the client_id of a token or revocation request: the body's,
// else the username of HTTP Basic. A Basic password and a client_secret are
// never read: every client is public.
//
// basic says an Authorization: Basic header was presented at all, which is what
// RFC 6749 section 5.2 ties the challenge on invalid_client to. conflict says
// the body and the header name different clients: a client authenticates one
// way (section 2.3), so that request is ambiguous and the token endpoint
// refuses it rather than let one of the two win.
func oauthClientID(r *http.Request, f url.Values) (id string, basic, conflict bool) {
	body := f.Get("client_id")
	user, _, ok := r.BasicAuth()
	switch {
	case body != "":
		return body, ok, ok && user != body
	case ok:
		return user, true, false
	}
	return "", false, false
}

// handleConnectionToken is POST /oauth/token for the authorization_code and
// refresh_token grants, public clients only.
//
// Order: unavailable (a plain 404) -> the address's budget, before anything is
// spent -> the form -> the grant type -> the app (invalid_client, before a code
// is touched) -> the Service, which checks resource first. Every outcome that is
// not an issue is the one invalid_grant.
func (s *Server) handleConnectionToken(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	on, cerr := s.connectionsState(ctx)
	if cerr != nil {
		oauthConnectionsFault(ctx, w, cerr)
		return
	}
	if !on {
		oauthNotFound(w, r)
		return
	}
	if !oauthAllow(ctx, w, s.oauthTokenLimiter, s.oauthLimitKey(r)) {
		return
	}
	f, ok := readOAuthForm(w, r)
	if !ok {
		return
	}

	grant := f.Get("grant_type")
	switch grant {
	case "authorization_code", "refresh_token":
	case "":
		oauthError(w, http.StatusBadRequest, "invalid_request", "grant_type is required")
		return
	default:
		oauthError(w, http.StatusBadRequest, "unsupported_grant_type",
			"only authorization_code and refresh_token are supported here")
		return
	}

	clientID, basic, conflict := oauthClientID(r, f)
	if conflict {
		oauthError(w, http.StatusBadRequest, "invalid_request", "the client_id and the Basic username name different clients")
		return
	}
	if _, err := s.connections.Client(ctx, clientID); err != nil {
		if errors.Is(err, connection.ErrUnknownClient) {
			if basic {
				w.Header().Set("WWW-Authenticate", `Basic realm="oauth"`)
			}
			oauthError(w, http.StatusUnauthorized, "invalid_client", "unknown client")
			return
		}
		slog.ErrorContext(ctx, "finding an OAuth client failed", "error", err)
		oauthError(w, http.StatusInternalServerError, "server_error", "")
		return
	}

	var (
		pair connection.TokenPair
		out  connection.Outcome
		err  error
	)
	if grant == "authorization_code" {
		if f.Get("code") == "" || f.Get("code_verifier") == "" {
			oauthError(w, http.StatusBadRequest, "invalid_request", "code and code_verifier are required")
			return
		}
		pair, out, err = s.connections.Exchange(ctx, connection.ExchangeInput{
			Code: f.Get("code"), ClientID: clientID, CodeVerifier: f.Get("code_verifier"),
			RedirectURI: f.Get("redirect_uri"), Resource: f.Get("resource"),
		})
	} else {
		if f.Get("refresh_token") == "" {
			oauthError(w, http.StatusBadRequest, "invalid_request", "refresh_token is required")
			return
		}
		pair, out, err = s.connections.Refresh(ctx, connection.RefreshInput{
			RefreshToken: f.Get("refresh_token"), ClientID: clientID,
			Resource: f.Get("resource"), Scope: f.Get("scope"),
		})
	}
	switch {
	case errors.Is(err, connection.ErrInvalidTarget):
		oauthError(w, http.StatusBadRequest, "invalid_target", "resource must be this help desk's MCP address")
		return
	case errors.Is(err, connection.ErrInvalidScope):
		oauthError(w, http.StatusBadRequest, "invalid_scope", "the scope is not one this connection holds")
		return
	case errors.Is(err, connection.ErrUnknownClient):
		oauthError(w, http.StatusUnauthorized, "invalid_client", "unknown client")
		return
	case err != nil:
		slog.ErrorContext(ctx, "OAuth token request failed", "grant_type", grant, "error", err)
		oauthError(w, http.StatusInternalServerError, "server_error", "")
		return
	}

	switch out {
	case connection.Issued:
		oauthJSON(w, http.StatusOK, map[string]any{
			"access_token":  pair.Access,
			"token_type":    "Bearer",
			"expires_in":    pair.ExpiresIn,
			"refresh_token": pair.Refresh,
			"scope":         strings.Join(pair.Scopes, " "),
		})
	case connection.Refused, connection.Replayed, connection.InGrace:
		oauthError(w, http.StatusBadRequest, "invalid_grant", invalidGrantDesc)
	default:
		slog.ErrorContext(ctx, "OAuth token request had no outcome", "grant_type", grant)
		oauthError(w, http.StatusInternalServerError, "server_error", "")
	}
}
