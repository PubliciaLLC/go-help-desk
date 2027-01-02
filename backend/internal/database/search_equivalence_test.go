package database_test

// SearchTickets must answer what the search clause of ListTicketsFiltered
// answered: the same tickets in the same order, for every caller, filter, sort
// and page (#1163). Temporary: it goes with the clause.

import (
	"context"
	"io"
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/ticketstore"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/viewer"
	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

func TestSearch_SameAsTheOldStatement(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	defer closeDB()
	ctx := context.Background()
	seedSearchBench(t, db, 2000, 10000, io.Discard)
	exec := func(q string, args ...any) {
		_, err := db.SQL.ExecContext(ctx, q, args...)
		require.NoError(t, err, q)
	}
	// What the seed leaves plain, so that every filter has something to find:
	// copies, guests, reopened tickets, channels and holders.
	exec(`INSERT INTO ticket_ccs (id, ticket_id, email, user_id, added_by, can_reply, staff_grant)
		SELECT gen_random_uuid(), id, 'r0@x.test', $1, 'requester', true, false FROM tickets
		WHERE abs(hashtext(id::text)) % 7 = 0 AND reporter_user_id <> $1`, benchRequester)
	exec(`UPDATE tickets SET reporter_user_id = NULL, guest_email = 'guest@y.test', guest_name = 'Gail Guest'
		WHERE abs(hashtext(id::text)) % 11 = 0`)
	exec(`UPDATE tickets SET source_channel = 'phone' WHERE abs(hashtext(id::text)) % 5 = 0`)
	exec(`UPDATE tickets SET last_reopened_at = created_at + interval '1 hour', reopen_count = 1 WHERE abs(hashtext(id::text)) % 13 = 0`)
	exec(`UPDATE tickets SET assignee_user_id = $1 WHERE abs(hashtext(id::text)) % 17 = 0`, benchStaff)
	exec(`ANALYZE`)

	ids := func(q string) []uuid.UUID {
		rows, err := db.SQL.QueryContext(ctx, q)
		require.NoError(t, err)
		defer rows.Close()
		var out []uuid.UUID
		for rows.Next() {
			var id uuid.UUID
			require.NoError(t, rows.Scan(&id))
			out = append(out, id)
		}
		require.NoError(t, rows.Err())
		return out
	}
	statuses := ids(`SELECT id FROM statuses ORDER BY name`)
	cats := ids(`SELECT id FROM categories ORDER BY name`)
	types := ids(`SELECT id FROM types ORDER BY name`)
	groups := ids(`SELECT id FROM groups ORDER BY name`)

	terms := []string{"???", "a printer", "GHD-2023-0000001", "GHD-2023-000019", "2023", "7", "x@", "printer", "PRINTER  error!", "nosuchword"}
	for _, term := range benchTerms {
		terms = append(terms, term.q)
	}
	sorts := []ticket.SortKey{"", ticket.SortNumber, ticket.SortSubject, ticket.SortStatus,
		ticket.SortPriority, ticket.SortSLA, ticket.SortCreated, ticket.SortUpdated}

	r := rand.New(rand.NewPCG(1163, 2))
	chance := func(n int) bool { return r.IntN(n) == 0 }
	pick := func(ids []uuid.UUID) *uuid.UUID { id := ids[r.IntN(len(ids))]; return &id }
	now := time.Now()
	ts := ticketstore.NewWithDB(db.Queries, db.SQL).WithReplyLimits(ticketstore.DefaultReplyCap, time.Minute).WithListTimeout(time.Minute)
	capped := ts.WithReplyLimits(3, time.Minute)

	const cases = 3000
	var nonEmpty, withCopies, scoped int
	for n := range cases {
		c := benchCallers[r.IntN(len(benchCallers))]
		f := ticket.Filter{
			ActorID: c.actor, Visibility: c.vis, IncludeInternal: c.internal,
			Query: terms[r.IntN(len(terms))], SearchReplies: !chance(3),
			Sort: sorts[r.IntN(len(sorts))], Limit: 1 + r.IntN(60),
		}
		if chance(3) {
			f.Order = []ticket.SortOrder{ticket.OrderAsc, ticket.OrderDesc}[r.IntN(2)]
		}
		if chance(4) {
			f.Offset = r.IntN(40)
		}
		if c.vis == ticket.VisibilityReporter && chance(2) {
			f.Copies = []viewer.CopyReach{viewer.CopyReachAccountTickets, viewer.CopyReachAll}[r.IntN(2)]
			f.Relation = []ticket.Relation{ticket.RelationAll, ticket.RelationCC}[r.IntN(2)]
		}
		if chance(8) {
			f.Queue = []ticket.Queue{ticket.QueueMine, ticket.QueueAssignedToMe, ticket.QueueMyGroups, ticket.QueueUnassigned}[r.IntN(4)]
		}
		// At most a few filters, so that most cases find something.
		filters := []func(){
			func() { f.StatusIDs = []uuid.UUID{*pick(statuses), *pick(statuses)} },
			func() { f.ExcludeClosed = true },
			func() { f.Priorities = []ticket.Priority{ticket.PriorityHigh, ticket.PriorityLow} },
			func() { f.CategoryID = pick(cats) },
			func() { f.TypeID = pick(types) },
			func() { f.AssigneeUserID = &benchStaff },
			func() { f.AssigneeGroupID = pick(groups) },
			func() { f.HeldBy = []ticket.HeldBy{ticket.HeldNobody, ticket.HeldMe, ticket.HeldOthers}[r.IntN(3)] },
			func() { f.AwaitingReply = true },
			func() { at := now.Add(-48 * time.Hour); f.ReopenedAfter = &at },
			func() { f.ReporterID = &benchRequester },
			func() { f.Requester = []string{"Gail", "r0@x", "Requester 1"}[r.IntN(3)] },
			func() { at := now.Add(-48 * time.Hour); f.CreatedAfter = &at },
			func() { at := now.Add(-48 * time.Hour); f.UpdatedBefore = &at },
			func() { f.SourceChannels = []ticket.SourceChannel{ticket.SourceChannel("phone")} },
			func() { f.SLA = []ticket.SLAState{ticket.SLABreached, ticket.SLAAtRisk}[r.IntN(2)] },
		}
		for range []int{0, 0, 1, 1, 2}[r.IntN(5)] {
			filters[r.IntN(len(filters))]()
		}
		store := ts
		if chance(5) {
			store = capped
		}

		old, err := store.ListSearchOldAt(ctx, f, now)
		require.NoError(t, err, "case %d: %+v", n, f)
		got, err := store.ListFilteredAt(ctx, f, now)
		require.NoError(t, err, "case %d: %+v", n, f)
		require.Equal(t, ticketIDs(old), ticketIDs(got), "case %d: %+v", n, f)
		if len(old) > 0 {
			nonEmpty++
			if f.Relation != "" {
				withCopies++
			}
			if c.vis == ticket.VisibilityScoped {
				scoped++
			}
		}
	}
	require.Greater(t, nonEmpty, cases/3, "too few cases found anything to prove much")
	require.Greater(t, withCopies, 30)
	require.Greater(t, scoped, 200)
}

func ticketIDs(ts []ticket.Ticket) []uuid.UUID {
	out := []uuid.UUID{}
	for _, t := range ts {
		out = append(out, t.ID)
	}
	return slices.Clip(out)
}
