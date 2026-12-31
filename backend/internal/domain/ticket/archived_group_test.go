package ticket_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// An archived group (S-4) cannot be newly picked: a ticket assignment naming it
// is refused. The group the ticket already holds is not a new pick, so the
// "Assign to me" body, which re-sends it, still works.

func TestAssign_RefusesAnArchivedGroupAsANewPick(t *testing.T) {
	h := newHarness(t)
	held, archived := uuid.New(), uuid.New()
	seeded := h.seedOpen()
	seeded.AssigneeGroupID = &held
	h.store.seed(seeded)
	h.store.archivedGroups = map[uuid.UUID]bool{archived: true}
	actor := uuid.New()

	_, err := h.svc.Assign(context.Background(), seeded.ID, nil, &archived,
		ticket.Actor{UserID: &actor, Role: user.RoleStaff})
	require.ErrorIs(t, err, ticket.ErrValidation)

	stored, err := h.store.GetByID(context.Background(), seeded.ID)
	require.NoError(t, err)
	require.Equal(t, &held, stored.AssigneeGroupID, "nothing was written")
	require.Empty(t, h.dispatcher.events)
	require.Empty(t, h.auditStore.entries)
}

func TestAssign_KeepsTheArchivedGroupTheTicketAlreadyHas(t *testing.T) {
	h := newHarness(t)
	group, colleague := uuid.New(), uuid.New()
	seeded := h.seedOpen()
	seeded.AssigneeGroupID = &group
	h.store.seed(seeded)
	h.store.archivedGroups = map[uuid.UUID]bool{group: true}
	actor := uuid.New()

	got, err := h.svc.Assign(context.Background(), seeded.ID, &colleague, &group,
		ticket.Actor{UserID: &actor, Role: user.RoleStaff})
	require.NoError(t, err)
	require.Equal(t, &group, got.AssigneeGroupID, "the group the ticket holds is kept")
	require.Equal(t, &colleague, got.AssigneeUserID)
}

func TestAssign_ClearingAnArchivedGroupIsAllowed(t *testing.T) {
	h := newHarness(t)
	group := uuid.New()
	seeded := h.seedOpen()
	seeded.AssigneeGroupID = &group
	h.store.seed(seeded)
	h.store.archivedGroups = map[uuid.UUID]bool{group: true}
	actor := uuid.New()

	got, err := h.svc.Assign(context.Background(), seeded.ID, nil, nil,
		ticket.Actor{UserID: &actor, Role: user.RoleStaff})
	require.NoError(t, err)
	require.Nil(t, got.AssigneeGroupID)
}

func TestCreate_RoutingSkipsAnArchivedCandidate(t *testing.T) {
	h := newHarness(t)
	archived, colleague := uuid.New(), uuid.New()
	h.store.archivedGroups = map[uuid.UUID]bool{archived: true}

	tk, err := h.svc.Create(context.Background(), ticket.CreateInput{DescriptionFormat: ticket.TextFormatPlain, SourceChannel: ticket.ChannelWeb,
		Subject: "s", Description: "d", CategoryID: uuid.New(), ReporterUserID: ptr(uuid.New()),
		AutoAssign: []ticket.Assignment{{GroupID: &archived}, {UserID: &colleague}},
	})
	require.NoError(t, err)

	stored, err := h.store.GetByID(context.Background(), tk.ID)
	require.NoError(t, err)
	require.Nil(t, stored.AssigneeGroupID, "the archived group is not the one routed to")
	require.Equal(t, &colleague, stored.AssigneeUserID)
}

func TestValidateAssignment_UsesTheTicketsCurrentGroup(t *testing.T) {
	h := newHarness(t)
	held, other := uuid.New(), uuid.New()
	seeded := h.seedOpen()
	seeded.AssigneeGroupID = &held
	h.store.seed(seeded)
	h.store.archivedGroups = map[uuid.UUID]bool{held: true, other: true}

	require.NoError(t, h.svc.ValidateAssignment(context.Background(), seeded.ID, nil, &held),
		"the group the ticket holds is not a new pick")
	require.ErrorIs(t, h.svc.ValidateAssignment(context.Background(), seeded.ID, nil, &other), ticket.ErrValidation)
}
