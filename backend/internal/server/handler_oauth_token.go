package server

import (
	"crypto/subtle"
	"errors"
	"fmt"
	"log/slog"
	"mime"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
)

// maxTokenForm bounds a form-encoded token request. The JSON branch has the
// 1 MiB cap every JSON body has; a client-credentials request is four short
// fields, so a form has no business being larger than this.
const maxTokenForm = 64 << 10

// tokenRequest is what a client-credentials request says, from whichever
// encoding it came in and wherever the client put its credentials.
//
// The JSON tags are the declared fields of the JSON body: decodeJSON refuses
// any other.
type tokenRequest struct {
	GrantType    string `json:"grant_type"`
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret"`
	// Scope is the space-separated subset of the client's scopes the token is
	// to carry; empty asks for all of them.
	Scope string `json:"scope"`

	// basic is true when the credentials came in an Authorization: Basic
	// header (form requests only), which is what a failure must challenge for.
	basic bool
}

// POST /api/v1/auth/oauth/token
//
// The client-credentials grant and nothing else: user-consented tokens are
// issued by their own endpoint, so there is no grant_type switch here. A
// standard library sends a form and authenticates with HTTP Basic; what 1.2
// documented, a JSON body with the credentials in it, still works, and on that
// branch an Authorization header is not ours to read (see readTokenRequest).
func (s *Server) handleOAuthToken(w http.ResponseWriter, r *http.Request) {
	// A token is a credential: no intermediary keeps one.
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")

	req, ok := readTokenRequest(w, r)
	if !ok {
		return
	}
	if req.GrantType != "client_credentials" {
		Error(w, http.StatusBadRequest, "unsupported_grant_type", "only client_credentials is supported")
		return
	}
	s.grantClientCredentials(w, r, req)
}

// readTokenRequest decodes the request by its media type, branching BEFORE any
// decoding: a form is not JSON, and the JSON decoder answers a form with 415.
// When it returns false it has answered.
//
// HTTP Basic is the client's authentication on the form branch and nowhere
// else. A JSON body is the 1.2 shape, whose credentials are in the body; a
// reverse proxy that guards the site with Basic (nginx auth_basic) puts its own
// Authorization header on every request, and a client that cannot know of it
// must not be broken by it, so the JSON branch never reads the header.
func readTokenRequest(w http.ResponseWriter, r *http.Request) (tokenRequest, bool) {
	var req tokenRequest
	mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	switch {
	case err == nil && mt == "application/x-www-form-urlencoded":
		r.Body = http.MaxBytesReader(w, r.Body, maxTokenForm)
		if err := r.ParseForm(); err != nil {
			if isTooLarge(err) {
				Error(w, http.StatusRequestEntityTooLarge, "request_too_large", "the request body is larger than 64 KiB")
				return req, false
			}
			Error(w, http.StatusBadRequest, "invalid_request", "the form could not be read")
			return req, false
		}
		// The body only: a secret in the query string would be logged by every
		// proxy on the way, and is not what the form means.
		form := r.PostForm
		for _, name := range []string{"grant_type", "client_id", "client_secret", "scope"} {
			if len(form[name]) > 1 {
				Error(w, http.StatusBadRequest, "invalid_request", name+" must not be sent more than once")
				return req, false
			}
		}
		req = tokenRequest{
			GrantType:    form.Get("grant_type"),
			ClientID:     form.Get("client_id"),
			ClientSecret: form.Get("client_secret"),
			Scope:        form.Get("scope"),
		}
		return req, readBasic(w, r, &req)
	case err == nil && mt == "application/json":
		return req, decodeJSON(w, r, &req)
	}
	Error(w, http.StatusUnsupportedMediaType, "unsupported_media_type",
		"send the request as application/x-www-form-urlencoded or application/json")
	return req, false
}

