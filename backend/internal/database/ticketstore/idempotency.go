package ticketstore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/publiciallc/go-help-desk/backend/internal/database"
	"github.com/publiciallc/go-help-desk/backend/internal/dbgen"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
)

// IdempotencySweepBatch is how many keys one DELETE removes. See
// DeleteExpiredIdempotencyKeys.
const IdempotencySweepBatch = 5000

// ClaimIdempotencyKey writes the claim of a key. false means a row for the
// account, door and key is already there and nothing was written: the INSERT is
// ON CONFLICT DO NOTHING, so a duplicate does not abort the transaction. A claim
// whose conflicting row belongs to a transaction still running waits for it to
// end (Postgres's own unique-index wait), then writes (it rolled back) or does
// not (it committed).
func (s *Store) ClaimIdempotencyKey(ctx context.Context, c ticket.IdempotencyClaim, ticketID uuid.UUID, replyID *uuid.UUID) (bool, error) {
	n, err := s.q.ClaimIdempotencyKey(ctx, dbgen.ClaimIdempotencyKeyParams{
		UserID:      c.UserID,
		Scope:       c.Scope,
		Key:         c.Key,
		RequestHash: c.Hash[:],
		TicketID:    ticketID,
		ReplyID:     database.NullUUID(replyID),
	})
	if err != nil {
		return false, fmt.Errorf("claiming an idempotency key: %w", err)
	}
	return n == 1, nil
}

// GetIdempotencyKey reads the claim of a key. found is false when there is none.
func (s *Store) GetIdempotencyKey(ctx context.Context, userID uuid.UUID, scope, key string) (ticket.IdempotencyRecord, bool, error) {
	row, err := s.q.GetIdempotencyKey(ctx, dbgen.GetIdempotencyKeyParams{UserID: userID, Scope: scope, Key: key})
	if errors.Is(err, sql.ErrNoRows) {
		return ticket.IdempotencyRecord{}, false, nil
	}
	if err != nil {
		return ticket.IdempotencyRecord{}, false, fmt.Errorf("reading an idempotency key: %w", err)
	}
	rec := ticket.IdempotencyRecord{TicketID: row.TicketID, ReplyID: database.UUIDPtr(row.ReplyID)}
	if copy(rec.Hash[:], row.RequestHash) != len(rec.Hash) {
		return ticket.IdempotencyRecord{}, false, fmt.Errorf("reading an idempotency key: the stored hash is %d bytes", len(row.RequestHash))
	}
	return rec, true, nil
}

// DeleteExpiredIdempotencyKeys removes the keys created before cutoff, in
// batches of IdempotencySweepBatch each its own statement, and reports how many.
// A failure part way returns what was removed so far with the error; the next
// sweep carries on.
func (s *Store) DeleteExpiredIdempotencyKeys(ctx context.Context, cutoff time.Time) (int64, error) {
	var total int64
	for {
		n, err := s.q.DeleteExpiredIdempotencyKeys(ctx, dbgen.DeleteExpiredIdempotencyKeysParams{Cutoff: cutoff, Batch: IdempotencySweepBatch})
		total += n
		if err != nil {
			return total, fmt.Errorf("sweeping expired idempotency keys: %w", err)
		}
		if n < IdempotencySweepBatch {
			return total, nil
		}
	}
}

// GetReplyByID reads one reply, with the author's name and the other members
// ListReplies carries beside it.
func (s *Store) GetReplyByID(ctx context.Context, id uuid.UUID) (ticket.Reply, error) {
	r, err := s.q.GetReplyByID(ctx, id)
	if err != nil {
		return ticket.Reply{}, wrapNotFound(err, "reply", id.String())
	}
	return ticket.Reply{
		ID:                r.ID,
		TicketID:          r.TicketID,
		AuthorID:          database.UUIDPtr(r.AuthorID),
		AuthorName:        r.AuthorDisplayName.String,
		Body:              r.Body,
		BodyFormat:        ticket.TextFormat(r.BodyFormat),
		Internal:          r.Internal,
		NotifyCustomer:    r.NotifyCustomer,
		CreatedAt:         r.CreatedAt,
		CCID:              database.UUIDPtr(r.CcID),
		CCEmail:           r.CcEmail.String,
		ByCC:              r.ByCc,
		AuthorIsRequester: r.AuthorIsRequester,
	}, nil
}
