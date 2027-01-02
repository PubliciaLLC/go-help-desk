package ticketstore

// TEMPORARY: the search as ListTicketsFiltered answered it, for the test that
// compares it with SearchTickets. Removed with the list's search clause in the
// next commit (#1163).

import (
	"context"
	"time"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
)

// ListSearchOldAt is ListFilteredAt through the old statement.
func (s *Store) ListSearchOldAt(ctx context.Context, f ticket.Filter, now time.Time) ([]ticket.Ticket, error) {
	p, err := s.filterParams(ctx, f, now)
	if err != nil {
		return nil, err
	}
	rows, err := s.q.ListTicketsFiltered(ctx, p)
	if err != nil {
		return nil, err
	}
	out := make([]ticket.Ticket, len(rows))
	for i, r := range rows {
		out[i] = fromRow(ticketRow(r))
	}
	return out, nil
}
