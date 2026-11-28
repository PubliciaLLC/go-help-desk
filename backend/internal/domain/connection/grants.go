package connection

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// ListForUser is a person's connections, newest first.
func (s *Service) ListForUser(ctx context.Context, userID uuid.UUID) ([]Grant, error) {
	rows, err := s.store.ListGrantsForUser(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("listing connections: %w", err)
	}
	gs := make([]Grant, len(rows))
	for i, r := range rows {
		gs[i] = grantOf(r)
	}
	return gs, nil
}

// ListAll is the administrator's list with each owner, optionally of one app
// (clientRowID), and the total for paging.
func (s *Service) ListAll(ctx context.Context, clientRowID *uuid.UUID, limit, offset int) ([]GrantWithOwner, int, error) {
	rows, total, err := s.store.ListGrants(ctx, clientRowID, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("listing connections: %w", err)
	}
	gs := make([]GrantWithOwner, len(rows))
	for i, r := range rows {
		gs[i] = GrantWithOwner{Grant: grantOf(r), Owner: Owner{
			ID: r.UserID, DisplayName: r.OwnerDisplayName, Email: r.OwnerEmail, Role: user.Role(r.OwnerRole),
		}}
	}
	return gs, total, nil
}

// personReason checks the reason of a revocation made by a person: the owner
// ("owner"), the owner signing out everywhere ("owner_sign_out") or an
// administrator ("admin").
func personReason(reason string) error {
	switch reason {
	case ReasonOwner, ReasonOwnerSignOut, ReasonAdmin:
		return nil
	}
	return ErrInvalidReason
}

// RevokeOne deletes one of ownerID's connections and audits it with reason
// ("owner", "owner_sign_out" or "admin"). A connection that is not ownerID's is ErrNotFound,
// exactly as a missing one is, so nobody learns which ids exist.
func (s *Service) RevokeOne(ctx context.Context, actorID, ownerID, grantID uuid.UUID, reason string) error {
	if err := personReason(reason); err != nil {
		return err
	}
	return s.atomic.InTx(ctx, func(st Store, au audit.Store) error {
		row, found, err := st.GrantWithClient(ctx, grantID)
		if err != nil {
			return fmt.Errorf("reading connection: %w", err)
		}
		if !found || row.UserID != ownerID {
			return ErrNotFound
		}
		g := grantOf(row)
		if _, deleted, err := st.DeleteGrantForUser(ctx, grantID, ownerID); err != nil {
			return fmt.Errorf("deleting connection: %w", err)
		} else if !deleted {
			return ErrNotFound
		}
		if err := au.Create(ctx, revokedEntry(s.now(), actorID, grantID, stateOf(g), reason)); err != nil {
			return fmt.Errorf("auditing revocation: %w", err)
		}
		return nil
	})
}

// RevokeAllForUser deletes every connection ownerID holds and, when there were
// any, writes one entry for the lot with reason ("owner", "owner_sign_out" or
// "admin"). It
// returns how many went.
func (s *Service) RevokeAllForUser(ctx context.Context, actorID, ownerID uuid.UUID, reason string) (int64, error) {
	if err := personReason(reason); err != nil {
		return 0, err
	}
	var n int64
	err := s.atomic.InTx(ctx, func(st Store, au audit.Store) error {
		gone, err := st.DeleteGrantsForUser(ctx, ownerID)
		if err != nil {
			return fmt.Errorf("deleting connections: %w", err)
		}
		n = int64(len(gone))
		if n == 0 {
			return nil
		}
		if err := au.Create(ctx, userRevokedEntry(s.now(), actorID, ownerID, n, reason)); err != nil {
			return fmt.Errorf("auditing revocation: %w", err)
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return n, nil
}

// RevokeAllForClient is "Disconnect everyone from this app": every connection
// to one app, with one entry per connection (reason "admin_app"), in the same
// transaction. It returns how many went.
func (s *Service) RevokeAllForClient(ctx context.Context, actorID, clientRowID uuid.UUID) (int64, error) {
	var n int64
	err := s.atomic.InTx(ctx, func(st Store, au audit.Store) error {
		// One row is enough to know the app's name and where it returns.
		first, _, err := st.ListGrants(ctx, &clientRowID, 1, 0)
		if err != nil {
			return fmt.Errorf("reading app: %w", err)
		}
		if len(first) == 0 {
			return nil
		}
		client := clientOf(first[0])
		gone, err := st.DeleteGrantsForClient(ctx, clientRowID)
		if err != nil {
			return fmt.Errorf("deleting connections: %w", err)
		}
		n = int64(len(gone))
		now := s.now()
		for _, d := range gone {
			state := grantState(client, client.Redirect(), d.Scopes, d.UserID)
			if err := au.Create(ctx, revokedEntry(now, actorID, d.ID, state, ReasonAdminApp)); err != nil {
				return fmt.Errorf("auditing revocation: %w", err)
			}
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return n, nil
}

// RevokeAll deletes every connection of every person and, when there were any,
// writes one entry. It returns how many went.
func (s *Service) RevokeAll(ctx context.Context, actorID uuid.UUID) (int64, error) {
	var n int64
	err := s.atomic.InTx(ctx, func(st Store, au audit.Store) error {
		var err error
		if n, err = st.DeleteAllGrants(ctx); err != nil {
			return fmt.Errorf("deleting connections: %w", err)
		}
		if n == 0 {
			return nil
		}
		if err := au.Create(ctx, allRevokedEntry(s.now(), actorID, n)); err != nil {
			return fmt.Errorf("auditing revocation: %w", err)
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return n, nil
}

// Cleanup runs each housekeeping statement: requests older than a day, tokens
// past expiry, connections past expiry or without a live refresh token for over
// an hour, and clients nobody uses. It never stops at the first failure. The
// returned error joins what failed, each wrapped with the statement's name
// (errors.Join: a caller logs each of Unwrap() []error at WARN).
func (s *Service) Cleanup(ctx context.Context) error {
	var errs []error
	for _, step := range []struct {
		name string
		run  func(context.Context) (int64, error)
	}{
		{"authorization requests", s.store.CleanupRequests},
		{"tokens", s.store.CleanupTokens},
		{"connections", s.store.CleanupGrants},
		{"clients", s.store.CleanupClients},
	} {
		if _, err := step.run(ctx); err != nil {
			errs = append(errs, fmt.Errorf("cleaning up %s: %w", step.name, err))
		}
	}
	return errors.Join(errs...)
}
