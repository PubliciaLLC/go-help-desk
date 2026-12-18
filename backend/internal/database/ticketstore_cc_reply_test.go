package database_test

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/ticketstore"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/viewer"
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

	// The label outlives the row: staff still see the copy's address, a requester
	// still sees a copy wrote it (and that it is not them), and the guest's link
	// still reads the reply as another copy's.
	staffView := viewer.Viewer{Kind: viewer.Staff, UserID: uuid.New()}
	require.Equal(t, map[string]any{"email": email, "self": false}, copyRecipientAfter(t, staffView, after))
	requester := viewer.Viewer{Kind: viewer.Requester, UserID: f.bob.ID}
	require.Equal(t, map[string]any{"self": false}, copyRecipientAfter(t, requester, after))
	link := viewer.Viewer{Kind: viewer.Guest, GuestTicketID: tk.ID}
	require.Equal(t, "copy", sideAfter(t, link, after))
}

// copyRecipientAfter is the copy_recipient key of the first reply, as v is given it.
func copyRecipientAfter(t *testing.T, v viewer.Viewer, replies []ticket.Reply) any {
	t.Helper()
	return firstReplyKey(t, v, replies, "copy_recipient")
}

// sideAfter is the side key of the first reply, as a link is given it.
func sideAfter(t *testing.T, v viewer.Viewer, replies []ticket.Reply) any {
	t.Helper()
	return firstReplyKey(t, v, replies, "side")
}

func firstReplyKey(t *testing.T, v viewer.Viewer, replies []ticket.Reply, key string) any {
	t.Helper()
	b, err := json.Marshal(ticket.RepliesFor(v, replies))
	require.NoError(t, err)
	var rows []map[string]any
	require.NoError(t, json.Unmarshal(b, &rows))
	require.NotEmpty(t, rows)
	return rows[0][key]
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
