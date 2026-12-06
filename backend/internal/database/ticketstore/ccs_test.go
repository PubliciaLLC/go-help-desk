package ticketstore_test

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/categorystore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/ticketstore"
	"github.com/publiciallc/go-help-desk/backend/internal/dbgen"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/category"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

// ccFlags is what a CC row may be: the two monotone flags (§2.7a).
type ccFlags struct{ canReply, staff bool }

// ccRow is a row as the store is given it. A staff add (staff=true) is
// added_by staff; a requester add is added_by requester, which must be able
// to write, so it is always can_reply.
func ccRow(ticketID uuid.UUID, email string, f ccFlags) ticketstore.CC {
	by := "requester"
	if f.staff {
		by = "staff"
	}
	return ticketstore.CC{ID: uuid.New(), TicketID: ticketID, Email: email,
		AddedBy: by, CanReply: f.canReply, StaffGrant: f.staff}
}

// newCCTicket creates a guest-submitted ticket for the CC and token tests. A
// ticket needs a reporter or a guest address (ticket_reporter_or_guest), and
// the store does not otherwise care which.
func newCCTicket(t *testing.T, q *dbgen.Queries) (*ticketstore.Store, ticket.Ticket) {
	t.Helper()
	ctx := context.Background()
	ts := ticketstore.New(q)
	cat := category.Category{ID: uuid.New(), Name: "CC " + uuid.NewString()[:8], SortOrder: 1, Active: true}
	require.NoError(t, categorystore.New(q).CreateCategory(ctx, cat))
	st, err := ts.GetStatusByName(ctx, ticket.StatusNameNew)
	require.NoError(t, err)
	guest := "guest-" + uuid.NewString()[:8] + "@example.test"
	tk := ticket.Ticket{DescriptionFormat: ticket.TextFormatPlain, SourceChannel: ticket.ChannelWeb,
		ID: uuid.New(), TrackingNumber: ticket.TrackingNumber("CC-" + uuid.NewString()[:8]),
		Subject: "CC", Description: "CC", CategoryID: cat.ID, Priority: ticket.PriorityLow,
		StatusID: st.ID, GuestEmail: &guest, GuestName: "Ada",
		CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
	}
	require.NoError(t, ts.Create(ctx, tk))
	return ts, tk
}

func flagsOf(t *testing.T, ts *ticketstore.Store, ticketID uuid.UUID, email string) ccFlags {
	t.Helper()
	rows, err := ts.ListCCs(context.Background(), ticketID)
	require.NoError(t, err)
	for _, r := range rows {
		if r.Email == email {
			return ccFlags{canReply: r.CanReply, staff: r.StaffGrant}
		}
	}
	t.Fatalf("no CC row for %s", email)
	return ccFlags{}
}

func TestCCStore_UpsertNeverLowers(t *testing.T) {
	cases := []struct {
		name          string
		first, second ccFlags
		want          ccFlags
	}{
		{
			name:  "a staff add raises a read-only CC to reply",
			first: ccFlags{canReply: false, staff: true}, second: ccFlags{canReply: true, staff: true},
			want: ccFlags{canReply: true, staff: true},
		},
		{
			name:  "an unticked staff re-add never lowers a reply right",
			first: ccFlags{canReply: true, staff: true}, second: ccFlags{canReply: false, staff: true},
			want: ccFlags{canReply: true, staff: true},
		},
		{
			name:  "a staff add never clears a requester's reply right",
			first: ccFlags{canReply: true, staff: false}, second: ccFlags{canReply: false, staff: true},
			want: ccFlags{canReply: true, staff: true},
		},
		{
			name:  "re-adding a read-only CC unticked changes nothing",
			first: ccFlags{canReply: false, staff: true}, second: ccFlags{canReply: false, staff: true},
			want: ccFlags{canReply: false, staff: true},
		},
		{
			name:  "a requester re-add never clears a staff grant",
			first: ccFlags{canReply: true, staff: true}, second: ccFlags{canReply: true, staff: false},
			want: ccFlags{canReply: true, staff: true},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			db, closeDB := testutil.NewIsolatedDB(t)
			t.Cleanup(closeDB)
			ctx := context.Background()
			ts, tk := newCCTicket(t, db.Queries)
			const email = "cc@example.test"

			_, err := ts.UpsertCC(ctx, ccRow(tk.ID, email, tc.first))
			require.NoError(t, err)
			_, err = ts.UpsertCC(ctx, ccRow(tk.ID, email, tc.second))
			require.NoError(t, err)

			require.Equal(t, tc.want, flagsOf(t, ts, tk.ID, email))
		})
	}
}

