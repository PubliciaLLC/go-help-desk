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

// RevokeAllForUser deletes every connection ownerID holds and their unspent
// approvals and, when there were any, writes one entry for the lot with reason
// ("owner", "owner_sign_out" or "admin"). It returns how many went.
//
// The store takes the account's row first, the lock an approval holds, so an
// approval in flight is waited for and deleted with the rest: without it, an
// approval whose insert had not committed was invisible to the delete and
// survived it.
func (s *Service) RevokeAllForUser(ctx context.Context, actorID, ownerID uuid.UUID, reason string) (int64, error) {
	if err := personReason(reason); err != nil {
		return 0, err
	}
	return s.revokeAllForUser(ctx, &actorID, ownerID, reason)
}

// endReason checks the reason of EndSessionsAndConnections: the person signing
// out everywhere, a key that may have been copied, or (pre-S1 only, see
// ReasonFactorEnrolled) a first second factor.
func endReason(reason string) error {
	switch reason {
	case ReasonOwnerSignOut, ReasonPasskeySuspect, ReasonFactorEnrolled:
		return nil
	}
	return ErrInvalidReason
}

// Ended is what EndSessionsAndConnections did: how many connections went, and
// the account's security epoch afterwards (the one a session minted for the
// caller now must carry).
type Ended struct {
	Connections int64
	Epoch       int64
}

// EndSessionsAndConnections ends every session and every connection ownerID
// holds, and their unspent approvals, in ONE transaction under the account's
// row, with the connections_revoked entry (when any went) in it. actorID is
// who asked; nil when the server decided alone (a suspected cloned key).
//
// One transaction so that nothing comes between them: the sessions end with
// the connections, so an approval that queued behind this one finds its
// session gone (Approve checks), and one that came first is waited for and
// deleted. If any step fails nothing is ended, sessions included.
//
// The sessions end by the account's security epoch as well as by delete, so a
// session minted afterwards by a request that was in flight is dead too. from
// is the epoch of the session asking, when the caller is to be handed a new
// session (pre-S1 only): the change is made only while the
// account still has it, and ErrSessionEnded (nothing changed) when a recovery
// came first. nil for a change that keeps no session (sign out everywhere, a
// suspected clone).
//
// Deprecated: from is unused in production. Every caller passes nil since the
// S1 change (no first factor ends sessions any more), so the ErrSessionEnded
// branch is reached only by tests. Remove the parameter and the branch in a
// separate commit.
func (s *Service) EndSessionsAndConnections(ctx context.Context, actorID *uuid.UUID, ownerID uuid.UUID, reason string, from *int64) (Ended, error) {
	if err := endReason(reason); err != nil {
		return Ended{}, err
	}
	var out Ended
	err := s.atomic.InTx(ctx, func(st Store, au audit.Store) error {
		out = Ended{}
		gone, err := st.DeleteGrantsForUser(ctx, ownerID)
		if err != nil {
			return fmt.Errorf("deleting connections: %w", err)
		}
		epoch, ok, err := st.EndSessions(ctx, ownerID, from)
		if err != nil {
			return fmt.Errorf("ending sessions: %w", err)
		}
		if !ok && from != nil {
			return ErrSessionEnded
		}
		out.Epoch = epoch
		if len(gone) == 0 {
			return nil
		}
		if err := au.Create(ctx, UserRevokedEntry(s.now(), actorID, ownerID, int64(len(gone)), reason)); err != nil {
			return fmt.Errorf("auditing revocation: %w", err)
		}
		out.Connections = int64(len(gone))
		return nil
	})
	if err != nil {
		return Ended{}, err
	}
	return out, nil
}

func (s *Service) revokeAllForUser(ctx context.Context, actorID *uuid.UUID, ownerID uuid.UUID, reason string) (int64, error) {
	var n int64
	err := s.atomic.InTx(ctx, func(st Store, au audit.Store) error {
		n = 0
		gone, err := st.DeleteGrantsForUser(ctx, ownerID)
		if err != nil {
			return fmt.Errorf("deleting connections: %w", err)
		}
		if len(gone) == 0 {
			return nil
		}
		if err := au.Create(ctx, UserRevokedEntry(s.now(), actorID, ownerID, int64(len(gone)), reason)); err != nil {
			return fmt.Errorf("auditing revocation: %w", err)
		}
		n = int64(len(gone))
		return nil
	})
	if err != nil {
		return 0, err
	}
	return n, nil
}

// RevokeAllForFactorChange is the owner's "Also disconnect connected apps" box
// on a change to their own factors when the change adds a passkey, which ends
// no session. It deletes every connection ownerID holds, with the entry
// (reason owner_factor_change, the owner as the actor), as RevokeAllForUser
// does, and returns how many went.
func (s *Service) RevokeAllForFactorChange(ctx context.Context, ownerID uuid.UUID) (int64, error) {
	return s.revokeAllForUser(ctx, &ownerID, ownerID, user.ConnReasonOwnerFactorChange)
}

// RevokeAllForClient is "Disconnect everyone from this app": every connection
// to one app, with one entry per connection (reason "admin_app"), in the same
// transaction. It returns how many went.
func (s *Service) RevokeAllForClient(ctx context.Context, actorID, clientRowID uuid.UUID) (int64, error) {
	var n int64
	err := s.atomic.InTx(ctx, func(st Store, au audit.Store) error {
		// Before the read below: an approval in flight for this app must be
		// waited for even when there is no connection to it yet.
		if err := st.LockAccountsForConnectionEnd(ctx); err != nil {
			return fmt.Errorf("locking the accounts: %w", err)
		}
		// One row is enough to know the app's name; where each connection
		// returns is its own.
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
			state := grantState(client, redirectOf(d.RedirectURI), d.Scopes, d.UserID)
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
		if err := st.LockAccountsForConnectionEnd(ctx); err != nil {
			return fmt.Errorf("locking the accounts: %w", err)
		}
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
