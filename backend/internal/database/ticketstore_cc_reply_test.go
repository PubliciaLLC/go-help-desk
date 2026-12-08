package database_test

import (
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/ticketstore"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
)

// A copy's reply carries its side in by_cc, set at write. The link to the row
// (cc_id) is cleared when the row goes, and the side stays.
func TestReply_RemovingTheRowKeepsTheSide(t *testing.T) {
	f := newSearchFixture(t)
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	tk := f.mk(spec{subject: "copy side", reporter: &f.bob, created: now.Add(-time.Hour)})

	const email = "copy.side@example.test"
	row := ticketstore.CC{ID: uuid.New(), TicketID: tk.ID, Email: email, AddedBy: "requester", CanReply: true}
	_, err := f.ts.UpsertCC(f.ctx, row)
	require.NoError(t, err)

	reply := ticket.Reply{ID: uuid.New(), TicketID: tk.ID, Body: "from the copy", BodyFormat: ticket.TextFormatPlain,
		CreatedAt: now, CCID: &row.ID, ByCC: true}
	require.NoError(t, f.ts.CreateReply(f.ctx, reply))

	got, err := f.ts.ListReplies(f.ctx, tk.ID)
	require.NoError(t, err)
	require.Len(t, got, 1)
	require.True(t, got[0].ByCC)
	require.NotNil(t, got[0].CCID)
	require.Equal(t, row.ID, *got[0].CCID)
	require.Equal(t, email, got[0].CCEmail, "the write records the copy's address for staff")

	found, err := f.ts.DeleteCC(f.ctx, tk.ID, row.ID)
	require.NoError(t, err)
	require.True(t, found)

	after, err := f.ts.ListReplies(f.ctx, tk.ID)
	require.NoError(t, err)
	require.Len(t, after, 1)
	require.Nil(t, after[0].CCID, "the link goes with the row")
	require.True(t, after[0].ByCC, "the side does not change when the row goes")
}

// awaiting_reply reads the newest public reply that is not a copy's: a copy's
// reply neither clears the mark that staff owe an answer nor sets it.
func TestListFiltered_AwaitingReply_CopyRepliesDoNotCount(t *testing.T) {
	f := newSearchFixture(t)
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	tk := f.mk(spec{subject: "copy awaiting", reporter: &f.bob, created: now.Add(-time.Hour)})

	const email = "awaiting.copy@example.test"
	row := ticketstore.CC{ID: uuid.New(), TicketID: tk.ID, Email: email, AddedBy: "staff", CanReply: true, StaffGrant: true,
		UserID: uuid.NullUUID{UUID: f.staff.ID, Valid: true}}
	_, err := f.ts.UpsertCC(f.ctx, row)
	require.NoError(t, err)

	write := func(r ticket.Reply) {
		require.NoError(t, f.ts.CreateReply(f.ctx, r))
	}
	// The requester wrote last: waiting for staff.
	write(ticket.Reply{ID: uuid.New(), TicketID: tk.ID, AuthorID: &f.bob.ID, Body: "b", BodyFormat: ticket.TextFormatPlain,
		CreatedAt: now.Add(time.Minute)})
	// A staff member's copy replies after that: it does not answer the ticket.
	write(ticket.Reply{ID: uuid.New(), TicketID: tk.ID, AuthorID: &f.staff.ID, Body: "b", BodyFormat: ticket.TextFormatPlain,
		CreatedAt: now.Add(2 * time.Minute), CCID: &row.ID, ByCC: true})

	fl := ticket.Filter{ActorID: f.staff.ID, Visibility: ticket.VisibilityAll, CreatedAfter: ref(now.Add(-2 * time.Hour)),
		Limit: 1000, AwaitingReply: true}
	got, err := f.ts.ListFilteredAt(f.ctx, fl, now)
	require.NoError(t, err)
	var names []string
	for _, g := range got {
		names = append(names, g.Subject)
	}
	require.True(t, slices.Contains(names, tk.Subject), "a copy's staff reply must not clear awaiting: %v", names)
}

// author_is_requester is the reply's author being the ticket's reporter. A link's
// view reads it to tell the requester's words from support's.
func TestListReplies_AuthorIsRequesterIsTheReporter(t *testing.T) {
	f := newSearchFixture(t)
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	tk := f.mk(spec{subject: "who asked", reporter: &f.bob, created: now.Add(-time.Hour)})

	write := func(r ticket.Reply) {
		r.ID, r.TicketID, r.Body, r.BodyFormat = uuid.New(), tk.ID, "b", ticket.TextFormatPlain
		require.NoError(t, f.ts.CreateReply(f.ctx, r))
	}
	write(ticket.Reply{AuthorID: &f.bob.ID, CreatedAt: now})
	write(ticket.Reply{AuthorID: &f.staff.ID, CreatedAt: now.Add(time.Minute)})
	write(ticket.Reply{CreatedAt: now.Add(2 * time.Minute)})

	got, err := f.ts.ListReplies(f.ctx, tk.ID)
	require.NoError(t, err)
	require.Len(t, got, 3)
	require.True(t, got[0].AuthorIsRequester, "the reporter's own reply")
	require.False(t, got[1].AuthorIsRequester, "a staff member's reply")
	require.False(t, got[2].AuthorIsRequester, "a guest's reply has no author")
}
