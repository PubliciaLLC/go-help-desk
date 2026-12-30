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

// A staff add clears an opt-out, and says whether there was one to clear. The
// answer is what the audit trail of the add reads, so a second clear is false.
func TestCCStore_ClearOptOutReportsWhatWasThere(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	t.Cleanup(closeDB)
	ctx := context.Background()
	ts, tk := newCCTicket(t, db.Queries)
	const email = "back@example.test"

	cleared, err := ts.ClearCCOptOut(ctx, tk.ID, email)
	require.NoError(t, err)
	require.False(t, cleared, "no opt-out to clear")

	require.NoError(t, ts.AddCCOptOut(ctx, tk.ID, email))
	cleared, err = ts.ClearCCOptOut(ctx, tk.ID, email)
	require.NoError(t, err)
	require.True(t, cleared)
	out, err := ts.IsCCOptedOut(ctx, tk.ID, email)
	require.NoError(t, err)
	require.False(t, out, "the opt-out is gone")
	cleared, err = ts.ClearCCOptOut(ctx, tk.ID, email)
	require.NoError(t, err)
	require.False(t, cleared, "clearing twice finds nothing")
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

	require.NoError(t, ts.DeleteGuestTokensForTicket(ctx, tk.ID, time.Time{}))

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

	require.NoError(t, ts.DeleteCCGuestTokens(ctx, a.ID, time.Time{}))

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

// The requester's add cannot raise a row: it is an insert, and an address that
// is already on the ticket changes nothing.
func TestCCStore_RequesterInsertNeverRaisesAnExistingRow(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	t.Cleanup(closeDB)
	ctx := context.Background()
	ts, tk := newCCTicket(t, db.Queries)
	const email = "cc@example.test"

	staff := ccRow(tk.ID, email, ccFlags{canReply: false, staff: true})
	_, err := ts.UpsertCC(ctx, staff)
	require.NoError(t, err)

	requester := ccRow(tk.ID, email, ccFlags{canReply: true, staff: false})
	changed, err := ts.InsertCC(ctx, requester)
	require.NoError(t, err)
	require.False(t, changed, "a requester re-add of a staff read-only CC changes nothing")
	require.Equal(t, ccFlags{canReply: false, staff: true}, flagsOf(t, ts, tk.ID, email))

	fresh := ccRow(tk.ID, "new@example.test", ccFlags{canReply: true})
	changed, err = ts.InsertCC(ctx, fresh)
	require.NoError(t, err)
	require.True(t, changed, "a new address is inserted")
}

// An account already linked on the ticket under one address is already there
// under another. The requester's add changes nothing and does not fail: the
// unique index on the linked account is a second reason the row is present,
// and it must not surface as an error (the requester would get a 500).
func TestCCStore_InsertCCLinkedAccountUnderNewAddressIsAlreadyThere(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	t.Cleanup(closeDB)
	ctx := context.Background()
	ts, tk := newCCTicket(t, db.Queries)
	user := uuid.New()
	_, err := db.SQL.ExecContext(ctx, `INSERT INTO users (id, email, display_name, role) VALUES ($1, $2, 'U', 'user')`,
		user, "u-"+user.String()+"@example.test")
	require.NoError(t, err)

	old := ccRow(tk.ID, "old@example.test", ccFlags{canReply: true})
	old.UserID = uuid.NullUUID{UUID: user, Valid: true}
	changed, err := ts.InsertCC(ctx, old)
	require.NoError(t, err)
	require.True(t, changed)

	moved := ccRow(tk.ID, "new@example.test", ccFlags{canReply: true})
	moved.UserID = uuid.NullUUID{UUID: user, Valid: true}
	changed, err = ts.InsertCC(ctx, moved)
	require.NoError(t, err, "a linked account under a new address is not a constraint error")
	require.False(t, changed, "the account is already on the ticket")

	rows, err := ts.ListCCs(ctx, tk.ID)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Equal(t, "old@example.test", rows[0].Email, "the existing row is unchanged")
}

// The upsert fills the row once. A later add, even with an account in hand,
// never links the row or rewrites who added it (conversion trust, O1 and O7).
// The re-add must raise a flag for the SET list to run: a no-op re-add would
// pass even if the SET list relinked the row.
func TestCCStore_ReAddNeverRelinksOrRewritesWho(t *testing.T) {
	cases := []struct {
		name         string
		first, again ccFlags
		wantChanged  bool
	}{
		{
			name:  "a raising staff re-add does not link or rewrite who",
			first: ccFlags{canReply: false, staff: true}, again: ccFlags{canReply: true, staff: true},
			wantChanged: true,
		},
		{
			name:  "a no-op re-add does not link or rewrite who",
			first: ccFlags{canReply: true, staff: false}, again: ccFlags{canReply: true, staff: false},
			wantChanged: false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			db, closeDB := testutil.NewIsolatedDB(t)
			t.Cleanup(closeDB)
			ctx := context.Background()
			ts, tk := newCCTicket(t, db.Queries)
			const email = "relink@example.test"
			adder := uuid.New()
			other := uuid.New()
			for _, id := range []uuid.UUID{adder, other} {
				_, err := db.SQL.ExecContext(ctx, `INSERT INTO users (id, email, display_name, role) VALUES ($1, $2, 'U', 'user')`,
					id, "u-"+id.String()+"@example.test")
				require.NoError(t, err)
			}

			first := ccRow(tk.ID, email, tc.first)
			first.AddedByUserID = uuid.NullUUID{UUID: adder, Valid: true}
			_, err := ts.UpsertCC(ctx, first)
			require.NoError(t, err)

			again := ccRow(tk.ID, email, tc.again)
			again.UserID = uuid.NullUUID{UUID: other, Valid: true}
			again.AddedByUserID = uuid.NullUUID{UUID: other, Valid: true}
			changed, err := ts.UpsertCC(ctx, again)
			require.NoError(t, err)
			require.Equal(t, tc.wantChanged, changed)

			rows, err := ts.ListCCs(ctx, tk.ID)
			require.NoError(t, err)
			require.Len(t, rows, 1)
			require.False(t, rows[0].UserID.Valid, "a re-add does not link an email-only row to an account")
			require.Equal(t, uuid.NullUUID{UUID: adder, Valid: true}, rows[0].AddedByUserID, "who added it is fixed by the first insert")
			require.Equal(t, tc.again, flagsOf(t, ts, tk.ID, email), "the flags still go up")
		})
	}
}

