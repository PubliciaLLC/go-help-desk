package server

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/connection"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	authmw "github.com/publiciallc/go-help-desk/backend/internal/middleware"
)

// This file is the MCP side of connections: how /mcp tells an assistant
// where to sign in (mcpChallenge), and how a connection token is looked up
// (connectionLookup). Both sit INSIDE the mcp_enabled gate in ProtectMCP, so
// while MCP is off a connection token and a challenge are as absent as every
// other credential: the same plain 404.

// mcpAudience is the audience a connection token must have been issued for:
// the issuer's /mcp. It is "" when BASE_URL cannot be an issuer, and
// ConnectionAuth refuses every token then.
func (s *Server) mcpAudience() string {
	issuer, ok := Issuer(s.cfg.BaseURL)
	if !ok {
		return ""
	}
	return issuer + "/mcp"
}

// connectionLookup resolves a raw access token through the connection service,
// which has already refused an expired token or connection and an owner who is
// disabled, deleted or a service account.
func (s *Server) connectionLookup(ctx context.Context, raw string) (authmw.ConnectionToken, bool, error) {
	if s.connections == nil {
		return authmw.ConnectionToken{}, false, nil
	}
	t, err := s.connections.LookupToken(ctx, raw)
	if err != nil {
		if errors.Is(err, connection.ErrNotFound) {
			return authmw.ConnectionToken{}, false, nil
		}
		return authmw.ConnectionToken{}, false, err
	}
	return authmw.ConnectionToken{
		GrantID: t.GrantID, UserID: t.UserID, Role: user.Role(t.Role),
		Scopes: t.Scopes, Resource: t.Resource, LastUsedAt: t.LastUsedAt,
	}, true, nil
}

// connectionUsed records that a connection was used (last_used_at).
func (s *Server) connectionUsed(ctx context.Context, grantID uuid.UUID, _ time.Time) error {
	return s.connections.Touch(ctx, grantID)
}

// connectionsState is connectionsEffective for a route that has to answer a
// fault: /mcp, the OAuth routes and the consent page. It gives the same answer,
// but a setting that cannot be read is an error and not "off". Off is a
// decision an administrator made; a fault is the server's, and a connection
// token must not be told it is bad because the help desk could not look (the
// mcp_enabled gate treats its own setting the same way). It must agree with
// connectionsEffective on every answer that is not a fault, and a test holds the
// two together.
func (s *Server) connectionsState(ctx context.Context) (bool, error) {
	if s.connections == nil {
		return false, nil
	}
	if ok, _ := usableBaseURL(s.cfg.BaseURL); !ok {
		return false, nil
	}
	on, err := s.adminSvc.ReadMCPConnectionsEnabled(ctx)
	if err != nil || !on {
		return false, err
	}
	return s.adminSvc.MCPEnabled(ctx)
}

// mcpChallenge adds the RFC 9728 challenge to the 401 that follows: when no
// actor was attached and connections are effective, a WWW-Authenticate header
// naming the protected-resource metadata of the path the request came to, and
// the scopes the app may ask for. A rejected connection token also says
// error="invalid_token" (RFC 6750), which is what makes an assistant refresh
// or sign in again rather than give up.
//
// It sits between ConnectionAuth and RequireRole, so it knows whether anybody
// was let in; it sets a header before the 401 is written and wraps no response
// writer, so streaming (SSE flushing) is untouched. It writes nothing itself:
// the 401 is RequireRole's.
//
// While connections are not effective there is no challenge at all: there is
// nowhere to send the assistant, and the answer must not hint that there was.
//
// Whether connections are effective is read once per request: ConnectionAuth
// reads it for a request that carries a connection token and leaves the answer
// on the request, and this uses it; for any other request this reads it, once.
// A fault reading it is a 500, as in ConnectionAuth.
func (s *Server) mcpChallenge(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if authmw.GetActor(r) == nil {
			on, read := authmw.ConnectionsEffectiveFrom(r)
			if !read {
				var err error
				if on, err = s.connectionsState(r.Context()); err != nil {
					slog.ErrorContext(r.Context(), "reading whether connections are on failed", "error", err)
					Error(w, http.StatusInternalServerError, "internal_error", "an internal error occurred")
					return
				}
			}
			if issuer, ok := Issuer(s.cfg.BaseURL); on && ok {
				w.Header().Set("WWW-Authenticate", mcpChallengeValue(issuer, r.URL.Path, authmw.TokenRejected(r)))
			}
		}
		next.ServeHTTP(w, r)
	})
}

// mcpChallengeValue is the header: resource_metadata follows the request path
// so the document an assistant fetches names the URL it connected to.
func mcpChallengeValue(issuer, path string, tokenRejected bool) string {
	var b strings.Builder
	b.WriteString("Bearer ")
	if tokenRejected {
		b.WriteString(`error="invalid_token", `)
	}
	b.WriteString(`resource_metadata="` + issuer + "/.well-known/oauth-protected-resource" + mcpResourceSuffix(path) + `", `)
	b.WriteString(`scope="` + strings.Join(connection.Grantable(), " ") + `"`)
	return b.String()
}

// mcpResourceSuffix maps the path of an MCP request to the path of the
// protected-resource document that describes it: /mcp is /mcp, /mcp/ is /mcp/,
// and the SSE transport's /mcp/sse and /mcp/message are /mcp/sse. Anything else
// under /mcp is /mcp.
func mcpResourceSuffix(path string) string {
	switch {
	case path == "/mcp/":
		return "/mcp/"
	case path == "/mcp/sse" || path == "/mcp/message":
		return "/mcp/sse"
	default:
		return "/mcp"
	}
}
