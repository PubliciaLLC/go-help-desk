// Package passwordresetstore implements domain/passwordreset.Store against PostgreSQL via sqlc.
package passwordresetstore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/publiciallc/go-help-desk/backend/internal/database"
	"github.com/publiciallc/go-help-desk/backend/internal/database/auditstore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/dbretry"
	"github.com/publiciallc/go-help-desk/backend/internal/dbgen"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/connection"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/passwordreset"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// Store implements passwordreset.Store.
type Store struct {
	q  *dbgen.Queries
	db *sql.DB // nil: Redeem runs on q as it is; see database.InTx
}

// New returns a Store backed by the given Queries. Without a database handle
// Redeem runs on q as it is, in the caller's transaction (the integration
// harness's one rolled-back transaction).
func New(q *dbgen.Queries) *Store { return &Store{q: q} }

// NewWithDB is New with db for Redeem to begin its transaction on. Production
// uses it.
func NewWithDB(q *dbgen.Queries, db *sql.DB) *Store { return &Store{q: q, db: db} }

func (s *Store) Issue(ctx context.Context, userID uuid.UUID, tokenHash, sentTo string, ttl time.Duration) error {
	err := s.q.IssuePasswordResetToken(ctx, dbgen.IssuePasswordResetTokenParams{
		UserID:     userID,
		TokenHash:  tokenHash,
		SentTo:     sentTo,
		TtlSeconds: int32(ttl / time.Second),
	})
	if err != nil {
		return fmt.Errorf("issuing password reset token: %w", err)
	}
	return nil
}

// Redeem spends the link and applies it, and, when the account took the new
// password, ends its MCP connections: a reset by emailed link is a recovery.
//
// One transaction, retried on a deadlock or serialization failure: the
// statement (which already deletes the connections and pending approvals in the
// same statement), a sweep of a connection approved while it waited for the
// account's row, and the connections_revoked audit entry (no actor: nobody was
// signed in; reason password_reset), so the entry and the change stand or fall
// together. See userstore.lifecycleWrite for the reasoning.
//
// A link the account could not take is still spent: the transaction commits
// with that deletion and Redeem answers ErrTokenInvalid.
func (s *Store) Redeem(ctx context.Context, tokenHash, passwordHash string) (passwordreset.Spent, error) {
	var (
		spent   passwordreset.Spent
		applied bool
	)
	err := dbretry.Do(ctx, nil, func() error {
		spent, applied = passwordreset.Spent{}, false
		return database.InTx(ctx, s.db, s.q, func(q *dbgen.Queries) error {
			row, err := q.RedeemPasswordResetToken(ctx, dbgen.RedeemPasswordResetTokenParams{
				TokenHash: tokenHash, PasswordHash: passwordHash,
			})
			if errors.Is(err, sql.ErrNoRows) {
				return nil // spent, and nothing else changed: commit the spend
			}
			if err != nil {
				return err
			}
			swept, err := q.DeleteUserConnections(ctx, row.ID)
			if err != nil {
				return fmt.Errorf("deleting the connections the statement could not see: %w", err)
			}
			if n := row.ConnectionsRevoked + swept; n > 0 {
				if err := auditstore.New(q).Create(ctx, audit.Entry{
					ID: uuid.New(), EntityType: connection.EntityUser, EntityID: row.ID,
					Action: connection.ActionUserRevoked,
					After:  map[string]any{"connections_revoked": n, "connection_reason": user.ConnReasonPasswordReset},
				}); err != nil {
					return fmt.Errorf("writing the connection revocation entry: %w", err)
				}
			}
			spent = passwordreset.Spent{UserID: row.ID, SentTo: row.SentTo.String, Email: row.Email}
			applied = true
			return nil
		})
	})
	if err != nil {
		return passwordreset.Spent{}, fmt.Errorf("redeeming password reset token: %w", err)
	}
	if !applied {
		return passwordreset.Spent{}, passwordreset.ErrTokenInvalid
	}
	return spent, nil
}

func (s *Store) IsLive(ctx context.Context, tokenHash string) (bool, error) {
	live, err := s.q.PasswordResetTokenIsLive(ctx, tokenHash)
	if err != nil {
		return false, fmt.Errorf("checking password reset token: %w", err)
	}
	return live, nil
}
