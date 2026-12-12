package server

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	authmw "github.com/publiciallc/go-help-desk/backend/internal/middleware"
)

// APIKeyLookup is the APIKeyAuthFunc of the server. A key that is not there, or
// whose owner is gone, is not found; any other error is a fault. Every caller (the
// server, the tests) takes its lookup from here, so a test exercises the same
// rules as the server.
func APIKeyLookup(keys interface {
	GetByHash(ctx context.Context, hashed string) (auth.APIKey, error)
}, users interface {
	GetByID(ctx context.Context, id uuid.UUID) (user.User, error)
}) authmw.APIKeyAuthFunc {
	return func(ctx context.Context, hashed string) (auth.APIKey, user.User, bool, error) {
		k, err := keys.GetByHash(ctx, hashed)
		if errors.Is(err, auth.ErrNotFound) {
			return auth.APIKey{}, user.User{}, false, nil
		}
		if err != nil {
			return auth.APIKey{}, user.User{}, false, fmt.Errorf("looking up an API key: %w", err)
		}
		u, err := users.GetByID(ctx, k.UserID)
		if errors.Is(err, user.ErrNotFound) {
			return auth.APIKey{}, user.User{}, false, nil
		}
		if err != nil {
			return auth.APIKey{}, user.User{}, false, fmt.Errorf("reading the owner of an API key: %w", err)
		}
		return k, u, true, nil
	}
}

// oauthClientLookup is the OAuthClientLookupFunc of the server: a client that is
// not there, or whose service user is gone, is not found; any other error is a
// fault.
func (s *Server) oauthClientLookup(ctx context.Context, clientID string) (auth.OAuthClient, user.User, bool, error) {
	c, u, err := s.oauthClientStore.GetWithUser(ctx, clientID)
	if errors.Is(err, auth.ErrNotFound) {
		return auth.OAuthClient{}, user.User{}, false, nil
	}
	if err != nil {
		return auth.OAuthClient{}, user.User{}, false, fmt.Errorf("looking up an OAuth client: %w", err)
	}
	return c, u, true, nil
}
