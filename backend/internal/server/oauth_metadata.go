package server

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/connection"
)

// Issuer is the issuer of the help desk's OAuth server: the origin of BASE_URL,
// lower-case, with the default port dropped (https://x.com, not
// https://x.com:443) and no trailing slash. ok is false when BASE_URL cannot be
// an issuer (usableBaseURL says why not), and the issuer is then "".
//
// It is not canonicalOrigin, which always writes the port because the origin
// guard compares origins and wants one spelling; those callers stay as they
// are. Issuer builds on it so the host and port are judged by the same rules.
func Issuer(baseURL string) (issuer string, ok bool) {
	if usable, _ := usableBaseURL(baseURL); !usable {
		return "", false
	}
	// usableBaseURL has parsed this: scheme and host are there.
	scheme, rest, _ := strings.Cut(baseURL, "://")
	authority, _, _ := strings.Cut(rest, "/")
	origin, valid := canonicalOrigin(scheme + "://" + authority)
	if !valid {
		return "", false
	}
	switch {
	case strings.HasPrefix(origin, "https://") && strings.HasSuffix(origin, ":443"):
		origin = strings.TrimSuffix(origin, ":443")
	case strings.HasPrefix(origin, "http://") && strings.HasSuffix(origin, ":80"):
		origin = strings.TrimSuffix(origin, ":80")
	}
	return origin, true
}

// oauthJSON writes a metadata or registration document: no-store, because the
// answer follows settings an administrator can change.
func oauthJSON(w http.ResponseWriter, status int, v any) {
	h := w.Header()
	h.Set("Content-Type", "application/json")
	h.Set("Cache-Control", "no-store")
	h.Set("Pragma", "no-cache")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		slog.Warn("oauth response body could not be written", "error", err)
	}
}

// effectiveIssuer is the issuer while connections are effective, and false
// otherwise (the caller answers 404). err is a fault reading the switches: the
// caller answers 500, not 404.
func (s *Server) effectiveIssuer(r *http.Request) (string, bool, error) {
	on, err := s.connectionsState(r.Context())
	if err != nil || !on {
		return "", false, err
	}
	issuer, ok := Issuer(s.cfg.BaseURL)
	return issuer, ok, nil
}

// handleProtectedResource serves RFC 9728 metadata. Claude requires the
// resource to equal the URL the person entered, path included, so each of the
// four documents names its own (suffix is "" for the root document, which names
// the origin). Everything comes from BASE_URL, never from Host.
func (s *Server) handleProtectedResource(suffix string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		issuer, ok, err := s.effectiveIssuer(r)
		if err != nil {
			oauthConnectionsFault(r.Context(), w, err)
			return
		}
		if !ok {
			oauthNotFound(w, r)
			return
		}
		oauthJSON(w, http.StatusOK, map[string]any{
			"resource":                 issuer + suffix,
			"authorization_servers":    []string{issuer},
			"scopes_supported":         connection.Grantable(),
			"bearer_methods_supported": []string{"header"},
			"resource_name":            s.adminSvc.SiteName(r.Context()),
		})
	}
}

// handleAuthorizationServer serves RFC 8414 metadata. client_credentials is not
// listed (that endpoint is separate), and neither is
// client_id_metadata_document_supported: clients then fall back to
// registration.
func (s *Server) handleAuthorizationServer(w http.ResponseWriter, r *http.Request) {
	issuer, ok, err := s.effectiveIssuer(r)
	if err != nil {
		oauthConnectionsFault(r.Context(), w, err)
		return
	}
	if !ok {
		oauthNotFound(w, r)
		return
	}
	oauthJSON(w, http.StatusOK, map[string]any{
		"issuer":                                         issuer,
		"authorization_endpoint":                         issuer + "/oauth/authorize",
		"token_endpoint":                                 issuer + "/oauth/token",
		"registration_endpoint":                          issuer + "/oauth/register",
		"revocation_endpoint":                            issuer + "/oauth/revoke",
		"response_types_supported":                       []string{"code"},
		"grant_types_supported":                          []string{"authorization_code", "refresh_token"},
		"code_challenge_methods_supported":               []string{"S256"},
		"token_endpoint_auth_methods_supported":          []string{"none"},
		"revocation_endpoint_auth_methods_supported":     []string{"none"},
		"scopes_supported":                               connection.Grantable(),
		"authorization_response_iss_parameter_supported": true,
	})
}
