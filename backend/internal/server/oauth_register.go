package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"math"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/connection"
	"github.com/publiciallc/go-help-desk/backend/internal/ratelimit"
)

// maxRegisterBody is the most a registration may weigh (DESIGN: 16 KiB).
const maxRegisterBody = 16 << 10

// registerRetryAfter is what a refused registration is told to wait. Both
// registration limits are hourly and Exceeded does not say when the window
// ends, so it is the whole window: an upper bound, never too early.
const registerRetryAfter = time.Hour

// handleOAuthRegister is POST /oauth/register, RFC 7591 for public clients.
//
// Order: unavailable (feature off, or the allow-list unreadable: both a plain
// 404) -> media type and body -> both rate buckets, asked and not yet charged
// -> the Service -> charge both, only if a row was created. A refusal or a
// repeat of identical metadata costs nothing.
func (s *Server) handleOAuthRegister(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if !s.connectionsEffective(ctx) {
		oauthNotFound(w, r)
		return
	}
	allow, ok := s.redirectAllowList(ctx)
	if !ok {
		oauthNotFound(w, r)
		return
	}

	if mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mt != "application/json" {
		oauthError(w, http.StatusBadRequest, "invalid_client_metadata", "send the registration as application/json")
		return
	}
	in, code, desc := readRegistration(w, r)
	if code != "" {
		oauthError(w, http.StatusBadRequest, code, desc)
		return
	}
	in.Allow = allow

	addr := oauthLimitKey(r)
	nameKey := addr + ":" + nameDigest(in.Name)
	for _, l := range []struct {
		lim *ratelimit.Limiter
		key string
	}{{s.oauthRegisterLimiter, nameKey}, {s.oauthRegisterAddrLimiter, addr}} {
		over, err := l.lim.Exceeded(ctx, l.key)
		if err != nil {
			slog.ErrorContext(ctx, "oauth registration limit could not be checked; refusing", "error", err)
			oauthError(w, http.StatusInternalServerError, "server_error", "")
			return
		}
		if over {
			w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(registerRetryAfter.Seconds()))))
			oauthError(w, http.StatusTooManyRequests, "temporarily_unavailable", "too many requests; try again later")
			return
		}
	}

	c, created, err := s.connections.Register(ctx, in)
	switch {
	case errors.Is(err, connection.ErrRedirectNotAllowed):
		oauthError(w, http.StatusBadRequest, "invalid_redirect_uri",
			"this help desk only accepts apps that return to the places its administrator listed")
		return
	case errors.Is(err, connection.ErrInvalidRedirect):
		oauthError(w, http.StatusBadRequest, "invalid_redirect_uri", "a redirect URI is not one this help desk accepts")
		return
	case errors.Is(err, connection.ErrInvalidClientMetadata):
		oauthError(w, http.StatusBadRequest, "invalid_client_metadata", "the client name or software fields are not acceptable")
		return
	case err != nil:
		slog.ErrorContext(ctx, "registering an OAuth client failed", "error", err)
		oauthError(w, http.StatusInternalServerError, "server_error", "")
		return
	}

	if created {
		// The row exists; a counter that fails now cannot undo it, and the next
		// request's check will see whatever was counted.
		for _, l := range []struct {
			lim *ratelimit.Limiter
			key string
		}{{s.oauthRegisterLimiter, nameKey}, {s.oauthRegisterAddrLimiter, addr}} {
			if _, err := l.lim.Take(ctx, l.key); err != nil {
				slog.WarnContext(ctx, "oauth registration could not be counted", "error", err)
			}
		}
	}

	body := map[string]any{
		"client_id":                  c.ClientID,
		"client_id_issued_at":        c.CreatedAt.Unix(),
		"redirect_uris":              c.RedirectURIs,
		"grant_types":                []string{"authorization_code", "refresh_token"},
		"response_types":             []string{"code"},
		"token_endpoint_auth_method": "none",
	}
	if c.Name != nil {
		body["client_name"] = *c.Name
	}
	oauthJSON(w, http.StatusCreated, body)
}

// redirectAllowList reads mcp_connection_redirect_hosts. ok is false when it
// cannot be read or parsed: an unreadable restriction must never become no
// restriction, so the caller answers "unavailable". The log names the setting
// and never its value.
func (s *Server) redirectAllowList(ctx context.Context) (connection.AllowList, bool) {
	raw, present, err := s.adminSvc.MCPConnectionRedirectHosts(ctx)
	if err == nil {
		var list connection.AllowList
		list, err = connection.ParseAllowList(raw, present)
		if err == nil {
			return list, true
		}
	}
	slog.ErrorContext(ctx, "MCP connections are unavailable: the redirect allow-list cannot be read; fix or clear the setting",
		"setting", admin.KeyMCPConnectionRedirectHosts, "error", err)
	return connection.AllowList{}, false
}

// readRegistration reads and decodes the body. Unknown members are ignored
// (RFC 7591 section 2), so it decodes into raw members and picks the ones it
// uses. code is "" on success.
func readRegistration(w http.ResponseWriter, r *http.Request) (in connection.RegistrationInput, code, desc string) {
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxRegisterBody))
	if err != nil {
		return in, "invalid_client_metadata", "the registration is too large or could not be read"
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil || m == nil {
		return in, "invalid_client_metadata", "the registration is not a JSON object"
	}

	var uris []string
	if v, ok := m["redirect_uris"]; ok && string(v) != "null" {
		if err := json.Unmarshal(v, &uris); err != nil {
			return in, "invalid_redirect_uri", "redirect_uris must be an array of strings"
		}
	}
	in.RedirectURIs = uris
	for _, f := range []struct {
		member string
		to     **string
	}{{"client_name", &in.Name}, {"software_id", &in.SoftwareID}, {"software_version", &in.SoftwareVersion}} {
		v, ok := m[f.member]
		if !ok || string(v) == "null" {
			continue
		}
		var s string
		if err := json.Unmarshal(v, &s); err != nil {
			return in, "invalid_client_metadata", f.member + " must be a string"
		}
		*f.to = &s
	}
	return in, "", ""
}

// nameDigest is the part of the per-name rate limit key that stands for the
// client name: 16 hex characters of the SHA-256 of the trimmed, lower-cased
// name, so renaming case or padding is not a new bucket. No name is the empty
// name.
func nameDigest(name *string) string {
	n := ""
	if name != nil {
		n = strings.ToLower(strings.TrimSpace(*name))
	}
	sum := sha256.Sum256([]byte(n))
	return hex.EncodeToString(sum[:])[:16]
}
