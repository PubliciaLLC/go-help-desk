package ticket

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
)

// The copy's own link, once its row converted to an account (design §2.3).
// POST /me/cc-link trades that revoked link for the ticket it opens, and only
// for the account that the row names.

// ErrCCLinkNotFound is the one answer for every reason a copy link does not
// open a ticket for the caller: unknown, live, expired, another account's, or a
// row the caller no longer holds. The handler answers the generic 404 for it.
var ErrCCLinkNotFound = errors.New("copy link not found")

// CCLink is a revoked copy link as the store reads it: the ticket it was on,
// the copy row it belongs to, and that row's account (invalid while the row is
// email-only, which a revoked link never is after conversion).
type CCLink struct {
	TicketID uuid.UUID
	CCID     uuid.UUID
	UserID   uuid.NullUUID
}

// CCLinkTicket is the ticket a signed-in account opens with its converted link
// raw. The link must be revoked and unexpired, its row must name userID, and
// that row must still be userID's copy on the ticket: a copy removed since, or
// merged into another row, opens nothing. Whether the ticket's switches let a
// copy reach it is the caller's rule, not this one.
func (s *Service) CCLinkTicket(ctx context.Context, raw string, userID uuid.UUID) (Ticket, error) {
	if raw == "" {
		return Ticket{}, ErrCCLinkNotFound
	}
	link, err := s.store.RevokedCCLinkByToken(ctx, auth.HashToken(raw))
	if err != nil {
		return Ticket{}, err
	}
	if !link.UserID.Valid || link.UserID.UUID != userID {
		return Ticket{}, ErrCCLinkNotFound
	}
	own, ok, err := s.store.LinkedCCFor(ctx, link.TicketID, userID)
	if err != nil {
		return Ticket{}, fmt.Errorf("reading the copy link's row: %w", err)
	}
	if !ok || own.ID != link.CCID {
		return Ticket{}, ErrCCLinkNotFound
	}
	t, err := s.store.GetByID(ctx, link.TicketID)
	if err != nil {
		return Ticket{}, fmt.Errorf("reading the copy link's ticket: %w", err)
	}
	return t, nil
}
