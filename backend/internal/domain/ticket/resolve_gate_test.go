package ticket_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// Required to resolve (#603, B3). The rule about which fields is the custom
// field package's; the ticket service owns the other half: which moves it is
// asked about. A person's move out of an open status into Resolved or Closed is
// gated. A move between open statuses, Resolved to Closed, a reopen, resolving
// as a duplicate, a follow-up and the auto-close scheduler are not.

var errGate = errors.New(`custom field "Root cause" is required to resolve this ticket`)

// gate wires a resolve gate that refuses with errGate (or lets everything
// through) and records the tickets it was asked about.
func gate(h *harness, refuse bool) *[]ticket.Ticket {
	var asked []ticket.Ticket
	h.svc.SetResolveGate(func(_ context.Context, t ticket.Ticket) error {
		asked = append(asked, t)
		if refuse {
			return errGate
		}
		return nil
	})
	return &asked
}

func staffActor() ticket.Actor { return ticket.Actor{UserID: ptr(uuid.New()), Role: user.RoleStaff} }
func adminActor() ticket.Actor { return ticket.Actor{UserID: ptr(uuid.New()), Role: user.RoleAdmin} }

func TestResolveGate_UpdateStatusIntoResolvedAndClosedFromOpen(t *testing.T) {
	for _, tc := range []struct {
		name   string
		target func(*harness) ticket.Status
		from   func(*harness) ticket.Ticket
		actor  ticket.Actor
	}{
		{"New to Resolved", func(h *harness) ticket.Status { return h.resolvedStatus }, (*harness).seedOpen, staffActor()},
		{"New to Closed", func(h *harness) ticket.Status { return h.closedStatus }, (*harness).seedOpen, adminActor()},
		{"Pending to Resolved", func(h *harness) ticket.Status { return h.resolvedStatus },
			func(h *harness) ticket.Ticket {
				tk := h.seedOpen()
				tk.StatusID = h.pendingStatus.ID
				h.store.seed(tk)
				return tk
			}, staffActor()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			asked := gate(h, true)
			tk := tc.from(h)
			h.store.updates, h.auditStore.entries = 0, nil

			_, err := h.svc.UpdateStatus(context.Background(), tk.ID, tc.target(h).ID, tc.actor)

			require.ErrorIs(t, err, errGate, "the gate's own words reach the caller")
			require.Len(t, *asked, 1)
			require.Equal(t, tk.ID, (*asked)[0].ID)
			stored, _ := h.store.GetByID(context.Background(), tk.ID)
			require.Equal(t, tk.StatusID, stored.StatusID, "the ticket did not move")
			require.Zero(t, h.store.updates, "nothing written")
			require.Empty(t, h.dispatcher.types(), "nothing announced")
			require.Empty(t, h.auditStore.entries, "a refused resolve writes nothing")
		})
	}
}

func TestResolveGate_AllowsWhenNothingIsMissing(t *testing.T) {
	h := newHarness(t)
	asked := gate(h, false)
	tk := h.seedOpen()
	tk.CategoryID = uuid.New()
	h.store.seed(tk)

	got, err := h.svc.UpdateStatus(context.Background(), tk.ID, h.resolvedStatus.ID, staffActor())

	require.NoError(t, err)
	require.Equal(t, h.resolvedStatus.ID, got.StatusID)
	require.Len(t, *asked, 1)
	require.Equal(t, tk.CategoryID, (*asked)[0].CategoryID, "the gate is given the ticket, to find its place by")
}

func TestResolveGate_NoGateWiredIsToday(t *testing.T) {
	h := newHarness(t)
	tk := h.seedOpen()
	_, err := h.svc.UpdateStatus(context.Background(), tk.ID, h.resolvedStatus.ID, staffActor())
	require.NoError(t, err)
}