// Removing a CC row revokes its link at once: its token is deleted with it.
func TestCCStore_DeleteCCRemovesItsLinkToken(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	t.Cleanup(closeDB)
	ctx := context.Background()
	ts, tk := newCCTicket(t, db.Queries)
	cc := ccRow(tk.ID, "gone@example.test", ccFlags{canReply: true})
	_, err := ts.UpsertCC(ctx, cc)
	require.NoError(t, err)
	require.NoError(t, ts.CreateCCGuestToken(ctx, uuid.New(), tk.ID, cc.ID, "gone-link", time.Now().Add(time.Hour)))

	removed, err := ts.DeleteCC(ctx, tk.ID, cc.ID)
	require.NoError(t, err)
	require.True(t, removed)
	_, _, err = ts.TicketAndCCByGuestToken(ctx, "gone-link")
	require.ErrorIs(t, err, ticket.ErrGuestTokenNotFound, "a removed CC's link does not resolve")
}

// A CC row is removed only from the ticket it is on.
func TestCCStore_DeleteCCIsScopedToItsTicket(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	t.Cleanup(closeDB)
	ctx := context.Background()
	ts, tk := newCCTicket(t, db.Queries)
	_, other := newCCTicket(t, db.Queries)
	cc := ccRow(tk.ID, "scoped@example.test", ccFlags{canReply: true})
	_, err := ts.UpsertCC(ctx, cc)
	require.NoError(t, err)

	removed, err := ts.DeleteCC(ctx, other.ID, cc.ID)
	require.NoError(t, err)
	require.False(t, removed, "a CC id alone does not remove a row from another ticket")
	rows, err := ts.ListCCs(ctx, tk.ID)
	require.NoError(t, err)
	require.Len(t, rows, 1)
}

