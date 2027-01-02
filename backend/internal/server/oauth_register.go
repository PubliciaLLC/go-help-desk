package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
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
// registration limits are hourly; it is the whole window, an upper bound and
// never too early (DESIGN: at most the window's length).
const registerRetryAfter = time.Hour

// registerCharge is one attempt taken from one of the registration buckets.
type registerCharge struct {
	lim   *ratelimit.Limiter
	key   string
	taken ratelimit.Taken
}

// registrationWroteNothing reports whether a registration certainly created no
// row, so its charge is given back (DESIGN: refund when nothing was created).
// The three refusals are decided before any write; created false with no error
// is identical metadata. Any other error may have come after the insert was sent,
// or after it succeeded, so the charge stays: fail closed.
func registrationWroteNothing(created bool, err error) bool {
	if err == nil {
		return !created
	}
	return errors.Is(err, connection.ErrRedirectNotAllowed) ||
		errors.Is(err, connection.ErrInvalidRedirect) ||
		errors.Is(err, connection.ErrInvalidClientMetadata)
}

// refund gives back every attempt in cs. A refund that fails is logged and
// forgotten: the worst it does is leave a bucket one attempt fuller, which is
// the safe direction.
func refund(ctx context.Context, cs []registerCharge) {
	for _, c := range cs {
		if err := c.lim.Refund(ctx, c.key, c.taken.Window); err != nil {
			slog.WarnContext(ctx, "oauth registration charge could not be given back", "error", err)
		}
	}
}

// handleOAuthRegister is POST /oauth/register, RFC 7591 for public clients.
//
// Order: unavailable (feature off, or the allow-list unreadable: both a plain
// 404) -> media type and body -> both rate buckets, charged FIRST -> the
// Service -> the charge is given back only when it is certain no row was created.
//
// Charging first is what makes the limits hold when requests overlap: "ask,
// create, then charge" lets every request of a burst see a count under the
// budget. Taking is one atomic increment in the database, so the budget is
// decided there. A refusal, a validation error and a repeat of identical
// metadata create nothing and so cost nothing: their attempt is refunded.
func (s *Server) handleOAuthRegister(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	allow, ok, err := s.openConnections(ctx)
	if err != nil {
		oauthConnectionsFault(ctx, w, err)
		return
	}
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

	addr := s.oauthLimitKey(r)
	charges := []registerCharge{
		{lim: s.oauthRegisterLimiter, key: addr + ":" + nameDigest(in.Name)},
		{lim: s.oauthRegisterAddrLimiter, key: addr},
	}
	for i := range charges {
		t, err := charges[i].lim.Take(ctx, charges[i].key)
		if err != nil {
			refund(ctx, charges[:i])
			slog.ErrorContext(ctx, "oauth registration limit could not be checked; refusing", "error", err)
			oauthError(w, http.StatusInternalServerError, "server_error", "")
			return
		}
		charges[i].taken = t
		if !t.Allowed {
			// This attempt was counted too (Take counts, then decides): give
			// back all of them so a flood does not push the count past the budget.
			refund(ctx, charges[:i+1])
			w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(registerRetryAfter.Seconds()))))
			oauthError(w, http.StatusTooManyRequests, "temporarily_unavailable", "too many requests; try again later")
			return
		}
	}

	c, created, err := s.connections.Register(ctx, in)
	if registrationWroteNothing(created, err) {
		refund(ctx, charges)
	}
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

	body := map[string]any{
		"client_id":           c.ClientID,
		"client_id_issued_at": c.CreatedAt.Unix(),
		// This caller's own list, not the stored one: they are the same app when
		// they differ only in a loopback port, and an app reads its port back here.
		"redirect_uris":              in.RedirectURIs,
		"grant_types":                []string{"authorization_code", "refresh_token"},
		"response_types":             []string{"code"},
		"token_endpoint_auth_method": "none",
	}
	if c.Name != nil {
		body["client_name"] = *c.Name
	}
	oauthJSON(w, http.StatusCreated, body)
}

// errAllowListUnusable is the allow-list that is stored but does not parse. The
// endpoints answer "unavailable" for it: a setting someone must fix, not a fault.
var errAllowListUnusable = errors.New("the redirect allow-list cannot be parsed")

// redirectAllowList reads mcp_connection_redirect_hosts. An unreadable
// restriction must never become no restriction, so a read that fails or a value
// that does not parse is an error and the caller refuses: errAllowListUnusable for
// the value (the caller answers "unavailable"), anything else for a fault (the
// caller answers 500). The log names the setting and never its value.
func (s *Server) redirectAllowList(ctx context.Context) (connection.AllowList, error) {
	raw, present, err := s.adminSvc.MCPConnectionRedirectHosts(ctx)
	if err != nil {
		slog.ErrorContext(ctx, "reading the redirect allow-list failed; MCP connections refused",
			"setting", admin.KeyMCPConnectionRedirectHosts, "error", err)
		return connection.AllowList{}, fmt.Errorf("reading the redirect allow-list: %w", err)
	}
	list, err := connection.ParseAllowList(raw, present)
	if err != nil {
		slog.ErrorContext(ctx, "MCP connections are unavailable: the redirect allow-list cannot be parsed; fix or clear the setting",
			"setting", admin.KeyMCPConnectionRedirectHosts, "error", err)
		return connection.AllowList{}, fmt.Errorf("%w: %w", errAllowListUnusable, err)
	}
	return list, nil
}

// openConnections is what a route that sends a browser or an app somewhere asks
// first: connections are on and the allow-list can be read. ok false with no
// error is "unavailable" (off, or a list someone has to fix); an error is a
// fault. Each route answers both in its own way.
func (s *Server) openConnections(ctx context.Context) (allow connection.AllowList, ok bool, err error) {
	on, err := s.connectionsState(ctx)
	if err != nil || !on {
		return connection.AllowList{}, false, err
	}
	allow, err = s.redirectAllowList(ctx)
	if errors.Is(err, errAllowListUnusable) {
		return connection.AllowList{}, false, nil
	}
	if err != nil {
		return connection.AllowList{}, false, err
	}
	return allow, true, nil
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