func TestResolveGate_MovesThatAreNotGated(t *testing.T) {
	ctx := context.Background()
	t.Run("between open statuses", func(t *testing.T) {
		h := newHarness(t)
		asked := gate(h, true)
		tk := h.seedOpen()
		for _, to := range []ticket.Status{h.inProgressStatus, h.pendingStatus, h.newStatus} {
			_, err := h.svc.UpdateStatus(ctx, tk.ID, to.ID, staffActor())
			require.NoError(t, err, to.Name)
		}
		require.Empty(t, *asked)
	})
	t.Run("Resolved to Closed: it was already resolved", func(t *testing.T) {
		h := newHarness(t)
		asked := gate(h, true)
		tk := h.seedResolved(uuid.New())
		_, err := h.svc.UpdateStatus(ctx, tk.ID, h.closedStatus.ID, adminActor())
		require.NoError(t, err)
		require.Empty(t, *asked)
	})
	t.Run("a reopen out of Resolved", func(t *testing.T) {
		h := newHarness(t)
		asked := gate(h, true)
		tk := h.seedResolved(uuid.New())
		_, err := h.svc.UpdateStatus(ctx, tk.ID, h.inProgressStatus.ID, staffActor())
		require.NoError(t, err)
		require.Empty(t, *asked)
	})
	t.Run("a ticket sent the status it is already in", func(t *testing.T) {
		h := newHarness(t)
		asked := gate(h, true)
		tk := h.seedResolved(uuid.New())
		_, err := h.svc.UpdateStatus(ctx, tk.ID, h.resolvedStatus.ID, staffActor())
		require.NoError(t, err)
		require.Empty(t, *asked)
	})
	t.Run("a reopened ticket is open again, and its next resolve is gated", func(t *testing.T) {
		h := newHarness(t)
		asked := gate(h, true)
		tk := h.seedResolved(uuid.New())
		_, err := h.svc.UpdateStatus(ctx, tk.ID, h.inProgressStatus.ID, staffActor())
		require.NoError(t, err)
		_, err = h.svc.UpdateStatus(ctx, tk.ID, h.resolvedStatus.ID, staffActor())
		require.ErrorIs(t, err, errGate)
		require.Len(t, *asked, 1)
	})
}

// A requester never moves a ticket to Resolved or Closed, and is refused as
// ever before the gate is asked: the refusal must not name a field to them.
func TestResolveGate_ARequesterIsRefusedBeforeItIsAsked(t *testing.T) {
	h := newHarness(t)
	asked := gate(h, true)
	tk := h.seedOpen()
	_, err := h.svc.UpdateStatus(context.Background(), tk.ID, h.resolvedStatus.ID, reporterActor(tk))
	require.ErrorIs(t, err, ticket.ErrForbidden)
	require.NotErrorIs(t, err, errGate)
	require.Empty(t, *asked)
}

func TestResolveGate_UpdateIsAllOrNothing(t *testing.T) {
	h := newHarness(t)
	gate(h, true)
	tk := h.seedOpen()
	h.store.updates = 0
	prio := ticket.PriorityHigh
	assignTo := uuid.New()

	_, err := h.svc.Update(context.Background(), tk.ID, ticket.Patch{
		StatusID: &h.resolvedStatus.ID,
		Priority: &prio,
		Assign:   &ticket.Assignment{UserID: &assignTo},
	}, staffActor())

	require.ErrorIs(t, err, errGate)
	stored, _ := h.store.GetByID(context.Background(), tk.ID)
	require.Equal(t, tk.StatusID, stored.StatusID)
	require.Equal(t, tk.Priority, stored.Priority, "the priority in the same request was not applied")
	require.Nil(t, stored.AssigneeUserID, "nor the assignee")
	require.Zero(t, h.store.updates)
	require.Empty(t, h.dispatcher.types())
}

func TestResolveGate_UpdateWithoutAStatusNeverAsks(t *testing.T) {
	h := newHarness(t)
	asked := gate(h, true)
	tk := h.seedOpen()
	prio := ticket.PriorityHigh
	_, err := h.svc.Update(context.Background(), tk.ID, ticket.Patch{Priority: &prio}, staffActor())
	require.NoError(t, err)
	require.Empty(t, *asked)
}

