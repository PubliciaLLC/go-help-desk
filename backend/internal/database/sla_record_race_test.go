package database_test

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/slastore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/txrunner"
	"github.com/publiciallc/go-help-desk/backend/internal/dbgen"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/notification"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/sla"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
)

// The SLA record is written in the ticket's own transaction, against real
// Postgres (#1163): a write waits for a re-match that holds the ticket, and a
// write that fails takes the ticket change with it.

// recordIDOf is the id of the ticket's current record. The SLA store's record
// writes are addressed by it, not by ticket (#623).
func recordIDOf(t *testing.T, ctx context.Context, ss *slastore.Store, ticketID uuid.UUID) uuid.UUID {
	t.Helper()
	rec, err := ss.GetRecord(ctx, ticketID)
	require.NoError(t, err)
	return rec.ID
}

// reMatch is the SQL a re-match runs, left uncommitted: it locks the ticket's
// current record, supersedes it and starts a new one under policyID. A nil
// restartAt is a staff re-match, which carries the old record's facts onto the
// new one and keeps its clock. A restartAt is a reopen: the clock starts there
// and no facts are carried.
func (f *changePriorityFx) reMatch(t *testing.T, ticketID, policyID uuid.UUID, restartAt *time.Time) (tx *sql.Tx, newID uuid.UUID) {
	t.Helper()
	tx, err := f.db.SQL.BeginTx(f.ctx, nil)
	require.NoError(t, err)
	q := dbgen.New(tx)
	cur, err := q.GetCurrentSLARecordForUpdate(f.ctx, ticketID)
	require.NoError(t, err)
	n, err := q.SupersedeSLARecord(f.ctx, dbgen.SupersedeSLARecordParams{ID: cur.ID, SupersededAt: time.Now().UTC()})
	require.NoError(t, err)
	require.EqualValues(t, 1, n)

	newID = uuid.New()
	p := dbgen.InsertSLARecordParams{ID: newID, TicketID: ticketID, PolicyID: policyID}
	if restartAt != nil {
		p.StartedAt = sql.NullTime{Time: *restartAt, Valid: true}
	} else {
		p.StartedAt, p.PausedSecondsAtStart = cur.StartedAt, cur.PausedSecondsAtStart
		p.FirstResponseAt, p.ResolvedAt = cur.FirstResponseAt, cur.ResolvedAt
		p.ResponseBreachedAt, p.ResolutionBreachedAt = cur.ResponseBreachedAt, cur.ResolutionBreachedAt
		p.ResponseElapsedAtMetSeconds, p.ResolutionElapsedAtMetSeconds = cur.ResponseElapsedAtMetSeconds, cur.ResolutionElapsedAtMetSeconds
	}
	require.NoError(t, q.InsertSLARecord(f.ctx, p))
	return tx, newID
}

// reMatchNow is reMatch, committed.
func (f *changePriorityFx) reMatchNow(t *testing.T, ticketID, policyID uuid.UUID, restartAt *time.Time) uuid.UUID {
	t.Helper()
	tx, id := f.reMatch(t, ticketID, policyID, restartAt)
	require.NoError(t, tx.Commit())
	return id
}

// waitBlockedOn returns once some backend is waiting on a lock held by tx. It
// asks Postgres who blocks whom, so a lock wait from an unrelated test sharing
// the database cannot satisfy it.
func (f *changePriorityFx) waitBlockedOn(t *testing.T, tx *sql.Tx) {
	t.Helper()
	var pid int
	require.NoError(t, tx.QueryRowContext(f.ctx, `SELECT pg_backend_pid()`).Scan(&pid))
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		var n int
		require.NoError(t, f.db.SQL.QueryRowContext(f.ctx,
			`SELECT count(*) FROM pg_stat_activity WHERE $1 = ANY(pg_blocking_pids(pid))`, pid).Scan(&n))
		if n > 0 {
			return
		}
		time.Sleep(2 * time.Millisecond) // polling a condition, not ordering the test
	}
	t.Fatal("no write ever queued behind the re-match's lock")
}

// racePolicies returns two policies for the fixture's category: one whose
// response target the ticket (3 hours old) has comfortably not reached, one
// whose target it has long passed. Which one a write is judged against decides
// whether a breach is stamped.
func (f *changePriorityFx) racePolicies(t *testing.T) (lenient, strict sla.Policy) {
	t.Helper()
	mk := func(name string, respMin, resMin int) sla.Policy {
		p := sla.Policy{ID: uuid.New(), Name: name, CategoryID: &f.tk.CategoryID, ResponseTargetMin: respMin, ResolutionTargetMin: resMin}
		require.NoError(t, f.ss.CreatePolicy(f.ctx, p))
		return p
	}
	return mk("race lenient", 6000, 12000), mk("race strict", 10, 20)
}

func (f *changePriorityFx) currentOf(t *testing.T, id uuid.UUID) dbgen.SlaRecord {
	t.Helper()
	_, current := f.recordsOf(t, id)
	require.Len(t, current, 1, "exactly one current record")
	return current[0]
}

// failsAfterWriting is the real SLA service with every write failing after it
// has been made, so a row that survives was not in the ticket's transaction.
type failsAfterWriting struct {
	ticket.SLAService
	err error
}

