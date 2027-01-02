package ticket_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/viewer"
)

// The SLA record is written in the ticket's own transaction (#1163), so a write
// that fails takes the change with it: the ticket, its replies, history, audit
// entries and notifications are all as they were.
func TestSLAWriteFailure_RollsTheTicketChangeBack(t *testing.T) {
	staffID := uuid.New()
	staff := ticket.Actor{UserID: &staffID, Role: user.RoleAdmin}
	ctx := context.Background()
	boom := errors.New("the SLA write failed")

	for _, tc := range []struct {
		name string
		do   func(h *harness, id, other uuid.UUID) error
	}{
		{"create", func(h *harness, _, _ uuid.UUID) error {
			_, err := h.svc.Create(ctx, ticket.CreateInput{DescriptionFormat: ticket.TextFormatPlain,
				SourceChannel: ticket.ChannelWeb, Subject: "S", Description: "d", ReporterUserID: &staffID})
			return err
		}},
		{"staff reply", func(h *harness, id, _ uuid.UUID) error {
			_, err := h.svc.AddReply(ctx, ticket.ReplyInput{TicketID: id, Body: "hello",
				Format: ticket.TextFormatPlain, NotifyCustomer: true, Actor: staff,
				ReopenWindowDays: 7, ReopenTargetStatusID: h.newStatus.ID})
			return err
		}},
		{"status change", func(h *harness, id, _ uuid.UUID) error {
			_, err := h.svc.UpdateStatus(ctx, id, h.resolvedStatus.ID, staff)
			return err
		}},
		{"patch", func(h *harness, id, _ uuid.UUID) error {
			_, err := h.svc.Update(ctx, id, ticket.Patch{StatusID: &h.resolvedStatus.ID}, staff)
			return err
		}},
		{"resolve", func(h *harness, id, _ uuid.UUID) error {
			_, err := h.svc.Resolve(ctx, id, "done", staff)
			return err
		}},
		{"resolve as duplicate", func(h *harness, id, other uuid.UUID) error {
			_, err := h.svc.ResolveAsDuplicate(ctx, viewer.Viewer{Kind: viewer.Admin, UserID: staffID},
				id, other, "", staff)
			return err
		}},
		{"close", func(h *harness, id, _ uuid.UUID) error {
			return h.svc.Close(ctx, id, staff)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			id, other := h.seedOpen().ID, h.seedOpen().ID
			before := h.store.tickets[id]
			tickets := len(h.store.tickets)
			audits := len(h.auditStore.entries)
			h.sla.err = boom

			require.ErrorIs(t, tc.do(h, id, other), boom)

			require.Len(t, h.store.tickets, tickets)
			require.Equal(t, before, h.store.tickets[id])
			require.Empty(t, h.store.replies[id])
			require.Len(t, h.auditStore.entries, audits)
			require.Empty(t, h.dispatcher.events)
		})
	}
}
