package server

import (
	"github.com/publiciallc/go-help-desk/backend/internal/domain/connection"
	"github.com/publiciallc/go-help-desk/backend/internal/ratelimit"
)

// SetConnectionsForTest swaps the connection service, so a test can make the
// token lookup fail as a database hiccup would.
func (s *Server) SetConnectionsForTest(c *connection.Service) { s.connections = c }

// OAuthLimitersForTest is the five OAuth limiters New built, in the order
// register, register by address, authorize, token, revoke.
func (s *Server) OAuthLimitersForTest() []*ratelimit.Limiter {
	return []*ratelimit.Limiter{
		s.oauthRegisterLimiter, s.oauthRegisterAddrLimiter, s.oauthAuthorizeLimiter, s.oauthTokenLimiter, s.oauthRevokeLimiter,
	}
}
