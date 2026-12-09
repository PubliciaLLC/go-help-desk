package ticket_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/capability"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/viewer"
)

// copyViewerOf is a copy recipient's viewer as requireTicketAccess builds it:
// a requester, with the copy row and its tier attached (P1).
func copyViewerOf(account, row uuid.UUID, tier viewer.CCAccess) viewer.Viewer {
	return viewer.Viewer{Kind: viewer.Requester, UserID: account, TicketCCEnabled: true,
		CC: &viewer.CCParty{RowID: row, Access: tier}}
}

// copyRecipientOf is the copy_recipient key of one reply as a viewer is given it.
func copyRecipientOf(t *testing.T, v viewer.Viewer, r ticket.Reply) any {
	t.Helper()
	b, err := json.Marshal(ticket.ReplyFor(v, r))
	require.NoError(t, err)
	var m map[string]any
	require.NoError(t, json.Unmarshal(b, &m))
	cr, ok := m["copy_recipient"]
	require.True(t, ok, "copy_recipient is always a key of a reply")
	return cr
}

func TestReply_ReadOnlyCCRefused(t *testing.T) {
	v := copyViewerOf(uuid.New(), uuid.New(), viewer.CCRead)

	_, err := ticket.ShapeReply(v, ticket.ReplyRequest{Body: "let me in"})
	require.ErrorIs(t, err, capability.ErrForbidden)
	var r capability.Refusal
	require.ErrorAs(t, err, &r)
	require.Equal(t, "you were copied on this ticket to read it", r.Msg)
}

func TestReply_CCInternalRefused(t *testing.T) {
	for _, tier := range []viewer.CCAccess{viewer.CCReply, viewer.CCReplyNotes} {
		v := copyViewerOf(uuid.New(), uuid.New(), tier)
		_, err := ticket.ShapeReply(v, ticket.ReplyRequest{Body: "a note", Internal: true})
		require.ErrorIs(t, err, capability.ErrForbidden, "tier %s", tier)
		var r capability.Refusal
		require.ErrorAs(t, err, &r, "tier %s", tier)
		require.Equal(t, "only staff can post internal notes", r.Msg, "tier %s", tier)
	}
}

// Tier 2 reads the internal notes, read-only, in the copy's own shape; tier 1
// reads the public replies and nothing else.
func TestReplies_Tier2ReadsNotes_Tier1DoesNot(t *testing.T) {
	now := time.Now()
	pub := ticket.Reply{ID: uuid.New(), Body: "public", BodyFormat: ticket.TextFormatPlain, CreatedAt: now, AuthorName: "Sam"}
	note := ticket.Reply{ID: uuid.New(), Body: "secret", BodyFormat: ticket.TextFormatPlain, Internal: true, CreatedAt: now, AuthorName: "Sam"}
	replies := []ticket.Reply{pub, note}
	account, row := uuid.New(), uuid.New()

	tier1 := ticket.RepliesFor(copyViewerOf(account, row, viewer.CCReply), replies)
	b, err := json.Marshal(tier1)
	require.NoError(t, err)
	var rows1 []map[string]any
	require.NoError(t, json.Unmarshal(b, &rows1))
	require.Len(t, rows1, 1, "tier 1 reads the public replies only")
	require.Equal(t, sorted(asSet(ticket.RequesterReplyKeys())), sorted(keysOf(t, rows1[0])),
		"tier 1 is shown the requester's keys, and no internal key")
	require.NotContains(t, rows1[0], "internal")

	tier2 := ticket.RepliesFor(copyViewerOf(account, row, viewer.CCReplyNotes), replies)
	b, err = json.Marshal(tier2)
	require.NoError(t, err)
	var rows2 []map[string]any
	require.NoError(t, json.Unmarshal(b, &rows2))
	require.Len(t, rows2, 2, "tier 2 reads the internal notes too")
	// A tier-2 copy gets the requester's keys and internal, which says the note is one.
	withInternal := append(ticket.RequesterReplyKeys(), "internal")
	for _, m := range rows2 {
		require.Equal(t, sorted(asSet(withInternal)), sorted(keysOf(t, m)),
			"a copy is shown the requester's keys and internal, never a staff member's")
	}
	require.Equal(t, false, rows2[0]["internal"], "the public reply is not internal")
	require.Equal(t, true, rows2[1]["internal"], "the note is marked internal")
}

// copy_recipient: staff see the copy's address and whether it is the viewer;
// a requester sees only whether it is the viewer; a plain reply has none.
func TestReply_CopyRecipientShape(t *testing.T) {
	now := time.Now()
	row, account := uuid.New(), uuid.New()
	copied := ticket.Reply{ID: uuid.New(), Body: "from a copy", BodyFormat: ticket.TextFormatPlain, CreatedAt: now,
		CCID: &row, CCEmail: "copy@example.test", ByCC: true}
	plain := ticket.Reply{ID: uuid.New(), Body: "plain", BodyFormat: ticket.TextFormatPlain, CreatedAt: now}
	staff := viewer.Viewer{Kind: viewer.Staff, UserID: uuid.New()}
	stranger := viewer.Viewer{Kind: viewer.Requester, UserID: uuid.New()}

	require.Equal(t, map[string]any{"email": "copy@example.test", "self": false}, copyRecipientOf(t, staff, copied))
	require.Nil(t, copyRecipientOf(t, staff, plain))
	require.Equal(t, map[string]any{"self": false}, copyRecipientOf(t, stranger, copied))
	require.Equal(t, map[string]any{"self": true}, copyRecipientOf(t, copyViewerOf(account, row, viewer.CCReply), copied))
	require.Nil(t, copyRecipientOf(t, stranger, plain))
}

