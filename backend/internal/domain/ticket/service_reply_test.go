package ticket_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/notification"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// harness wires a Service over the in-memory doubles and returns them so a test
// can inject failures and inspect what was written.
type harness struct {
	svc        *ticket.Service
	store      *fakeStore
	statuses   *fakeStatusStore
	dispatcher *fakeDispatcher
	auditStore *fakeAuditStore
	atomic     *fakeAtomic
	sla        *fakeSLA

	// policy is the closed_reopen_policy the service reads at request time
	// (#349). Empty is the default, off. A test changes it between calls, or
	// from inside a store hook, to show it is read when it is used.
	policy string

	newStatus        ticket.Status
	resolvedStatus   ticket.Status
	closedStatus     ticket.Status
	pendingStatus    ticket.Status // custom status named "Pending" — pauses SLA
	inProgressStatus ticket.Status // an ordinary custom status that does not
}

func newHarness(t *testing.T) *harness {
	t.Helper()

	newSt := ticket.Status{ID: uuid.New(), Name: ticket.StatusNameNew, Kind: ticket.StatusKindSystem, Active: true}
	resolvedSt := ticket.Status{ID: uuid.New(), Name: ticket.StatusNameResolved, Kind: ticket.StatusKindSystem, Active: true}
	closedSt := ticket.Status{ID: uuid.New(), Name: ticket.StatusNameClosed, Kind: ticket.StatusKindSystem, Active: true}
	pendingSt := ticket.Status{ID: uuid.New(), Name: ticket.StatusNamePending, Kind: ticket.StatusKindCustom, Active: true}
	inProgressSt := ticket.Status{ID: uuid.New(), Name: "In Progress", Kind: ticket.StatusKindCustom, Active: true}

	statuses := &fakeStatusStore{
		byName: map[string]ticket.Status{
			ticket.StatusNameNew:      newSt,
			ticket.StatusNameResolved: resolvedSt,
			ticket.StatusNameClosed:   closedSt,
			ticket.StatusNamePending:  pendingSt,
			"In Progress":             inProgressSt,
		},
		counts: make(map[uuid.UUID]int64),
	}

	h := &harness{
		store:            newFakeStore(),
		statuses:         statuses,
		dispatcher:       &fakeDispatcher{},
		auditStore:       &fakeAuditStore{},
		sla:              &fakeSLA{},
		newStatus:        newSt,
		resolvedStatus:   resolvedSt,
		closedStatus:     closedSt,
		pendingStatus:    pendingSt,
		inProgressStatus: inProgressSt,
	}
	h.atomic = &fakeAtomic{store: h.store, audit: h.auditStore, sink: h.dispatcher}
	h.svc = ticket.NewService(h.store, statuses, h.dispatcher, h.auditStore, h.atomic, h.sla)
	require.NoError(t, h.svc.LoadSystemStatuses(context.Background()))
	h.dispatcher.sendTime = h.svc.IssueGuestLink
	h.svc.SetClosedReopenPolicy(func(context.Context) string { return h.policy })
	return h
}

// seedResolved plants a ticket sitting in Resolved, recently enough that a user
// reply falls inside the reopen window.
func (h *harness) seedResolved(reporterID uuid.UUID) ticket.Ticket {
	resolvedAt := time.Now().Add(-24 * time.Hour)
	t := ticket.Ticket{DescriptionFormat: ticket.TextFormatPlain, SourceChannel: ticket.ChannelWeb,
		ID:             uuid.New(),
		TrackingNumber: "HD-000001",
		Subject:        "Printer offline",
		Priority:       ticket.PriorityMedium, // a real ticket always has one; a reopen raises it
		ReporterUserID: &reporterID,
		StatusID:       h.resolvedStatus.ID,
		ResolvedAt:     &resolvedAt,
		CreatedAt:      time.Now().Add(-48 * time.Hour),
		UpdatedAt:      resolvedAt,
	}
	h.store.seed(t)
	return t
}