func TestResolveGate_Resolve(t *testing.T) {
	ctx := context.Background()
	t.Run("an open ticket is refused, and nothing is written", func(t *testing.T) {
		h := newHarness(t)
		asked := gate(h, true)
		tk := h.seedOpen()
		h.store.updates = 0
		_, err := h.svc.Resolve(ctx, tk.ID, "done", staffActor())
		require.ErrorIs(t, err, errGate)
		require.Len(t, *asked, 1)
		require.Zero(t, h.store.updates)
		require.Empty(t, h.dispatcher.types())
		require.Zero(t, h.sla.resolutions, "no SLA resolution is recorded for a refused resolve")
	})
	t.Run("it is asked once, with the ticket", func(t *testing.T) {
		h := newHarness(t)
		asked := gate(h, false)
		tk := h.seedOpen()
		got, err := h.svc.Resolve(ctx, tk.ID, "done", staffActor())
		require.NoError(t, err)
		require.Equal(t, h.resolvedStatus.ID, got.StatusID)
		require.Len(t, *asked, 1)
		require.Equal(t, tk.ID, (*asked)[0].ID)
	})
	t.Run("a ticket that is already resolved is re-resolved with new notes, not gated", func(t *testing.T) {
		h := newHarness(t)
		asked := gate(h, true)
		tk := h.seedResolved(uuid.New())
		_, err := h.svc.Resolve(ctx, tk.ID, "better notes", staffActor())
		require.NoError(t, err)
		require.Empty(t, *asked)
	})
	t.Run("a requester is refused as ever, before the gate", func(t *testing.T) {
		h := newHarness(t)
		asked := gate(h, true)
		tk := h.seedOpen()
		_, err := h.svc.Resolve(ctx, tk.ID, "done", reporterActor(tk))
		require.ErrorIs(t, err, ticket.ErrForbidden)
		require.Empty(t, *asked)
	})
}

func TestResolveGate_ResolveAsDuplicateIsNotGated(t *testing.T) {
	h := newHarness(t)
	asked := gate(h, true)
	src, dst := h.seedOpen(), h.seedOpen()
	_, err := resolveAsDuplicateAs(h.svc, context.Background(), src.ID, dst.ID, "", staffActor())
	require.NoError(t, err, "the work lives on the other ticket")
	require.Empty(t, *asked)
}

// Pins CLAUDE.md: the auto-close scheduler has no actor and Close does not
// consult the transition rules. It does not consult this gate either; CloseAs,
// a person's close, does (TestResolveGate_CloseAs).
func TestResolveGate_CloseAndAutoCloseAreNotGated(t *testing.T) {
	ctx := context.Background()
	t.Run("Close from an open status", func(t *testing.T) {
		h := newHarness(t)
		asked := gate(h, true)
		tk := h.seedOpen()
		require.NoError(t, h.svc.Close(ctx, tk.ID, adminActor()))
		require.Empty(t, *asked)
	})
	t.Run("AutoClose", func(t *testing.T) {
		h := newHarness(t)
		asked := gate(h, true)
		h.seedResolved(uuid.New())
		n, err := h.svc.AutoClose(ctx, 0, 10)
		require.NoError(t, err)
		require.Equal(t, 1, n)
		require.Empty(t, *asked)
	})
}

// A person's close is a person's move out of an open status (#603): CloseAs asks
// the gate, as UpdateStatus into Closed does, and a refusal writes nothing.
func TestResolveGate_CloseAs(t *testing.T) {
	ctx := context.Background()
	t.Run("an open ticket is refused and does not move", func(t *testing.T) {
		h := newHarness(t)
		asked := gate(h, true)
		tk := h.seedOpen()
		h.store.updates, h.auditStore.entries = 0, nil

		err := h.svc.CloseAs(ctx, tk.ID, adminActor())

		require.ErrorIs(t, err, errGate)
		require.Len(t, *asked, 1)
		stored, _ := h.store.GetByID(ctx, tk.ID)
		require.Equal(t, tk.StatusID, stored.StatusID)
		require.Zero(t, h.store.updates)
		require.Empty(t, h.auditStore.entries)
		require.Empty(t, h.dispatcher.types())
	})
	t.Run("an open ticket closes when nothing is missing", func(t *testing.T) {
		h := newHarness(t)
		asked := gate(h, false)
		tk := h.seedOpen()

		require.NoError(t, h.svc.CloseAs(ctx, tk.ID, adminActor()))

		require.Len(t, *asked, 1)
		stored, _ := h.store.GetByID(ctx, tk.ID)
		require.Equal(t, h.closedStatus.ID, stored.StatusID)
	})
	t.Run("a resolved ticket is not asked: it was resolved", func(t *testing.T) {
		h := newHarness(t)
		asked := gate(h, true)
		tk := h.seedResolved(uuid.New())

		require.NoError(t, h.svc.CloseAs(ctx, tk.ID, adminActor()))

		require.Empty(t, *asked)
	})
}

func TestResolveGate_ReopenIsNotGated(t *testing.T) {
	h := newHarness(t)
	asked := gate(h, true)
	h.policy = ticket.ReopenPolicyAdmin
	tk := h.seedClosed()
	_, err := h.svc.Reopen(context.Background(), tk.ID, h.newStatus.ID, adminActor())
	require.NoError(t, err)
	require.Empty(t, *asked)
}
