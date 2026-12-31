package ticket_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
)

// retryHarness is a priority harness with an SLA service wired, and a ticket
// whose record was never attached.
func retryHarness(t *testing.T) (*prioHarness, ticket.Ticket) {
	t.Helper()
	h := newPrioHarness(t)
	return h, h.seedMedium()
}

func (h *prioHarness) staffReply(tk ticket.Ticket, at time.Time) {
	author := uuid.New()
	h.store.replies[tk.ID] = append(h.store.replies[tk.ID],
		ticket.Reply{ID: uuid.New(), TicketID: tk.ID, AuthorID: &author, CreatedAt: at})
}

func TestEnsureSLARecord_AttachesTheMissingRecordOnce(t *testing.T) {
	ctx := context.Background()
	h, tk := retryHarness(t)

	require.NoError(t, h.svc.EnsureSLARecord(ctx, tk.ID))
	require.NoError(t, h.svc.EnsureSLARecord(ctx, tk.ID))

	require.Len(t, h.store.slaRecords, 1)
	require.Equal(t, h.medium, h.store.slaRecords[0].policyID)
	require.Nil(t, h.store.slaRecords[0].startedAt, "no start: the clock runs from the ticket's creation")
	require.Zero(t, h.sla.firstResponses)
	require.Zero(t, h.sla.resolutions)
}

func TestEnsureSLARecord_LeavesARecordThatIsThere(t *testing.T) {
	h, tk := retryHarness(t)
	h.store.seedSLARecord(tk.ID, h.high, nil, 0, ticket.SLAFacts{})
	before := h.store.slaRecords[0]

	require.NoError(t, h.svc.EnsureSLARecord(context.Background(), tk.ID))

	require.Len(t, h.store.slaRecords, 1)
	require.Equal(t, before, h.store.slaRecords[0])
}

func TestEnsureSLARecord_WritesWhatALateRecordMissed(t *testing.T) {
	h, _ := retryHarness(t)
	tk := h.seedFinished("resolved", ticket.PriorityMedium)
	h.staffReply(tk, tk.CreatedAt.Add(time.Minute))

	require.NoError(t, h.svc.EnsureSLARecord(context.Background(), tk.ID))

	require.Len(t, h.store.slaRecords, 1)
	require.Equal(t, 1, h.sla.firstResponses)
	require.Equal(t, 1, h.sla.resolutions)
	require.Equal(t, *tk.ResolvedAt, h.sla.lastResolvedAt)
}

// A reopen starts a new record; a reply from before it is not that record's.
func TestEnsureSLARecord_AReplyFromBeforeAReopenDoesNotCount(t *testing.T) {
	h, tk := retryHarness(t)
	reopened := time.Now().Add(-time.Minute)
	h.store.seedSLARecord(tk.ID, h.medium, &reopened, 0, ticket.SLAFacts{})
	h.staffReply(tk, reopened.Add(-time.Minute))

	require.NoError(t, h.svc.EnsureSLARecord(context.Background(), tk.ID))
	require.Zero(t, h.sla.firstResponses)
}

func TestEnsureSLARecord_NothingToDo(t *testing.T) {
	ctx := context.Background()
	t.Run("the ticket is gone", func(t *testing.T) {
		h, _ := retryHarness(t)
		h.store.errGetByID = ticket.ErrNotFound // as the real store says it
		require.NoError(t, h.svc.EnsureSLARecord(ctx, uuid.New()))
		require.Empty(t, h.store.slaRecords)
	})
	t.Run("no policy matches", func(t *testing.T) {
		h, tk := retryHarness(t)
		h.store.slaPolicies = nil
		require.NoError(t, h.svc.EnsureSLARecord(ctx, tk.ID))
		require.Empty(t, h.store.slaRecords)
	})
}

// Each failure is returned, so the outbox tries the whole run again.
func TestEnsureSLARecord_ReturnsFailures(t *testing.T) {
	ctx := context.Background()
	t.Run("the switch reads as off", func(t *testing.T) {
		h, tk := retryHarness(t)
		h.svc.SetSLAEnabled(func(context.Context) bool { return false })
		require.Error(t, h.svc.EnsureSLARecord(ctx, tk.ID))
		require.Empty(t, h.store.slaRecords)
	})
	t.Run("recording the reply", func(t *testing.T) {
		h, tk := retryHarness(t)
		h.staffReply(tk, time.Now())
		h.sla.err = errStoreDown
		require.ErrorIs(t, h.svc.EnsureSLARecord(ctx, tk.ID), errStoreDown)
	})
}