// TestAddReply_ReopenPersistFailureIsNotAnnounced pins the most damaging half
// of the discarded-error problem.
//
// On the auto-reopen path the service assigns the new status, calls
// store.Update, and then — regardless of whether that write succeeded —
// records a status-history entry and dispatches a TicketReopened notification.
// The write result is discarded with `_ =`.
//
// So when the update fails, the ticket stays Resolved while the system tells
// everyone it was reopened: a history entry for a transition that did not
// happen, and an email to the reporter about it. The stored state and the
// story told about the stored state disagree, permanently and silently.
//
// Announcing a state change must be conditional on having persisted it.
func TestAddReply_ReopenPersistFailureIsNotAnnounced(t *testing.T) {
	h := newHarness(t)
	reporter := uuid.New()
	seeded := h.seedResolved(reporter)

	h.store.errUpdate = errStoreDown

	_, err := h.svc.AddReply(context.Background(), ticket.ReplyInput{
		TicketID:             seeded.ID,
		Body:                 "It is broken again",
		Format:               ticket.TextFormatPlain,
		NotifyCustomer:       true,
		ReporterEmail:        "reporter@example.com",
		Actor:                ticket.Actor{UserID: &reporter, Role: user.RoleUser},
		ReopenWindowDays:     30,
		ReopenTargetStatusID: h.newStatus.ID,
	})

	require.Error(t, err, "a failed status write must surface, not be discarded")
	require.ErrorIs(t, err, errStoreDown)

	require.NotContains(t, h.dispatcher.types(), notification.EventTicketReopened,
		"no reopen notification may be sent when the reopen was not persisted")

	require.Equal(t, 0, h.store.historyCreates,
		"no status-history entry may be written for a transition that failed")

	stored, getErr := h.store.GetByID(context.Background(), seeded.ID)
	require.NoError(t, getErr)
	require.Equal(t, h.resolvedStatus.ID, stored.StatusID,
		"the ticket must remain in its stored status")
}

// TestAddReply_SLAFailureDoesNotLoseTheReply is the other side of the same
// coin. RecordFirstResponse is genuinely ancillary — a metric, not the user's
// intent — so an SLA outage must not fail a reply that is already persisted.
//
// It pins the boundary the fix must respect: the previous test demands that a
// failed write stop the operation, and this one demands that this particular
// failure does not. Getting that distinction wrong in either direction is a bug.
func TestAddReply_SLAFailureDoesNotLoseTheReply(t *testing.T) {
	h := newHarness(t)
	reporter := uuid.New()
	agent := uuid.New()

	seeded := ticket.Ticket{DescriptionFormat: ticket.TextFormatPlain, SourceChannel: ticket.ChannelWeb,
		ID:             uuid.New(),
		TrackingNumber: "HD-000002",
		Subject:        "Mouse not working",
		ReporterUserID: &reporter,
		StatusID:       h.newStatus.ID,
		CreatedAt:      time.Now().Add(-time.Hour),
		UpdatedAt:      time.Now().Add(-time.Hour),
	}
	h.store.seed(seeded)

	h.sla.err = errStoreDown

	reply, err := h.svc.AddReply(context.Background(), ticket.ReplyInput{
		TicketID:             seeded.ID,
		Body:                 "Have you tried a new battery?",
		Format:               ticket.TextFormatPlain,
		NotifyCustomer:       true,
		ReporterEmail:        "reporter@example.com",
		Actor:                ticket.Actor{UserID: &agent, Role: user.RoleStaff},
		ReopenWindowDays:     30,
		ReopenTargetStatusID: h.newStatus.ID,
	})

	require.NoError(t, err, "an SLA metric failure must not fail the reply")
	require.NotEmpty(t, reply.ID)
	require.Equal(t, 1, h.store.replyCreates, "the reply must still be persisted")
}

// TestAddReply_SucceedsAndReopens is the positive control: with every double
// healthy, the reopen path persists the status, writes exactly one history
// entry, and dispatches the reopen event. Without this, the test above could
// pass for the wrong reason — by the reopen never running at all.
//
// It also pins #326's second gap: a reply-triggered reopen wrote a
// status-history entry but no audit entry, so /history and /audit could
// disagree about whether the ticket was still open. Every other lifecycle
// change writes an audit entry in the same transaction as its status-history
// one (the explicit POST /reopen path did too, until #349 removed reopening a
// Closed ticket, leaving this reply-reopen from Resolved as the only reopen);
// this path must do the same.
func TestAddReply_SucceedsAndReopens(t *testing.T) {
	h := newHarness(t)
	reporter := uuid.New()
	seeded := h.seedResolved(reporter)

	reply, err := h.svc.AddReply(context.Background(), ticket.ReplyInput{
		TicketID:             seeded.ID,
		Body:                 "Still broken",
		Format:               ticket.TextFormatPlain,
		NotifyCustomer:       true,
		ReporterEmail:        "reporter@example.com",
		Actor:                ticket.Actor{UserID: &reporter, Role: user.RoleUser},
		ReopenWindowDays:     30,
		ReopenTargetStatusID: h.newStatus.ID,
	})

	require.NoError(t, err)
	require.NotEmpty(t, reply.ID)

	stored, err := h.store.GetByID(context.Background(), seeded.ID)
	require.NoError(t, err)
	require.Equal(t, h.newStatus.ID, stored.StatusID, "the ticket must be reopened")
	require.Nil(t, stored.ResolvedAt, "reopening must clear the resolved timestamp")

	require.Equal(t, 1, h.store.historyCreates, "exactly one history entry")
	require.Contains(t, h.dispatcher.types(), notification.EventTicketReopened)

	// The reply itself, the reopen, then the first-reopen bump (#464). The SLA
	// is off in this harness, so no sla_restarted. The exact list, in order.
	var actions []string
	for _, e := range h.auditStore.entries {
		actions = append(actions, e.Action)
	}
	require.Equal(t, []string{"reply_added", "reopened", "priority_changed"}, actions,
		"a reply-triggered reopen must write an audit entry, the same as an explicit reopen does")
}

