package database_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/userstore"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/viewer"
	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

// The picker (design 2.8) against Postgres: relation=cc shows a requester the
// tickets they are linked to as a copy recipient, and nothing else. An email-only
// row, or a row on another account, is not theirs.

// linkCC adds a linked copy row for u on tk, as a requester's add does.
func linkCC(t *testing.T, f *replySearchFixture, tk ticket.Ticket, u user.User) {
	t.Helper()
	_, err := f.ts.InsertCC(context.Background(), ticket.CCRecord{
		ID: uuid.New(), TicketID: tk.ID, Email: u.Email,
		UserID:  uuid.NullUUID{UUID: u.ID, Valid: true},
		AddedBy: "requester", CanReply: true, StaffGrant: false,
		CreatedAt: time.Now().UTC(),
	})
	require.NoError(t, err)
}

func listRelation(t *testing.T, f *replySearchFixture, actor uuid.UUID, rel ticket.Relation, reach viewer.CopyReach) []uuid.UUID {
	t.Helper()
	got, err := f.ts.ListFiltered(context.Background(), ticket.Filter{
		ActorID: actor, Visibility: ticket.VisibilityReporter, Limit: 50,
		Relation: rel, Copies: reach,
	})
	require.NoError(t, err)
	ids := make([]uuid.UUID, 0, len(got))
	for _, tk := range got {
		ids = append(ids, tk.ID)
	}
	return ids
}

func TestList_RelationCCOnlyOwnLinkedRows(t *testing.T) {
	db, closeDB := testutil.NewDB(t)
	defer closeDB()
	q, rollback := testutil.TxQueries(t, db)
	defer rollback()
	f := newReplySearchFixture(t, q)
	ctx := context.Background()

	now := time.Now().UTC().Add(-time.Hour)
	ccUser := user.User{ID: uuid.New(), Email: "rl-cc@example.com", DisplayName: "rl-cc", Role: user.RoleUser,
		CreatedAt: now, UpdatedAt: now}
	require.NoError(t, userstore.New(q).Create(ctx, ccUser))

	copied := f.newTicket(t, "Copied to me", f.other.ID, now)
	notCopied := f.newTicket(t, "Not copied", f.other.ID, now)
	emailOnly := f.newTicket(t, "Only my address", f.other.ID, now)
	linkCC(t, f, copied, ccUser)
	// The requester's own address, but no account on the row: not theirs.
	_, err := f.ts.InsertCC(ctx, ticket.CCRecord{ID: uuid.New(), TicketID: emailOnly.ID,
		Email: f.requester.Email, AddedBy: "requester", CanReply: true, CreatedAt: now})
	require.NoError(t, err)

	t.Run("cc lists exactly the linked tickets", func(t *testing.T) {
		require.Equal(t, []uuid.UUID{copied.ID}, listRelation(t, f, ccUser.ID, ticket.RelationCC, viewer.CopyReachAll))
		require.Empty(t, listRelation(t, f, f.requester.ID, ticket.RelationCC, viewer.CopyReachAll),
			"an email-only row is not a link")
	})
	t.Run("mine keeps the caller's own tickets and no copies", func(t *testing.T) {
		ids := listRelation(t, f, f.requester.ID, "", viewer.CopyReachAll)
		require.True(t, has(ids, f.printer))
		require.False(t, has(ids, copied) || has(ids, notCopied))
		require.Empty(t, listRelation(t, f, ccUser.ID, ticket.RelationMine, viewer.CopyReachAll))
	})
	t.Run("all is both", func(t *testing.T) {
		ids := listRelation(t, f, ccUser.ID, ticket.RelationAll, viewer.CopyReachAll)
		require.Equal(t, []uuid.UUID{copied.ID}, ids)
		ids = listRelation(t, f, f.requester.ID, ticket.RelationAll, viewer.CopyReachAll)
		require.True(t, has(ids, f.printer))
		require.False(t, has(ids, notCopied))
	})
	t.Run("with copies off, cc answers the caller's own tickets", func(t *testing.T) {
		require.Empty(t, listRelation(t, f, ccUser.ID, ticket.RelationCC, viewer.CopyReachNone))
		ids := listRelation(t, f, f.requester.ID, ticket.RelationCC, viewer.CopyReachNone)
		require.True(t, has(ids, f.printer))
		require.False(t, has(ids, copied))
	})
}

