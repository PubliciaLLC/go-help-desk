package ticket_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/notification"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/viewer"
)

// hangUpAtomic is a client that disconnects as its change commits.
type hangUpAtomic struct {
	ticket.Atomic
	hangUp context.CancelFunc
}

func (a hangUpAtomic) InTx(ctx context.Context, fn func(ticket.Store, audit.Store, *notification.Changes) error) error {
	err := a.Atomic.InTx(ctx, fn)
	a.hangUp()
	return err
}

// ctxSLA answers as the database does: a cancelled context writes nothing.
type ctxSLA struct{ wrote []string }

func (s *ctxSLA) write(ctx context.Context, what string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.wrote = append(s.wrote, what)
	return nil
}

func (s *ctxSLA) AttachPolicy(ctx context.Context, _ ticket.Ticket) error {
	return s.write(ctx, "attached")
}

func (s *ctxSLA) RecordFirstResponse(ctx context.Context, _ ticket.Ticket, _ time.Time) error {
	return s.write(ctx, "first response")
}

func (s *ctxSLA) RecordResolved(ctx context.Context, _ ticket.Ticket, _ time.Time) error {
	return s.write(ctx, "resolved")
}

// The SLA is written after the commit. The client hanging up in between must not
// decide whether it is: a ticket would have no SLA, or report a false breach.
func TestSLA_IsRecordedWhenTheClientHangsUpAfterTheCommit(t *testing.T) {
	staffID := uuid.New()
	staff := ticket.Actor{UserID: &staffID, Role: user.RoleAdmin}
	for _, tc := range []struct {
		name string
		do   func(ctx context.Context, h *harness, svc *ticket.Service) error
		want string
	}{
		{"create", func(ctx context.Context, _ *harness, svc *ticket.Service) error {
			_, err := svc.Create(ctx, ticket.CreateInput{DescriptionFormat: ticket.TextFormatPlain,
				SourceChannel: ticket.ChannelWeb, Subject: "S", Description: "d", ReporterUserID: &staffID})
			return err
		}, "attached"},
		{"staff reply", func(ctx context.Context, h *harness, svc *ticket.Service) error {
			_, err := svc.AddReply(ctx, ticket.ReplyInput{
				TicketID:             h.seedOpen().ID,
				Body:                 "hello",
				Format:               ticket.TextFormatPlain,
				NotifyCustomer:       true,
				Actor:                staff,
				ReopenWindowDays:     7,
				ReopenTargetStatusID: h.newStatus.ID,
			})
			return err
		}, "first response"},
		{"status change", func(ctx context.Context, h *harness, svc *ticket.Service) error {
			_, err := svc.UpdateStatus(ctx, h.seedOpen().ID, h.resolvedStatus.ID, staff)
			return err
		}, "resolved"},
		{"resolve", func(ctx context.Context, h *harness, svc *ticket.Service) error {
			_, err := svc.Resolve(ctx, h.seedOpen().ID, "done", staff)
			return err
		}, "resolved"},
		{"resolve as duplicate", func(ctx context.Context, h *harness, svc *ticket.Service) error {
			_, err := svc.ResolveAsDuplicate(ctx, viewer.Viewer{Kind: viewer.Admin, UserID: staffID},
				h.seedOpen().ID, h.seedOpen().ID, "", staff)
			return err
		}, "resolved"},
		{"close", func(ctx context.Context, h *harness, svc *ticket.Service) error {
			return svc.Close(ctx, h.seedOpen().ID, staff)
		}, "resolved"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			ctx, hangUp := context.WithCancel(context.Background())
			defer hangUp()
			sla := &ctxSLA{}
			svc := ticket.NewService(h.store, h.statuses, h.dispatcher, h.auditStore, hangUpAtomic{h.atomic, hangUp}, sla)
			require.NoError(t, svc.LoadSystemStatuses(context.Background()))

			require.NoError(t, tc.do(ctx, h, svc))
			require.Error(t, ctx.Err(), "the client is gone")
			require.Equal(t, []string{tc.want}, sla.wrote)
		})
	}
}
