package ticket_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
)

// seedResolvedBacklog seeds n Resolved tickets past the reopen window. Each
// second of resolved_at is shared by three tickets, so the order the listing
// pages through has ties, as a bulk resolve produces.
func seedResolvedBacklog(h *harness, n int) []uuid.UUID {
	base := time.Now().Add(-30 * 24 * time.Hour)
	ids := make([]uuid.UUID, n)
	for i := range ids {
		resolvedAt := base.Add(time.Duration(i/3) * time.Second)
		tk := ticket.Ticket{DescriptionFormat: ticket.TextFormatPlain, SourceChannel: ticket.ChannelWeb,
			ID:             uuid.New(),
			TrackingNumber: ticket.TrackingNumber(fmt.Sprintf("HD-%06d", i+1)),
			Subject:        "Backlog",
			StatusID:       h.resolvedStatus.ID,
			ResolvedAt:     &resolvedAt,
			CreatedAt:      base.Add(-24 * time.Hour),
			UpdatedAt:      resolvedAt,
		}
		h.store.seed(tk)
		ids[i] = tk.ID
	}
	return ids
}

// One call closes every ticket past the window, however many there are. A
// fixed count per call left a backlog to be worked off five minutes at a time,
// so 10,000 Resolved tickets took 100 minutes to close.
func TestAutoClose_ClosesTheWholeBacklogInOneCall(t *testing.T) {
	h := newHarness(t)
	const n = 1203 // more than two pages of 500, and not a multiple of 3 or 500
	ids := seedResolvedBacklog(h, n)

	closed, err := h.svc.AutoClose(context.Background(), 7)

	require.NoError(t, err)
	require.Equal(t, n, closed)
	for _, id := range ids {
		require.Equal(t, h.closedStatus.ID, h.store.tickets[id].StatusID, "ticket %s was left Resolved", id)
	}
	require.Len(t, h.dispatcher.events, n, "each close announces itself once")
}

// A ticket that cannot be closed must not hold the sweep: the others are still
// closed, and the call ends instead of listing the same row again. The listing
// moves past what it has seen, so a row that stays Resolved is not a loop.
func TestAutoClose_ATicketThatCannotCloseDoesNotStopTheRest(t *testing.T) {
	h := newHarness(t)
	ids := seedResolvedBacklog(h, 1200)
	h.auditStore.failOnCall = 2 // the second close's audit write fails; the others succeed

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	closed, err := h.svc.AutoClose(ctx, 7)

	require.NoError(t, ctx.Err(), "the call must end on its own")
	require.Error(t, err, "the ticket that failed is reported")
	require.Equal(t, 1199, closed, "every other ticket is closed")
	open := 0
	for _, id := range ids {
		if h.store.tickets[id].StatusID == h.resolvedStatus.ID {
			open++
		}
	}
	require.Equal(t, 1, open, "exactly the ticket that failed is still Resolved")
}

// The listing is a keyset page: after a cursor, in (resolved_at, id) order,
// with ties broken by id. Pages that follow one another return every row once.
func TestListResolvedBefore_PagesByCursorWithoutRepeatsOrGaps(t *testing.T) {
	h := newHarness(t)
	const n = 20
	seedResolvedBacklog(h, n)

	var got []ticket.Ticket
	var cur ticket.ResolvedCursor
	for {
		page, err := h.store.ListResolvedBefore(context.Background(), time.Now(), h.resolvedStatus.ID, cur, 7)
		require.NoError(t, err)
		got = append(got, page...)
		if len(page) < 7 {
			break
		}
		last := page[len(page)-1]
		cur = ticket.ResolvedCursor{ResolvedAt: *last.ResolvedAt, ID: last.ID}
	}

	require.Len(t, got, n)
	seen := map[uuid.UUID]bool{}
	for i, tk := range got {
		require.False(t, seen[tk.ID], "ticket %s listed twice", tk.ID)
		seen[tk.ID] = true
		if i > 0 {
			prev := got[i-1]
			require.False(t, tk.ResolvedAt.Before(*prev.ResolvedAt), "not in resolved_at order at %d", i)
		}
	}
}
