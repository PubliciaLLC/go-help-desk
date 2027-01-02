package connection

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
)

// ExchangeInput is an authorization_code token request. An absent parameter is "".
type ExchangeInput struct {
	Code         string
	ClientID     string
	CodeVerifier string
	RedirectURI  string
	Resource     string
}

// Exchange turns a code into a token pair.
//
// The code is spent first, in one statement, and every outcome commits: a
// refusal leaves the code spent, and a code presented a second time deletes the
// connection it produced (Replayed). Only a store fault is an error and rolls
// back. A resource that is not this help desk's /mcp is ErrInvalidTarget before
// anything is spent: it is a malformed request, not a wrong grant.
//
// Lifetimes are capped by the connection's expiry in the statement that inserts
// a token; here the connection is at most a minute old, so its 90 days never
// bind. Every expiry is the database's clock plus a lifetime: the Service's
// clock stamps audit entries and nothing else.
func (s *Service) Exchange(ctx context.Context, in ExchangeInput) (TokenPair, Outcome, error) {
	if !validClientID(in.ClientID) {
		return TokenPair{}, 0, ErrUnknownClient
	}
	if in.Resource != "" {
		if _, err := Resource(s.issuer, in.Resource); err != nil {
			return TokenPair{}, 0, err
		}
	}
	var (
		pair TokenPair
		out  Outcome
	)
	err := s.atomic.InTx(ctx, func(st Store, au audit.Store) error {
		pair, out = TokenPair{}, Refused
		now := s.now()
		codeHash := HashSecret(in.Code)
		sp, spent, err := st.SpendCode(ctx, codeHash)
		if err != nil {
			return fmt.Errorf("spending code: %w", err)
		}
		if !spent {
			grantID, replay, err := st.ReplayedCodeGrant(ctx, codeHash)
			if err != nil {
				return fmt.Errorf("checking for a replayed code: %w", err)
			}
			if !replay {
				return nil // never issued, or its connection is gone: Refused
			}
			replayed, err := s.revokeReplay(ctx, st, au, grantID, now, ReasonCodeReplayed)
			if replayed {
				out = Replayed
			}
			return err
		}

		// The spend stands whatever the rest says. The owner is judged here as at
		// a refresh: a person disabled, deleted or made a service account inside
		// the code's minute gets no pair.
		if sp.Disabled || sp.Deleted || sp.ServiceAccount ||
			sp.PublicClientID != in.ClientID ||
			((sp.RedirectSent || in.RedirectURI != "") && in.RedirectURI != sp.RedirectURI) ||
			!VerifyPKCE(sp.CodeChallenge, in.CodeVerifier) {
			return nil
		}

		access, accessHash, err := NewSecret(AccessPrefix)
		if err != nil {
			return err
		}
		refresh, refreshHash, err := NewSecret(RefreshPrefix)
		if err != nil {
			return err
		}
		expiresIn, err := insertPair(ctx, st, sp.GrantID,
			NewToken{TokenHash: accessHash, Kind: string(KindAccess), Scopes: sp.Scopes, TTL: AccessTTL},
			NewToken{TokenHash: refreshHash, Kind: string(KindRefresh), Scopes: sp.Scopes, TTL: RefreshTTL})
		if err != nil {
			return err // ErrGrantGone is turned into Refused below
		}
		if err := st.MarkClientUsed(ctx, sp.ClientRowID); err != nil {
			return fmt.Errorf("marking client used: %w", err)
		}
		if err := st.TouchGrant(ctx, sp.GrantID); err != nil {
			return fmt.Errorf("touching connection: %w", err)
		}
		pair = TokenPair{Access: access, Refresh: refresh, Scopes: sp.Scopes, ExpiresIn: expiresIn}
		out = Issued
		return nil
	})
	return s.tokenResult(pair, out, err, "exchanging code")
}

// RefreshInput is a refresh_token token request. An absent parameter is "".
type RefreshInput struct {
	RefreshToken string
	ClientID     string
	Resource     string
	// Scope, when given, narrows the new access token to a subset of the
	// connection's scopes.
	Scope string
}

