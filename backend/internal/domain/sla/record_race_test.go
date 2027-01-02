package sla_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/sla"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
)

// RecordFirstResponse and RecordResolved never put a reading from before a
// restart on the new clock (D17). They run in the ticket's transaction under its
// row lock (#1163), so no re-match can land between their read and their write.
// The sweep reads outside a transaction and still can lose that race.

// reMatchingStore runs onPolicyRead on every GetPolicy, which the service calls
// between reading the record and writing it, and counts the reads.
type reMatchingStore struct {
	*fakeSLAStore
	onPolicyRead func(read int)
	recordReads  int
}

func (s *reMatchingStore) GetRecord(ctx context.Context, id uuid.UUID) (sla.Record, error) {
	s.recordReads++
	return s.fakeSLAStore.GetRecord(ctx, id)
}

func (s *reMatchingStore) GetPolicy(ctx context.Context, id uuid.UUID) (sla.Policy, error) {
	p, err := s.fakeSLAStore.GetPolicy(ctx, id) // the read the service asked for, before the re-match
	if s.onPolicyRead != nil {
		s.onPolicyRead(s.recordReads)
	}
	return p, err
}

// replaceRecord is a re-match: the ticket's record is superseded and a new one,
// with a new id, takes its place. A nil restartAt keeps the clock and the
// facts, as a staff re-match does; a restartAt is a reopen: a new clock and
// no facts.
func replaceRecord(store *fakeSLAStore, ticketID, policyID uuid.UUID, restartAt *time.Time) sla.Record {
	next := sla.Record{ID: uuid.New(), TicketID: ticketID, PolicyID: policyID}
	if restartAt == nil {
		old := store.records[ticketID]
		next.StartedAt, next.PausedSecondsAtStart = old.StartedAt, old.PausedSecondsAtStart
		next.FirstResponseAt, next.ResolvedAt = old.FirstResponseAt, old.ResolvedAt
	} else {
		next.StartedAt = restartAt
	}
	store.records[ticketID] = next
	return next
}

// raceWrite is one of the two writes, with the reading of its fact and its
// breach stamp off a record.
type raceWrite struct {
	name   string
	run    func(*sla.Service, ticket.SLATx, ticket.Ticket, time.Time) error
	fact   func(sla.Record) *time.Time
	breach func(sla.Record) *time.Time
	calls  func(*fakeSLAStore) int
}

var raceWrites = []raceWrite{
	{
		name: "RecordFirstResponse",
		run: func(s *sla.Service, tx ticket.SLATx, t ticket.Ticket, at time.Time) error {
			return s.RecordFirstResponse(context.Background(), tx, t, at)
		},
		fact:   func(r sla.Record) *time.Time { return r.FirstResponseAt },
		breach: func(r sla.Record) *time.Time { return r.ResponseBreachedAt },
		calls:  func(f *fakeSLAStore) int { return f.setFirstResponseCalls },
	},
	{
		name: "RecordResolved",
		run: func(s *sla.Service, tx ticket.SLATx, t ticket.Ticket, at time.Time) error {
			return s.RecordResolved(context.Background(), tx, t, at)
		},
		fact:   func(r sla.Record) *time.Time { return r.ResolvedAt },
		breach: func(r sla.Record) *time.Time { return r.ResolutionBreachedAt },
		calls:  func(f *fakeSLAStore) int { return f.setResolvedAndFirstResponseCalls },
	},
}

// raceFixture is a ticket three hours old with a record under a policy it is
// nowhere near breaching, and a second, strict policy a re-match can move it to.
func raceFixture(t *testing.T) (store *reMatchingStore, tk ticket.Ticket, lenient, strict sla.Policy, at time.Time) {
	t.Helper()
	store = &reMatchingStore{fakeSLAStore: newFakeSLAStore()}
	lenient = sla.Policy{ID: uuid.New(), ResponseTargetMin: 6000, ResolutionTargetMin: 12000}
	strict = sla.Policy{ID: uuid.New(), ResponseTargetMin: 10, ResolutionTargetMin: 20}
	store.policies[lenient.ID], store.policies[strict.ID] = lenient, strict
	at = time.Now().Truncate(time.Millisecond)
	tk = ticket.Ticket{ID: uuid.New(), CreatedAt: at.Add(-3 * time.Hour)}
	store.records[tk.ID] = sla.Record{ID: uuid.New(), TicketID: tk.ID, PolicyID: lenient.ID}
	return store, tk, lenient, strict, at
}

// A restart that happened after the instant: nothing is written.
func TestRecordWrite_AReadingFromBeforeTheRecordStartedIsNeverWritten(t *testing.T) {
	for _, w := range raceWrites {
		t.Run(w.name, func(t *testing.T) {
			store, tk, _, _, at := raceFixture(t)
			started := at.Add(time.Second)
			rec := store.records[tk.ID]
			rec.StartedAt = &started
			store.records[tk.ID] = rec

			require.NoError(t, w.run(sla.NewService(store, nil), txOf(store), tk, at))

			require.Zero(t, w.calls(store.fakeSLAStore))
			require.Nil(t, w.fact(store.records[tk.ID]))
		})
	}
}

// An instant equal to the record's start is on the new clock: a reply stamped
// the same instant the clock started is not "before" it.
func TestRecordWrite_AReadingAtTheRecordStartCounts(t *testing.T) {
	for _, w := range raceWrites {
		t.Run(w.name, func(t *testing.T) {
			store, tk, _, _, at := raceFixture(t)
			rec := store.records[tk.ID]
			rec.StartedAt = &at
			store.records[tk.ID] = rec

			require.NoError(t, w.run(sla.NewService(store, nil), txOf(store), tk, at))

			require.NotNil(t, w.fact(store.records[tk.ID]))
		})
	}
}

// The sweep's stamp is addressed to the record it evaluated too: a record
// superseded between the read and the stamp is skipped, not an error, and not
// counted as a stamp. The next sweep pass evaluates whatever replaced it.
func TestSweepBreaches_ARecordSupersededBeforeTheStampIsSkipped(t *testing.T) {
	store, tk, _, strict, at := raceFixture(t)
	rec := store.records[tk.ID]
	rec.PolicyID = strict.ID // already breached at three hours
	store.records[tk.ID] = rec
	restart := at.Add(time.Second)
	store.onPolicyRead = func(int) { replaceRecord(store.fakeSLAStore, tk.ID, strict.ID, &restart) }
	store.candidates = []uuid.UUID{tk.ID}
	tickets := newFakeTickets()
	tickets.tickets[tk.ID] = tk

	res, err := sla.NewService(store, sweepAtomic(store.fakeSLAStore, tickets)).SweepBreaches(context.Background(), tickets, at, true)

	require.NoError(t, err)
	require.Equal(t, sla.SweepResult{Evaluated: 1, Stamped: 0}, res)
	cur := store.records[tk.ID]
	require.Nil(t, cur.ResponseBreachedAt)
	require.Nil(t, cur.ResolutionBreachedAt)
}
