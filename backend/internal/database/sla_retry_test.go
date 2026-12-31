package database_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/outboxstore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/txrunner"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/notification"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/sla"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
)

// attachFails is an SLA layer whose write after a new ticket fails.
type attachFails struct{ *sla.Service }

func (attachFails) AttachPolicy(context.Context, ticket.Ticket) error {
	return errors.New("database is down")
}

// #1054 against real rows: a new ticket whose SLA record cannot be written is
// kept, with one retry row that is not due at once; running it makes the record
// and writes the staff reply that came in between.
func TestSLARetry_ARecordThatCouldNotBeWritten(t *testing.T) {
	f := newChangePriorityFx(t)
	slaSvc := sla.NewService(f.ss, nil)
	svc := ticket.NewService(f.ts, f.ts, notification.Noop{}, f.au,
		txrunner.New(f.db.SQL, []string{notification.ChannelSLA}, nil), attachFails{slaSvc})
	require.NoError(t, svc.LoadSystemStatuses(f.ctx))
	svc.SetSLAEnabled(func(context.Context) bool { return true })

	tk, err := svc.Create(f.ctx, ticket.CreateInput{
		Subject: "no record", Description: "x", DescriptionFormat: ticket.TextFormatPlain,
		SourceChannel: ticket.ChannelWeb, CategoryID: f.tk.CategoryID, ReporterUserID: f.tk.ReporterUserID,
	})
	require.NoError(t, err)
	all, _ := f.recordsOf(t, tk.ID)
	require.Empty(t, all)

	var rows int
	require.NoError(t, f.db.SQL.QueryRow(
		`SELECT count(*) FROM notification_outbox WHERE channel = 'sla' AND event->>'ticket_id' = $1`,
		tk.ID.String()).Scan(&rows))
	require.Equal(t, 1, rows)
	var due bool
	require.NoError(t, f.db.SQL.QueryRow(
		`SELECT available_at <= now() + interval '30 seconds' FROM notification_outbox
		 WHERE channel = 'sla' AND event->>'ticket_id' = $1`, tk.ID.String()).Scan(&due))
	require.False(t, due, "the retry races the immediate write")

	claimed, err := outboxstore.NewWithDB(f.db.SQL).Claim(f.ctx, notification.ChannelSLA, 100, time.Minute)
	require.NoError(t, err)
	for _, r := range claimed {
		require.NotContains(t, string(r.Event), tk.ID.String(), "a delayed row was claimed before its time")
	}

	// An internal note, then a public reply: only the second is a response.
	note := tk.CreatedAt.Add(time.Second)
	reply := tk.CreatedAt.Add(2 * time.Second)
	for _, r := range []ticket.Reply{
		{Internal: true, CreatedAt: note},
		{CreatedAt: reply},
	} {
		r.ID, r.TicketID, r.AuthorID, r.Body, r.BodyFormat = uuid.New(), tk.ID, f.staff.UserID, "r", ticket.TextFormatPlain
		require.NoError(t, f.ts.CreateReply(f.ctx, r))
	}

	require.NoError(t, svc.EnsureSLARecord(f.ctx, tk.ID))
	require.NoError(t, svc.EnsureSLARecord(f.ctx, tk.ID))

	all, current := f.recordsOf(t, tk.ID)
	require.Len(t, all, 1)
	require.Len(t, current, 1)
	require.False(t, current[0].StartedAt.Valid, "no start: the clock runs from the ticket's creation")
	require.True(t, current[0].FirstResponseAt.Valid)
	require.WithinDuration(t, reply, current[0].FirstResponseAt.Time, time.Millisecond)
}
