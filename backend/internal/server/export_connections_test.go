package server

import "github.com/publiciallc/go-help-desk/backend/internal/ratelimit"

// OAuthLimitersForTest is the five OAuth limiters New built, in the order
// register, register by address, authorize, token, revoke.
func (s *Server) OAuthLimitersForTest() []*ratelimit.Limiter {
	return []*ratelimit.Limiter{
		s.oauthRegisterLimiter, s.oauthRegisterAddrLimiter, s.oauthAuthorizeLimiter, s.oauthTokenLimiter, s.oauthRevokeLimiter,
	}
}

// WithoutConnectionsForTest drops the connection service, which production
// always wires, to show what a Server built without one does.
func (s *Server) WithoutConnectionsForTest() { s.connections = nil }