func TestSearch_CCTicketsPublicRepliesOnly(t *testing.T) {
	testutil.EnsureReplySearchReady(t)
	db, closeDB := testutil.NewDB(t)
	defer closeDB()
	q, rollback := testutil.TxQueries(t, db)
	defer rollback()
	f := newReplySearchFixture(t, q)
	ctx := context.Background()
	now := time.Now().UTC().Add(-time.Hour)

	tk := f.newTicket(t, "Copied with words", f.other.ID, now)
	f.newReply(t, tk, "public "+wordPublic+" words", false, now.Add(time.Minute))
	f.newReply(t, tk, "internal "+wordInternal+" note", true, now.Add(2*time.Minute))
	linkCC(t, f, tk, f.requester)

	search := func(query string) ([]uuid.UUID, map[uuid.UUID]ticket.ReplyMatch) {
		fl := ticket.Filter{ActorID: f.requester.ID, Visibility: ticket.VisibilityReporter, Limit: 50,
			Query: query, SearchReplies: true, Relation: ticket.RelationCC, Copies: viewer.CopyReachAll,
			IncludeInternal: false}
		got, err := f.ts.ListFiltered(ctx, fl)
		require.NoError(t, err)
		ids := make([]uuid.UUID, 0, len(got))
		for _, g := range got {
			ids = append(ids, g.ID)
		}
		m, err := f.ts.ReplyMatches(ctx, fl, ids)
		require.NoError(t, err)
		return ids, m
	}

	t.Run("a word only in an internal note does not find the ticket", func(t *testing.T) {
		ids, _ := search(wordInternal)
		require.Empty(t, ids)
	})
	t.Run("a word in a public reply finds it, with that reply as the snippet", func(t *testing.T) {
		ids, m := search(wordPublic)
		require.Equal(t, []uuid.UUID{tk.ID}, ids, "reported tickets with the same word are not in cc")
		require.False(t, m[tk.ID].Internal)
		require.Contains(t, m[tk.ID].Snippet, wordPublic)
	})
}

// A copy reaches a guest's ticket only in Guest submission: with AccountTickets
// the list leaves it out, and with no reach it holds only the caller's own.
func TestList_RelationCCFollowsReach(t *testing.T) {
	db, closeDB := testutil.NewDB(t)
	defer closeDB()
	q, rollback := testutil.TxQueries(t, db)
	defer rollback()
	f := newReplySearchFixture(t, q)
	ctx := context.Background()
	now := time.Now().UTC().Add(-time.Hour)

	account := f.newTicket(t, "Copied account ticket", f.other.ID, now)
	mine := f.newTicket(t, "Mine", f.requester.ID, now)
	guestEmail := "guest-rl@example.com"
	seq, err := f.ts.NextSeq(ctx)
	require.NoError(t, err)
	guest := ticket.Ticket{
		ID: uuid.New(), TrackingNumber: ticket.GenerateTrackingNumber(ticket.DefaultTrackingPrefix, 2026, seq),
		Subject: "Copied guest ticket", Description: "nothing relevant", DescriptionFormat: ticket.TextFormatPlain,
		SourceChannel: ticket.ChannelWeb, CategoryID: f.cat.ID, Priority: ticket.PriorityMedium, StatusID: f.status.ID,
		GuestEmail: &guestEmail, GuestName: "Guest", CreatedAt: now, UpdatedAt: now,
	}
	require.NoError(t, f.ts.Create(ctx, guest))
	linkCC(t, f, account, f.requester)
	linkCC(t, f, guest, f.requester)

	cases := []struct {
		name  string
		reach viewer.CopyReach
		want  []uuid.UUID
	}{
		{"all", viewer.CopyReachAll, []uuid.UUID{account.ID, guest.ID}},
		{"account tickets", viewer.CopyReachAccountTickets, []uuid.UUID{account.ID}},
		{"none answers the caller's own", viewer.CopyReachNone, []uuid.UUID{mine.ID}},
	}
	for _, tc := range cases {
		t.Run("cc, "+tc.name, func(t *testing.T) {
			require.ElementsMatch(t, tc.want, withoutFixtureTickets(f, listRelation(t, f, f.requester.ID, ticket.RelationCC, tc.reach)))
		})
	}
	t.Run("all, account tickets keeps the caller's own and drops the guest's", func(t *testing.T) {
		ids := listRelation(t, f, f.requester.ID, ticket.RelationAll, viewer.CopyReachAccountTickets)
		require.True(t, has(ids, account) && has(ids, mine))
		require.False(t, has(ids, guest))
	})
}

// withoutFixtureTickets drops the fixture's own seeded ticket, which belongs to
// the requester and so is in every list for them.
func withoutFixtureTickets(f *replySearchFixture, ids []uuid.UUID) []uuid.UUID {
	out := make([]uuid.UUID, 0, len(ids))
	for _, id := range ids {
		if id != f.printer.ID {
			out = append(out, id)
		}
	}
	return out
}
