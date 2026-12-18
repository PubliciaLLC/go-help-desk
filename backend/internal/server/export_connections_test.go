package server

import (
	"context"
	"time"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/connection"
	"github.com/publiciallc/go-help-desk/backend/internal/ratelimit"
)

// SetConnectionsForTest swaps the connection service, for a test that needs the
// routes or the token lookup to run over one whose store or audit trail fails.
func (s *Server) SetConnectionsForTest(c *connection.Service) { s.connections = c }

// OAuthLimitersForTest is the five OAuth limiters New built, in the order
// register, register by address, authorize, token, revoke.
func (s *Server) OAuthLimitersForTest() []*ratelimit.Limiter {
	return []*ratelimit.Limiter{
		s.oauthRegisterLimiter, s.oauthRegisterAddrLimiter, s.oauthAuthorizeLimiter, s.oauthTokenLimiter, s.oauthRevokeLimiter,
	}
}

// ConnectionsStateForTest and ConnectionsEffectiveForTest are the two questions
// "are connections on", the /mcp path's (with a fault) and the OAuth endpoints'.
func (s *Server) ConnectionsStateForTest(ctx context.Context) (bool, error) {
	return s.connectionsState(ctx)
}
func (s *Server) ConnectionsEffectiveForTest(ctx context.Context) bool {
	return s.connectionsEffective(ctx)
}

// WithoutConnectionsForTest drops the connection service, which production
// always wires, to show what a Server built without one does.
func (s *Server) WithoutConnectionsForTest() { s.connections = nil }

// ConnectPageLimitOffForTest turns the consent page's per-address budget off,
// as the harness leaves ActorLimit off: the parity matrix sends every row from
// one address, and a rate-limit answer is not a row. A limit of zero allows
// everything (ratelimit.TakeWithLimit). TestConsent_RequestAndDenyAreLimitedPerAddress
// holds the limit.
func (s *Server) ConnectPageLimitOffForTest() {
	s.connectPageLimiter = ratelimit.New(s.rateStore, "connect-page", 0, time.Minute)
}