func (f failsAfterWriting) AttachPolicy(ctx context.Context, tx ticket.SLATx, t ticket.Ticket) error {
	return errors.Join(f.SLAService.AttachPolicy(ctx, tx, t), f.err)
}

func (f failsAfterWriting) RecordFirstResponse(ctx context.Context, tx ticket.SLATx, t ticket.Ticket, at time.Time) error {
	return errors.Join(f.SLAService.RecordFirstResponse(ctx, tx, t, at), f.err)
}

func (f failsAfterWriting) RecordResolved(ctx context.Context, tx ticket.SLATx, t ticket.Ticket, at time.Time) error {
	return errors.Join(f.SLAService.RecordResolved(ctx, tx, t, at), f.err)
}

func (f *changePriorityFx) slaTicketService(t *testing.T, s ticket.SLAService) *ticket.Service {
	t.Helper()
	svc := ticket.NewService(f.ts, f.ts, notification.Noop{}, f.au, txrunner.New(f.db.SQL, nil, nil), s)
	require.NoError(t, svc.LoadSystemStatuses(f.ctx))
	svc.SetSLAEnabled(func(context.Context) bool { return true })
	return svc
}

// A staff reply made while a re-match holds the ticket waits for it, and is
// recorded on the record the re-match started, judged by that record's policy.
func TestSLAInTx_AReplyBehindAReMatchLandsOnTheNewRecord(t *testing.T) {
	f := newChangePriorityFx(t)
	lenient, strict := f.racePolicies(t)
	require.NoError(t, f.ss.CreateRecord(f.ctx, sla.Record{TicketID: f.tk.ID, PolicyID: lenient.ID}))
	svc := f.slaTicketService(t, sla.NewService(f.ss, nil))

	tx, newID := f.reMatch(t, f.tk.ID, strict.ID, nil)
	_, err := dbgen.New(tx).GetTicketByIDForUpdate(f.ctx, f.tk.ID)
	require.NoError(t, err)
	done := make(chan error, 1)
	go func() {
		_, err := svc.AddReply(f.ctx, ticket.ReplyInput{
			TicketID: f.tk.ID, Body: "on it", Format: ticket.TextFormatPlain, Actor: f.staff})
		done <- err
	}()
	f.waitBlockedOn(t, tx)
	require.NoError(t, tx.Commit())
	require.NoError(t, <-done)

	cur := f.currentOf(t, f.tk.ID)
	require.Equal(t, newID, cur.ID)
	require.True(t, cur.FirstResponseAt.Valid)
	require.True(t, cur.ResponseBreachedAt.Valid, "judged against the policy the ticket is under now")
}

func TestSLAInTx_AFailedWriteRollsTheTicketChangeBack(t *testing.T) {
	boom := errors.New("the SLA write failed")

	for name, change := range map[string]func(f *changePriorityFx, svc *ticket.Service) error{
		"staff reply": func(f *changePriorityFx, svc *ticket.Service) error {
			_, err := svc.AddReply(f.ctx, ticket.ReplyInput{
				TicketID: f.tk.ID, Body: "on it", Format: ticket.TextFormatPlain, Actor: f.staff})
			return err
		},
		"resolve": func(f *changePriorityFx, svc *ticket.Service) error {
			_, err := svc.Resolve(f.ctx, f.tk.ID, "done", f.staff)
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := newChangePriorityFx(t)
			require.NoError(t, f.ss.CreateRecord(f.ctx, sla.Record{TicketID: f.tk.ID, PolicyID: f.pol[ticket.PriorityMedium].ID}))
			svc := f.slaTicketService(t, failsAfterWriting{sla.NewService(f.ss, nil), boom})
			before, err := f.ts.GetByID(f.ctx, f.tk.ID)
			require.NoError(t, err)

			require.ErrorIs(t, change(f, svc), boom)

			after, err := f.ts.GetByID(f.ctx, f.tk.ID)
			require.NoError(t, err)
			require.Equal(t, before, after)
			replies, err := f.ts.ListReplies(f.ctx, f.tk.ID)
			require.NoError(t, err)
			require.Empty(t, replies)
			cur := f.currentOf(t, f.tk.ID)
			require.False(t, cur.FirstResponseAt.Valid)
			require.False(t, cur.ResolvedAt.Valid)
		})
	}

	t.Run("create", func(t *testing.T) {
		f := newChangePriorityFx(t)
		svc := f.slaTicketService(t, failsAfterWriting{sla.NewService(f.ss, nil), boom})
		subject := "rolled back " + uuid.NewString()

		_, err := svc.Create(f.ctx, ticket.CreateInput{
			Subject: subject, Description: "x", DescriptionFormat: ticket.TextFormatPlain,
			SourceChannel: ticket.ChannelWeb, CategoryID: f.tk.CategoryID, ReporterUserID: f.tk.ReporterUserID,
		})

		require.ErrorIs(t, err, boom)
		var n int
		require.NoError(t, f.db.SQL.QueryRow(`SELECT count(*) FROM tickets WHERE subject = $1`, subject).Scan(&n))
		require.Zero(t, n)
	})
}