// TestAddReply_InternalNoteNeverNotifiesCustomer pins an existing rule that the
// reply path enforces and nothing covered.
func TestAddReply_InternalNoteNeverNotifiesCustomer(t *testing.T) {
	h := newHarness(t)
	reporter := uuid.New()
	agent := uuid.New()

	seeded := ticket.Ticket{DescriptionFormat: ticket.TextFormatPlain, SourceChannel: ticket.ChannelWeb,
		ID:             uuid.New(),
		TrackingNumber: "HD-000003",
		Subject:        "Cannot print",
		ReporterUserID: &reporter,
		StatusID:       h.newStatus.ID,
		CreatedAt:      time.Now().Add(-time.Hour),
		UpdatedAt:      time.Now().Add(-time.Hour),
	}
	h.store.seed(seeded)

	// notifyCustomer is requested, but the note is internal.
	reply, err := h.svc.AddReply(context.Background(), ticket.ReplyInput{
		TicketID:             seeded.ID,
		Body:                 "Reporter is mistaken, see ticket 12",
		Format:               ticket.TextFormatPlain,
		Internal:             true,
		NotifyCustomer:       true,
		ReporterEmail:        "reporter@example.com",
		Actor:                ticket.Actor{UserID: &agent, Role: user.RoleStaff},
		ReopenWindowDays:     30,
		ReopenTargetStatusID: h.newStatus.ID,
	})

	require.NoError(t, err)
	require.True(t, reply.Internal)
	require.False(t, reply.NotifyCustomer,
		"an internal note must never be flagged for customer notification")
}

// statusNamed returns a seeded status by name, failing loudly on a typo rather
// than silently returning a zero Status.
func (h *harness) statusNamed(name string) ticket.Status {
	st, ok := h.statuses.byName[name]
	if !ok {
		panic("no seeded status named " + name)
	}
	return st
}

// seedOpen plants a ticket in New.
func (h *harness) seedOpen() ticket.Ticket {
	reporter := uuid.New()
	t := ticket.Ticket{DescriptionFormat: ticket.TextFormatPlain, SourceChannel: ticket.ChannelWeb,
		ID:             uuid.New(),
		TrackingNumber: "HD-000100",
		Subject:        "Open ticket",
		Priority:       ticket.PriorityMedium, // a real ticket always has one; a reopen raises it
		ReporterUserID: &reporter,
		StatusID:       h.newStatus.ID,
		CreatedAt:      time.Now().Add(-2 * time.Hour),
		UpdatedAt:      time.Now().Add(-2 * time.Hour),
	}
	h.store.seed(t)
	return t
}

// seedClosed plants a ticket in Closed, with the timestamps a real close leaves.
func (h *harness) seedClosed() ticket.Ticket {
	reporter := uuid.New()
	closedAt := time.Now().Add(-time.Hour)
	t := ticket.Ticket{DescriptionFormat: ticket.TextFormatPlain, SourceChannel: ticket.ChannelWeb,
		ID:             uuid.New(),
		TrackingNumber: "HD-000101",
		Subject:        "Closed ticket",
		Priority:       ticket.PriorityMedium, // a real ticket always has one; a reopen raises it
		ReporterUserID: &reporter,
		StatusID:       h.closedStatus.ID,
		ResolvedAt:     &closedAt,
		ClosedAt:       &closedAt,
		CreatedAt:      time.Now().Add(-4 * time.Hour),
		UpdatedAt:      closedAt,
	}
	h.store.seed(t)
	return t
}