// Refresh rotates a refresh token: it is spent, and a new pair is issued, in one
// transaction. A token presented again within RefreshGrace of its rotation is
// InGrace: refused, never re-issued, and the connection stays. After the grace
// it is Replayed: the connection is deleted. A malformed scope or resource is an
// error before anything is spent; a scope outside the connection's rolls the
// transaction back, so the token is not lost to a request that asked for too
// much.
func (s *Service) Refresh(ctx context.Context, in RefreshInput) (TokenPair, Outcome, error) {
	if !validClientID(in.ClientID) {
		return TokenPair{}, 0, ErrUnknownClient
	}
	if in.Resource != "" {
		if _, err := Resource(s.issuer, in.Resource); err != nil {
			return TokenPair{}, 0, err
		}
	}
	read, write, narrowed, err := parseScopes(in.Scope)
	if err != nil {
		return TokenPair{}, 0, err
	}
	var (
		pair TokenPair
		out  Outcome
	)
	err = s.atomic.InTx(ctx, func(st Store, au audit.Store) error {
		pair, out = TokenPair{}, Refused
		now := s.now()
		tokenHash := HashSecret(in.RefreshToken)
		sp, spent, err := st.SpendRefresh(ctx, tokenHash, in.ClientID)
		if err != nil {
			return fmt.Errorf("spending refresh token: %w", err)
		}
		if !spent {
			prior, was, err := st.SpentRefresh(ctx, tokenHash, RefreshGrace)
			if err != nil {
				return fmt.Errorf("checking for a reused refresh token: %w", err)
			}
			if !was {
				return nil // unknown, expired, another app's or not yet spent: Refused
			}
			if prior.InGrace {
				out = InGrace
				return nil
			}
			replayed, err := s.revokeReplay(ctx, st, au, prior.GrantID, now, ReasonRefreshReused)
			if replayed {
				out = Replayed
			}
			return err
		}
		// The owner's state comes back unfiltered, and this is where it is judged.
		if sp.Disabled || sp.Deleted || sp.ServiceAccount {
			return nil
		}
		scopes := sp.Scopes
		if narrowed {
			scopes = scopeSet(read, write)
			for _, sc := range scopes {
				if !slices.Contains(sp.Scopes, sc) {
					return fmt.Errorf("%w: more than the connection holds", ErrInvalidScope)
				}
			}
		}

		access, accessHash, err := NewSecret(AccessPrefix)
		if err != nil {
			return err
		}
		refresh, refreshHash, err := NewSecret(RefreshPrefix)
		if err != nil {
			return err
		}
		expiresIn, err := insertPair(ctx, st, sp.GrantID,
			NewToken{TokenHash: accessHash, Kind: string(KindAccess), Scopes: scopes, TTL: AccessTTL},
			NewToken{TokenHash: refreshHash, Kind: string(KindRefresh), Scopes: sp.Scopes, TTL: RefreshTTL})
		if err != nil {
			return err
		}
		pair = TokenPair{Access: access, Refresh: refresh, Scopes: scopes, ExpiresIn: expiresIn}
		out = Issued
		return nil
	})
	return s.tokenResult(pair, out, err, "refreshing token")
}

// tokenResult turns a token transaction's end into the Service's answer. A
// connection deleted under the transaction (ErrGrantGone) is a refusal, not a
// fault; a token transaction that returned an error has no outcome.
func (s *Service) tokenResult(pair TokenPair, out Outcome, err error, what string) (TokenPair, Outcome, error) {
	switch {
	case errors.Is(err, ErrGrantGone):
		return TokenPair{}, Refused, nil
	case errors.Is(err, ErrInvalidScope):
		return TokenPair{}, 0, err
	case err != nil:
		return TokenPair{}, 0, fmt.Errorf("%s: %w", what, err)
	}
	return pair, out, nil
}

// revokeReplay deletes the connection a replayed code or a reused refresh token
// belongs to and audits it (reason ReasonCodeReplayed or ReasonRefreshReused).
// It reports whether a connection was deleted: if it is already gone the
// presented secret is simply refused.
func (s *Service) revokeReplay(ctx context.Context, st Store, au audit.Store, grantID uuid.UUID, now time.Time, reason string) (bool, error) {
	row, found, err := st.GrantWithClient(ctx, grantID)
	if err != nil {
		return false, fmt.Errorf("reading connection: %w", err)
	}
	if !found {
		return false, nil
	}
	g := grantOf(row)
	if _, deleted, err := st.DeleteGrant(ctx, grantID); err != nil {
		return false, fmt.Errorf("deleting connection: %w", err)
	} else if !deleted {
		return false, nil
	}
	var e audit.Entry
	switch reason {
	case ReasonCodeReplayed:
		e = codeReplayedEntry(now, g)
	default:
		e = refreshReusedEntry(now, g)
	}
	if err := au.Create(ctx, e); err != nil {
		return false, fmt.Errorf("auditing %s: %w", reason, err)
	}
	return true, nil
}

// Revoke is POST /oauth/revoke: a token of either kind, presented by its own
// app, deletes the whole connection (audit reason "client"). It always succeeds
// from the caller's side: an unknown token, or another app's, revokes nothing
// and says nothing.
func (s *Service) Revoke(ctx context.Context, clientID, token string) error {
	if !validClientID(clientID) {
		return nil // no such app: nothing to revoke, and nothing said
	}
	return s.atomic.InTx(ctx, func(st Store, au audit.Store) error {
		grantID, found, err := st.GrantByTokenAndClient(ctx, HashSecret(token), clientID)
		if err != nil {
			return fmt.Errorf("finding connection: %w", err)
		}
		if !found {
			return nil
		}
		row, found, err := st.GrantWithClient(ctx, grantID)
		if err != nil {
			return fmt.Errorf("reading connection: %w", err)
		}
		if !found {
			return nil
		}
		g := grantOf(row)
		if _, deleted, err := st.DeleteGrant(ctx, grantID); err != nil {
			return fmt.Errorf("deleting connection: %w", err)
		} else if !deleted {
			return nil
		}
		if err := au.Create(ctx, clientRevokedEntry(s.now(), g)); err != nil {
			return fmt.Errorf("auditing revocation: %w", err)
		}
		return nil
	})
}

// insertPair stores an access and a refresh token of one connection and returns
// the access token's seconds left. The statement caps each at the connection's
// own expiry: a token never outlives its connection.
func insertPair(ctx context.Context, st Store, grantID uuid.UUID, access, refresh NewToken) (int, error) {
	access.GrantID, refresh.GrantID = grantID, grantID
	expiresIn, err := st.InsertToken(ctx, access)
	if err != nil {
		return 0, err
	}
	if _, err := st.InsertToken(ctx, refresh); err != nil {
		return 0, err
	}
	return expiresIn, nil
}