// The guest's lookup answers only for the guest's own link. A CC's token,
// reaching it, is refused rather than taken for the guest's link (fail closed).
func TestGuestToken_TheGuestLookupRefusesACCToken(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	t.Cleanup(closeDB)
	ctx := context.Background()
	ts, tk := newCCTicket(t, db.Queries)
	cc := ccRow(tk.ID, "cc@example.test", ccFlags{canReply: true})
	_, err := ts.UpsertCC(ctx, cc)
	require.NoError(t, err)
	exp := time.Now().Add(time.Hour)
	require.NoError(t, ts.CreateGuestToken(ctx, uuid.New(), tk.ID, "guest", exp))
	require.NoError(t, ts.CreateCCGuestToken(ctx, uuid.New(), tk.ID, cc.ID, "cc-link", exp))

	_, err = ts.TicketByGuestToken(ctx, "cc-link")
	require.ErrorIs(t, err, ticket.ErrGuestTokenNotFound, "a CC's link is not the guest's link")
	_, err = ts.TicketByGuestToken(ctx, "guest")
	require.NoError(t, err, "the guest's own link still resolves")
}

// TestLinkedCCFor_InertUnlessTheAccountIsLive: the copy row an account reaches a
// ticket by is found only while the account is live, enabled and not a service
// account (S16). A disabled, deleted or service account's row copies nobody.
func TestLinkedCCFor_InertUnlessTheAccountIsLive(t *testing.T) {
	cases := []struct {
		name      string
		mutate    string // SQL on the user row, "" for none
		wantFound bool
	}{
		{name: "a live account is found", wantFound: true},
		{name: "a disabled account is inert", mutate: `UPDATE users SET disabled = true WHERE id = $1`},
		{name: "a deleted account is inert", mutate: `UPDATE users SET deleted_at = now() WHERE id = $1`},
		{name: "a service account is inert", mutate: `UPDATE users SET service_account = true WHERE id = $1`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			db, closeDB := testutil.NewIsolatedDB(t)
			t.Cleanup(closeDB)
			ctx := context.Background()
			ts, tk := newCCTicket(t, db.Queries)
			acct := uuid.New()
			_, err := db.SQL.ExecContext(ctx, `INSERT INTO users (id, email, display_name, role) VALUES ($1, $2, 'U', 'user')`,
				acct, "cc-"+acct.String()+"@example.test")
			require.NoError(t, err)
			if tc.mutate != "" {
				_, err := db.SQL.ExecContext(ctx, tc.mutate, acct)
				require.NoError(t, err)
			}
			row := ccRow(tk.ID, "cc-"+acct.String()+"@example.test", ccFlags{canReply: true})
			row.UserID = uuid.NullUUID{UUID: acct, Valid: true}
			_, err = ts.InsertCC(ctx, row)
			require.NoError(t, err)

			got, found, err := ts.LinkedCCFor(ctx, tk.ID, acct)
			require.NoError(t, err)
			require.Equal(t, tc.wantFound, found)
			if tc.wantFound {
				require.Equal(t, row.ID, got.ID)
				require.True(t, got.Row.Linked)
				require.True(t, got.Row.CanReply)
				require.False(t, got.Row.StaffGrant)
			}
		})
	}

	t.Run("no row for the account is not an error", func(t *testing.T) {
		db, closeDB := testutil.NewIsolatedDB(t)
		t.Cleanup(closeDB)
		ts, tk := newCCTicket(t, db.Queries)
		_, found, err := ts.LinkedCCFor(context.Background(), tk.ID, uuid.New())
		require.NoError(t, err)
		require.False(t, found)
	})
}
