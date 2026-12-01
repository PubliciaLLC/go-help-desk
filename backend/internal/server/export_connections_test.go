package server

import (
	"github.com/publiciallc/go-help-desk/backend/internal/domain/connection"
	"github.com/publiciallc/go-help-desk/backend/internal/ratelimit"
)

// OAuthLimitersForTest is the five OAuth limiters New built, in the order
// register, register by address, authorize, token, revoke.
func (s *Server) OAuthLimitersForTest() []*ratelimit.Limiter {
	return []*ratelimit.Limiter{
		s.oauthRegisterLimiter, s.oauthRegisterAddrLimiter, s.oauthAuthorizeLimiter, s.oauthTokenLimiter, s.oauthRevokeLimiter,
	}
}

// SetConnectionsForTest swaps the connection service, for a test that needs the
// routes to run over one whose store or audit trail fails.
func (s *Server) SetConnectionsForTest(c *connection.Service) { s.connections = c }