func TestIncludeInternalFor_Access(t *testing.T) {
	cases := []struct {
		name string
		a    ticket.Access
		want bool
	}{
		{"staff", ticket.Access{Open: true, Persona: capability.Staff}, true},
		{"an administrator", ticket.Access{Open: true, Persona: capability.Admin}, true},
		{"a copy at reply_notes", ticket.Access{Open: true, Persona: capability.CC, CCAccess: ticket.CCReplyNotes}, true},
		{"a copy at reply", ticket.Access{Open: true, Persona: capability.CC, CCAccess: ticket.CCReply}, false},
		{"a copy at read", ticket.Access{Open: true, Persona: capability.CC, CCAccess: ticket.CCRead}, false},
		{"the requester", ticket.Access{Open: true, Persona: capability.Requester}, false},
		{"out of reach", ticket.Access{}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, ticket.IncludeInternalFor(tc.a))
		})
	}
}

// The actor a copy's request acts as carries the copy row and its tier, so the
// service can decide the side and the tier without the viewer.
func TestActorOf_CarriesTheCopyRowAndTier(t *testing.T) {
	account, row := uuid.New(), uuid.New()
	a, ok := ticket.ActorOf(copyViewerOf(account, row, viewer.CCReplyNotes))
	require.True(t, ok)
	require.Equal(t, &account, a.UserID)
	require.Equal(t, &row, a.CCID)
	require.Equal(t, ticket.CCReplyNotes, a.CCTier)
	require.Equal(t, ticket.Actor{UserID: &account, Role: a.Role, CCID: &row, CCTier: ticket.CCReplyNotes}, a)
}

// A copy's viewer keeps the tier the access decided, so RepliesFor and the reply
// door read the same answer.
func TestAsCopy_CarriesTheTier(t *testing.T) {
	row := uuid.New()
	a := ticket.Access{Open: true, Persona: capability.CC, CCRowID: row, CCAccess: ticket.CCReply}
	v := a.AsCopy(viewer.Viewer{Kind: viewer.Staff, UserID: uuid.New()})
	require.Equal(t, viewer.Requester, v.Kind)
	require.NotNil(t, v.CC)
	require.Equal(t, row, v.CC.RowID)
	require.Equal(t, viewer.CCReply, v.CC.Access)
}

// A link's reply is labelled per viewer. Only the viewer's own words are from_you;
// side says who wrote each reply from the viewer's seat: you, the requester, a
// copy recipient, or support. Rows are the viewer's own copy row, another copy's
// row, and a reply with no author that the guest wrote.
func TestGuestReply_SideAndFromYouPerViewer(t *testing.T) {
	row, other, account, staffID := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	viewers := map[string]viewer.Viewer{
		"guest link": {Kind: viewer.Guest, GuestTicketID: uuid.New()},
		"copy link":  {Kind: viewer.Guest, GuestTicketID: uuid.New(), GuestCCID: row},
	}
	replies := map[string]ticket.Reply{
		"guest reply":         {},
		"this copy's":         {ByCC: true, CCID: &row},
		"another copy's":      {ByCC: true, CCID: &other},
		"account requester's": {AuthorID: &account, AuthorIsRequester: true},
		"staff's":             {AuthorID: &staffID},
	}
	cases := []struct {
		viewer, reply string
		side          string
	}{
		{"guest link", "guest reply", "you"},
		{"guest link", "this copy's", "copy"},
		{"guest link", "another copy's", "copy"},
		{"guest link", "account requester's", "requester"},
		{"guest link", "staff's", "support"},
		{"copy link", "guest reply", "requester"},
		{"copy link", "this copy's", "you"},
		{"copy link", "another copy's", "copy"},
		{"copy link", "account requester's", "requester"},
		{"copy link", "staff's", "support"},
	}
	for _, tc := range cases {
		t.Run(tc.viewer+" / "+tc.reply, func(t *testing.T) {
			r := replies[tc.reply]
			r.ID, r.Body, r.BodyFormat, r.CreatedAt = uuid.New(), "b", ticket.TextFormatPlain, time.Now()
			m := keysOfMap(t, ticket.ReplyFor(viewers[tc.viewer], r))
			require.Equal(t, tc.side, m["side"])
			require.Equal(t, tc.side == "you", m["from_you"])
			require.Equal(t, []string{"body", "body_format", "created_at", "from_you", "id", "side"}, sorted(keysOf(t, m)))
		})
	}
}

// keysOfMap is the JSON object of one reply as a map of its values.
func keysOfMap(t *testing.T, raw any) map[string]any {
	t.Helper()
	b, err := json.Marshal(raw)
	require.NoError(t, err)
	var m map[string]any
	require.NoError(t, json.Unmarshal(b, &m))
	return m
}
