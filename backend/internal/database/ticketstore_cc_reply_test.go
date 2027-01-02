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

// A copy recipient's public reply is the requester's side for awaiting_reply,
// whoever wrote it: a copy's link has no author, and a staff account replying as
// a copy is still a copy. Its internal note is not read.
func TestListFiltered_AwaitingReply_CopyRepliesCountAsTheRequesters(t *testing.T) {
	f := newSearchFixture(t)
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)

	cases := []struct {
		name     string
		author   *uuid.UUID // of the copy's reply; nil is a copy's link
		internal bool
		want     bool
	}{
		{"by link", nil, false, true},
		{"signed in", &f.bob.ID, false, true},
		{"signed in with a staff account", &f.staff.ID, false, true},
		{"internal note", &f.staff.ID, true, false},
	}
	fl := ticket.Filter{ActorID: f.staff.ID, Visibility: ticket.VisibilityAll, CreatedAfter: ref(now.Add(-2 * time.Hour)),
		Limit: 1000, AwaitingReply: true}
	tickets := make([]ticket.Ticket, len(cases))
	for i, c := range cases {
		tk := f.mk(spec{subject: "copy awaiting " + c.name, reporter: &f.bob, created: now.Add(-time.Hour)})
		tickets[i] = tk
		row := ticketstore.CC{ID: uuid.New(), TicketID: tk.ID, Email: "awaiting.copy@example.test",
			AddedBy: "staff", CanReply: true, StaffGrant: true}
		_, err := f.ts.UpsertCC(f.ctx, row)
		require.NoError(t, err)
		write := func(r ticket.Reply) {
			r.ID, r.TicketID, r.Body, r.BodyFormat = uuid.New(), tk.ID, "b", ticket.TextFormatPlain
			require.NoError(t, f.ts.CreateReply(f.ctx, r))
		}
		// The help desk answered, then the copy wrote.
		write(ticket.Reply{AuthorID: &f.staff.ID, CreatedAt: now.Add(time.Minute)})
		write(ticket.Reply{AuthorID: c.author, Internal: c.internal, CreatedAt: now.Add(2 * time.Minute),
			CCID: &row.ID, ByCC: true})
	}

	got, err := f.ts.ListFilteredAt(f.ctx, fl, now)
	require.NoError(t, err)
	var ids []uuid.UUID
	for _, g := range got {
		ids = append(ids, g.ID)
	}
	for i, c := range cases {
		require.Equal(t, c.want, slices.Contains(ids, tickets[i].ID), c.name)
	}
	n, err := f.ts.CountFiltered(f.ctx, fl)
	require.NoError(t, err)
	require.EqualValues(t, len(ids), n, "the dashboard's count is the list's")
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