func TestCCStore_UpsertReportsChange(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	t.Cleanup(closeDB)
	ctx := context.Background()
	ts, tk := newCCTicket(t, db.Queries)
	const email = "cc@example.test"

	steps := []struct {
		name  string
		add   ccFlags
		going bool // whether the add changes anything
	}{
		{"first add inserts", ccFlags{canReply: false, staff: true}, true},
		{"the same add again changes nothing", ccFlags{canReply: false, staff: true}, false},
		{"ticking the box raises can_reply", ccFlags{canReply: true, staff: true}, true},
		{"the same ticked add again changes nothing", ccFlags{canReply: true, staff: true}, false},
		{"an unticked add after a ticked one changes nothing", ccFlags{canReply: false, staff: true}, false},
	}
	for _, s := range steps {
		changed, err := ts.UpsertCC(ctx, ccRow(tk.ID, email, s.add))
		require.NoError(t, err, s.name)
		require.Equal(t, s.going, changed, s.name)
	}

	rows, err := ts.ListCCs(ctx, tk.ID)
	require.NoError(t, err)
	require.Len(t, rows, 1, "one address is one row")
}

// The last slot. Two adds that both read the count before either inserts
// would both take it, one over the cap. The count runs under the ticket row
// lock, as the add path does, so exactly one of the racing adds may win.
func TestCCStore_LastSlotUnderConcurrency(t *testing.T) {
	const capacity = 2
	errFull := errors.New("cap reached")
	for round := range 5 {
		db, closeDB := testutil.NewIsolatedDB(t)
		ctx := context.Background()
		ts, tk := newCCTicket(t, db.Queries)
		_, err := ts.UpsertCC(ctx, ccRow(tk.ID, "first@example.test", ccFlags{canReply: true}))
		require.NoError(t, err)

		const racers = 8
		var (
			wg   sync.WaitGroup
			wins atomic.Int32
			gate = make(chan struct{})
		)
		for i := range racers {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-gate
				err := func() error {
					tx, err := db.SQL.BeginTx(ctx, nil)
					if err != nil {
						return err
					}
					defer func() { _ = tx.Rollback() }()
					txs := ticketstore.New(db.Queries.WithTx(tx))
					if _, err := txs.GetByIDForUpdate(ctx, tk.ID); err != nil {
						return err
					}
					n, err := txs.CountCCs(ctx, tk.ID)
					if err != nil {
						return err
					}
					if n >= capacity {
						return errFull
					}
					if _, err := txs.UpsertCC(ctx, ccRow(tk.ID, "racer"+uuid.NewString()[:8]+"@example.test", ccFlags{canReply: true})); err != nil {
						return err
					}
					return tx.Commit()
				}()
				switch {
				case err == nil:
					wins.Add(1)
				case errors.Is(err, errFull):
				default:
					t.Errorf("round %d, racer %d: %v", round, i, err)
				}
			}()
		}
		close(gate)
		wg.Wait()

		require.EqualValues(t, 1, wins.Load(), "round %d: one add takes the last slot", round)
		n, err := ts.CountCCs(ctx, tk.ID)
		require.NoError(t, err)
		require.Equal(t, capacity, n, "round %d", round)
		closeDB()
	}
}

func TestCCStore_ListDeleteAndOptOut(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	t.Cleanup(closeDB)
	ctx := context.Background()
	ts, tk := newCCTicket(t, db.Queries)

	keep := ccRow(tk.ID, "keep@example.test", ccFlags{canReply: true})
	drop := ccRow(tk.ID, "drop@example.test", ccFlags{canReply: true})
	_, err := ts.UpsertCC(ctx, keep)
	require.NoError(t, err)
	_, err = ts.UpsertCC(ctx, drop)
	require.NoError(t, err)

	removed, err := ts.DeleteCC(ctx, tk.ID, drop.ID)
	require.NoError(t, err)
	require.True(t, removed)
	removed, err = ts.DeleteCC(ctx, tk.ID, drop.ID)
	require.NoError(t, err)
	require.False(t, removed, "a second delete finds nothing")

	rows, err := ts.ListCCs(ctx, tk.ID)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Equal(t, keep.Email, rows[0].Email)

	out, err := ts.IsCCOptedOut(ctx, tk.ID, drop.Email)
	require.NoError(t, err)
	require.False(t, out)
	require.NoError(t, ts.AddCCOptOut(ctx, tk.ID, drop.Email))
	require.NoError(t, ts.AddCCOptOut(ctx, tk.ID, drop.Email), "a second opt-out is a no-op")
	out, err = ts.IsCCOptedOut(ctx, tk.ID, drop.Email)
	require.NoError(t, err)
	require.True(t, out)
}

// A CC's link is a guest token with cc_id set. Rotation is per principal.