// readBasic takes the client's credentials from an Authorization: Basic header
// on a form request, each half form-decoded (RFC 6749 section 2.3.1). No Basic
// header leaves req alone. When it returns false it has answered.
//
// Credentials in the header and the body are two ways of authenticating, which
// RFC 6749 forbids, so a client_secret in the body is a 400. A client_id in the
// body is not a credential: one that matches the header's is redundant and
// accepted (some clients send it), one that differs is a request that names two
// clients and is refused.
func readBasic(w http.ResponseWriter, r *http.Request, req *tokenRequest) bool {
	scheme, _, _ := strings.Cut(r.Header.Get("Authorization"), " ")
	if !strings.EqualFold(scheme, "Basic") {
		return true
	}
	id, secret, ok := r.BasicAuth()
	var errID, errSecret error
	if ok {
		id, errID = url.QueryUnescape(id)
		secret, errSecret = url.QueryUnescape(secret)
	}
	if !ok || errID != nil || errSecret != nil {
		challengeBasic(w)
		Error(w, http.StatusUnauthorized, "invalid_client", "invalid client credentials")
		return false
	}
	if req.ClientSecret != "" {
		Error(w, http.StatusBadRequest, "invalid_request", "send the client credentials once, in the Authorization header or in the body")
		return false
	}
	if req.ClientID != "" && req.ClientID != id {
		Error(w, http.StatusBadRequest, "invalid_request", "the client_id in the body is not the client in the Authorization header")
		return false
	}
	req.ClientID, req.ClientSecret, req.basic = id, secret, true
	return true
}

func challengeBasic(w http.ResponseWriter) {
	w.Header().Set("WWW-Authenticate", `Basic realm="go-help-desk"`)
}

// grantClientCredentials checks the client and issues its token.
func (s *Server) grantClientCredentials(w http.ResponseWriter, r *http.Request, req tokenRequest) {
	refuse := func(status int, code, msg string) {
		if req.basic && status == http.StatusUnauthorized {
			challengeBasic(w)
		}
		Error(w, status, code, msg)
	}

	// Hashed before the lookup, so an unknown client and a wrong secret cost
	// the same and say the same.
	presented := auth.HashToken(req.ClientSecret)
	client, u, err := s.oauthClientStore.GetWithUser(r.Context(), req.ClientID)
	if errors.Is(err, auth.ErrNotFound) {
		refuse(http.StatusUnauthorized, "invalid_client", "invalid client credentials")
		return
	}
	if err != nil {
		// A lookup that failed says nothing about the credentials: not a 401,
		// and no challenge, or an outage looks like a revoked secret.
		handleError(w, fmt.Errorf("looking up OAuth client: %w", err))
		return
	}
	// Constant time, so how much of the digest matched is not visible in the
	// response time. Both sides are fixed-length hex, so length leaks nothing.
	if subtle.ConstantTimeCompare([]byte(presented), []byte(client.HashedSecret)) != 1 {
		refuse(http.StatusUnauthorized, "invalid_client", "invalid client credentials")
		return
	}
	// After the secret: only the holder of it is told the client is off. Every
	// request would refuse this token (BearerAuth), so say so here instead of
	// handing it out.
	if !u.IsActive() || !u.ServiceAccount {
		refuse(http.StatusUnauthorized, "invalid_client", "this client is switched off")
		return
	}

	scopes := client.Scopes
	if asked := strings.Fields(req.Scope); len(asked) > 0 {
		scopes = scopes[:0:0]
		for _, sc := range asked {
			if slices.Contains(scopes, sc) {
				continue
			}
			if !slices.Contains(client.Scopes, sc) {
				if len(sc) > 100 {
					sc = sc[:100] + "..."
				}
				Error(w, http.StatusBadRequest, "invalid_scope", "scope "+quoteScope(sc)+" is not one of this client's scopes")
				return
			}
			scopes = append(scopes, sc)
		}
	}

	token, err := auth.IssueAccessToken(client, scopes, s.cfg.JWTSecret)
	if err != nil {
		handleError(w, err)
		return
	}
	// Best effort: the stamp is for an administrator's eyes, and a client that
	// holds a valid token must not be refused for a failed one.
	if err := s.authStore.TouchOAuthClient(r.Context(), client.ID); err != nil {
		slog.WarnContext(r.Context(), "recording OAuth client use failed", "client_id", client.ClientID, "error", err)
	}
	JSON(w, http.StatusOK, map[string]any{
		"access_token": token,
		"token_type":   "Bearer",
		"expires_in":   3600,
		"scope":        strings.Join(scopes, " "),
	})
}

func quoteScope(s string) string {
	return `"` + strings.NewReplacer(`"`, `'`, "\n", " ", "\r", " ").Replace(s) + `"`
}