func TestGuestToken_RotatingTheGuestsLinkLeavesCCLinks(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	t.Cleanup(closeDB)
	ctx := context.Background()
	ts, tk := newCCTicket(t, db.Queries)
	cc := ccRow(tk.ID, "cc@example.test", ccFlags{canReply: true})
	_, err := ts.UpsertCC(ctx, cc)
	require.NoError(t, err)
	exp := time.Now().Add(time.Hour)

	require.NoError(t, ts.CreateGuestToken(ctx, uuid.New(), tk.ID, "guest-old", exp))
	require.NoError(t, ts.CreateCCGuestToken(ctx, uuid.New(), tk.ID, cc.ID, "cc-link", exp))

	require.NoError(t, ts.DeleteGuestTokensForTicket(ctx, tk.ID))

	_, _, err = ts.TicketAndCCByGuestToken(ctx, "guest-old")
	require.ErrorIs(t, err, ticket.ErrGuestTokenNotFound, "the guest's rotated link is dead")
	_, got, err := ts.TicketAndCCByGuestToken(ctx, "cc-link")
	require.NoError(t, err, "the CC's link survives the guest's rotation")
	require.Equal(t, uuid.NullUUID{UUID: cc.ID, Valid: true}, got)
}

func TestGuestToken_RotatingACCLinkLeavesTheGuestsAndOtherCCs(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	t.Cleanup(closeDB)
	ctx := context.Background()
	ts, tk := newCCTicket(t, db.Queries)
	a := ccRow(tk.ID, "a@example.test", ccFlags{canReply: true})
	b := ccRow(tk.ID, "b@example.test", ccFlags{canReply: true})
	for _, c := range []ticketstore.CC{a, b} {
		_, err := ts.UpsertCC(ctx, c)
		require.NoError(t, err)
	}
	exp := time.Now().Add(time.Hour)
	require.NoError(t, ts.CreateGuestToken(ctx, uuid.New(), tk.ID, "guest", exp))
	require.NoError(t, ts.CreateCCGuestToken(ctx, uuid.New(), tk.ID, a.ID, "a-old", exp))
	require.NoError(t, ts.CreateCCGuestToken(ctx, uuid.New(), tk.ID, b.ID, "b-link", exp))

	require.NoError(t, ts.DeleteCCGuestTokens(ctx, a.ID))

	_, _, err := ts.TicketAndCCByGuestToken(ctx, "a-old")
	require.ErrorIs(t, err, ticket.ErrGuestTokenNotFound, "a's rotated link is dead")
	_, _, err = ts.TicketAndCCByGuestToken(ctx, "guest")
	require.NoError(t, err, "the guest's link is untouched")
	_, _, err = ts.TicketAndCCByGuestToken(ctx, "b-link")
	require.NoError(t, err, "another CC's link is untouched")
}

func TestGuestToken_ARevokedTokenResolvesToNothing(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	t.Cleanup(closeDB)
	ctx := context.Background()
	ts, tk := newCCTicket(t, db.Queries)
	cc := ccRow(tk.ID, "cc@example.test", ccFlags{canReply: true})
	_, err := ts.UpsertCC(ctx, cc)
	require.NoError(t, err)
	exp := time.Now().Add(time.Hour)
	require.NoError(t, ts.CreateCCGuestToken(ctx, uuid.New(), tk.ID, cc.ID, "revoked", exp))
	require.NoError(t, ts.CreateCCGuestToken(ctx, uuid.New(), tk.ID, cc.ID, "live", exp))

	res, err := db.SQL.ExecContext(ctx, `UPDATE guest_access_tokens SET revoked_at = now() WHERE token_hash = 'revoked'`)
	require.NoError(t, err)
	n, err := res.RowsAffected()
	require.NoError(t, err)
	require.EqualValues(t, 1, n)

	_, _, err = ts.TicketAndCCByGuestToken(ctx, "revoked")
	require.ErrorIs(t, err, ticket.ErrGuestTokenNotFound, "a revoked token answers as a missing one")
	_, _, err = ts.TicketAndCCByGuestToken(ctx, "live")
	require.NoError(t, err, "the other token of the same CC still resolves")
}

func TestGuestToken_SweepDeletesRevokedPastExpiry(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	t.Cleanup(closeDB)
	ctx := context.Background()
	ts, tk := newCCTicket(t, db.Queries)
	cc := ccRow(tk.ID, "cc@example.test", ccFlags{canReply: true})
	_, err := ts.UpsertCC(ctx, cc)
	require.NoError(t, err)
	future := time.Now().Add(time.Hour)
	past := time.Date(1970, 1, 1, 0, 0, 0, 0, time.UTC)
	require.NoError(t, ts.CreateCCGuestToken(ctx, uuid.New(), tk.ID, cc.ID, "old-revoked", past))
	require.NoError(t, ts.CreateCCGuestToken(ctx, uuid.New(), tk.ID, cc.ID, "new-revoked", future))
	_, err = db.SQL.ExecContext(ctx, `UPDATE guest_access_tokens SET revoked_at = now() WHERE token_hash IN ('old-revoked', 'new-revoked')`)
	require.NoError(t, err)

	n, err := ts.DeleteExpiredGuestTokens(ctx)
	require.NoError(t, err)
	require.EqualValues(t, 1, n, "only the revoked token past its expiry goes")

	var left int
	require.NoError(t, db.SQL.QueryRowContext(ctx,
		`SELECT count(*) FROM guest_access_tokens WHERE token_hash = 'new-revoked'`).Scan(&left))
	require.Equal(t, 1, left)
}
