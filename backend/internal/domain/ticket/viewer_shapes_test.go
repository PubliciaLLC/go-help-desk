package ticket_test

import (
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/catalogue"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/viewer"
)

// The shapes the objects around a ticket leave the server in, decided once per
// viewer (H3 WP-B): the ticket's own keys, replies, attachments and links.

// viewerFor is a viewer for a role, as the builder would make one. Test files
// may write the literal; non-test code may not (TestViewer_NoLiteralOutsideTheBuilder).
func viewerFor(role user.Role, lv catalogue.Levels) viewer.Viewer {
	return viewer.Viewer{Kind: viewer.KindOfRole(role, true), UserID: uuid.New(), Levels: lv}
}

func guestViewer() viewer.Viewer {
	return viewer.Viewer{Kind: viewer.Guest, GuestTicketID: uuid.New()}
}

// ── H3.3 ─────────────────────────────────────────────────────────────────────

// links are staff data (DE-2): the ids of tickets a requester cannot open said
// that staff had tied their ticket to others, so the key is no longer one a
// requester keeps.
func TestFilterForViewer_LinksIsNotAWrapperKey(t *testing.T) {
	require.NotContains(t, ticket.RequesterWrapperKeys(), "links")

	type view struct {
		ticket.Ticket
		Links []ticket.TicketLink `json:"links,omitempty"`
	}
	v := view{Ticket: filledTicket(t), Links: []ticket.TicketLink{{SourceTicketID: uuid.New(), TargetTicketID: uuid.New(), LinkType: ticket.LinkRelatedTo}}}
	require.Contains(t, keysOf(t, v), "links", "precondition: the view carries links")

	for _, role := range []user.Role{user.RoleUser, user.Role("auditor"), user.Role("")} {
		got, err := ticket.FilterForViewer(viewerFor(role, allLevels), v)
		require.NoError(t, err)
		require.NotContains(t, keysOf(t, got), "links", "role %q", role)
	}
	got, err := ticket.FilterForViewer(viewerFor(user.RoleStaff, allLevels), v)
	require.NoError(t, err)
	require.Contains(t, keysOf(t, got), "links", "staff keep them")
}

// custom_fields is a wrapper key: MCP get_ticket carries the values that hold
// something for a requester (shaped by ValuesFor), so the filter must keep it.
func TestFilterForViewer_CustomFieldsWrapperKept(t *testing.T) {
	require.Contains(t, ticket.RequesterWrapperKeys(), "custom_fields")
	type view struct {
		ticket.Ticket
		CustomFields []map[string]any `json:"custom_fields,omitempty"`
	}
	v := view{Ticket: filledTicket(t), CustomFields: []map[string]any{{"field_name": "Asset", "value": "x"}}}
	got, err := ticket.FilterForViewer(viewerFor(user.RoleUser, allLevels), v)
	require.NoError(t, err)
	require.Contains(t, keysOf(t, got), "custom_fields")
}

// Q4 (owner ruling): who holds a ticket is not on the requester's list. A
// requester has no route that turns the id into a name, and the page shows no
// assignee.
func TestFilterForViewer_RequesterGetsNoAssigneeID(t *testing.T) {
	require.NotContains(t, ticket.RequesterTicketKeys(), "assignee_user_id")
	require.Contains(t, ticket.RequesterNeverTicketKeys(), "assignee_user_id")
	got, err := ticket.FilterForViewer(viewerFor(user.RoleUser, allLevels), filledTicket(t))
	require.NoError(t, err)
	require.NotContains(t, keysOf(t, got), "assignee_user_id")
}

// A guest viewer is cut to the guest's list, the strict subset of the
// requester's, not to the requester's own.
func TestFilterForViewer_GuestViewerGetsTheGuestList(t *testing.T) {
	got, err := ticket.FilterForViewer(guestViewer(), filledTicket(t))
	require.NoError(t, err)
	require.Equal(t, sorted(asSet(ticket.GuestTicketKeys())), sorted(keysOf(t, got)))
}

// A viewer nobody built (the zero value, Anonymous) fails closed: the
// requester's list at no levels, never the staff's everything.
func TestFilterForViewer_AnonymousFailsClosed(t *testing.T) {
	got, err := ticket.FilterForViewer(viewer.Viewer{}, filledTicket(t))
	require.NoError(t, err)
	keys := keysOf(t, got)
	require.NotContains(t, keys, "reopen_count")
	require.NotContains(t, keys, "type_id")
	require.NotContains(t, keys, "item_id")
}

// ── H3.4 replies ─────────────────────────────────────────────────────────────

func filledReply(t *testing.T) ticket.Reply {
	t.Helper()
	var r ticket.Reply
	fill(reflect.ValueOf(&r).Elem())
	// fill gives every uuid the same value; the tests need to tell them apart.
	r.ID, r.TicketID = uuid.New(), uuid.New()
	author := uuid.New()
	r.AuthorID = &author
	r.Internal = false
	// A plain reply: nobody copied wrote it. The copy fields are the store's and
	// the view's, and a fixture that filled them would be a copy's reply.
	r.CCID, r.CCEmail, r.ByCC, r.CopyRecipient = nil, "", false, nil
	return r
}

func TestRequesterKeys_EveryReplyKeyIsClassified(t *testing.T) {
	allowed, never := asSet(ticket.RequesterReplyKeys()), asSet(ticket.RequesterNeverReplyKeys())
	for k := range allowed {
		require.False(t, never[k], "%q is on both lists", k)
	}
	produced := jsonKeysOfType(reflect.TypeOf(ticket.Reply{}))
	for k := range produced {
		require.True(t, allowed[k] || never[k],
			"Reply produces the JSON key %q, which is on neither the requester allowed list nor the never list: decide which (requester_view.go)", k)
	}
	for k := range allowed {
		require.True(t, produced[k], "%q is on the allowed list but no Reply field produces it", k)
	}
	for k := range never {
		require.True(t, produced[k], "%q is on the never list but no Reply field produces it", k)
	}
	require.Equal(t, []string{"author_name", "body", "body_format", "copy_recipient", "created_at", "id"}, sorted(allowed))
	require.Equal(t, []string{"author_id", "internal", "notify_customer", "ticket_id"}, sorted(never))
}

func TestRepliesFor_RequesterDropsAuthorIDAndNotify(t *testing.T) {
	pub := filledReply(t)
	internal := filledReply(t)
	internal.ID = uuid.New()
	internal.Internal = true

	got := ticket.RepliesFor(viewerFor(user.RoleUser, allLevels), []ticket.Reply{pub, internal})
	b, err := json.Marshal(got)
	require.NoError(t, err)
	var rows []map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(b, &rows))
	require.Len(t, rows, 1, "the internal note is gone")
	require.Equal(t, sorted(asSet(ticket.RequesterReplyKeys())), sorted(keysOf(t, rows[0])))
	require.NotContains(t, string(b), pub.AuthorID.String(), "the author's id names a member of staff")

	// An unrecognised role and a viewer nobody built get the same.
	for _, v := range []viewer.Viewer{viewerFor(user.Role("auditor"), allLevels), {}} {
		b, err := json.Marshal(ticket.RepliesFor(v, []ticket.Reply{pub, internal}))
		require.NoError(t, err)
		require.NotContains(t, string(b), "notify_customer")
		require.NotContains(t, string(b), "author_id")
		require.NotContains(t, string(b), internal.ID.String())
	}
}

func TestRepliesFor_StaffGetsEveryReplyAsBuilt(t *testing.T) {
	pub := filledReply(t)
	internal := filledReply(t)
	internal.Internal = true
	for _, role := range []user.Role{user.RoleStaff, user.RoleAdmin} {
		got := ticket.RepliesFor(viewerFor(role, allLevels), []ticket.Reply{pub, internal})
		require.Equal(t, []ticket.Reply{pub, internal}, got, role)
	}
}

func TestRepliesFor_EmptyNameIsUnknownUser(t *testing.T) {
	r := filledReply(t)
	r.AuthorName = ""
	b, err := json.Marshal(ticket.RepliesFor(viewerFor(user.RoleUser, allLevels), []ticket.Reply{r}))
	require.NoError(t, err)
	var rows []map[string]any
	require.NoError(t, json.Unmarshal(b, &rows))
	require.Equal(t, "Unknown user", rows[0]["author_name"], "never empty for a requester")

	r.AuthorName = "Ada"
	b, _ = json.Marshal(ticket.RepliesFor(viewerFor(user.RoleUser, allLevels), []ticket.Reply{r}))
	require.Contains(t, string(b), `"author_name":"Ada"`)

	// Staff's rows are as built: an empty name is simply absent there.
	require.IsType(t, []ticket.Reply{}, ticket.RepliesFor(viewerFor(user.RoleStaff, allLevels), []ticket.Reply{{ID: uuid.New()}}))
}

func TestRepliesFor_GuestShape(t *testing.T) {
	theirs := filledReply(t)
	theirs.AuthorID = nil // a reply with no author is the guest's own
	staffs := filledReply(t)
	internal := filledReply(t)
	internal.Internal = true

	b, err := json.Marshal(ticket.RepliesFor(guestViewer(), []ticket.Reply{theirs, staffs, internal}))
	require.NoError(t, err)
	var rows []map[string]any
	require.NoError(t, json.Unmarshal(b, &rows))
	require.Len(t, rows, 2, "no internal note")
	for _, row := range rows {
		require.Equal(t, []string{"body", "body_format", "created_at", "from_you", "id", "side"}, sorted(keysOf(t, row)))
	}
	require.Equal(t, true, rows[0]["from_you"])
	require.Equal(t, false, rows[1]["from_you"])
	require.NotContains(t, string(b), "author", "a guest is never told who on the staff answered")
}

// Only a Requester is shown who on the staff wrote a reply. A viewer nobody built
// (Anonymous) or a kind nobody defined gets the guest's shape, which names no
// author: a route that forgot to build a viewer must not hand out author_name.
func TestRepliesFor_AnythingButARequesterFailsClosedToTheGuestShape(t *testing.T) {
	pub := filledReply(t)
	pub.AuthorName = "Ada Staff"
	for name, v := range map[string]viewer.Viewer{
		"anonymous":             {},
		"unknown":               {Kind: viewer.Kind(99), UserID: uuid.New()},
		"a guest":               guestViewer(),
		"a user id but no kind": {Kind: viewer.Anonymous, UserID: uuid.New()},
	} {
		for how, got := range map[string]any{
			"list": ticket.RepliesFor(v, []ticket.Reply{pub}),
			"one":  []any{ticket.ReplyFor(v, pub)},
		} {
			b, err := json.Marshal(got)
			require.NoError(t, err)
			var rows []map[string]any
			require.NoError(t, json.Unmarshal(b, &rows), string(b))
			require.Len(t, rows, 1, name+" "+how)
			require.Equal(t, []string{"body", "body_format", "created_at", "from_you", "id", "side"}, sorted(keysOf(t, rows[0])), name+" "+how)
			require.NotContains(t, string(b), "Ada Staff", name+" "+how)
		}
	}
	// the requester, beside them, is still told the name
	b, err := json.Marshal(ticket.RepliesFor(viewerFor(user.RoleUser, allLevels), []ticket.Reply{pub}))
	require.NoError(t, err)
	require.Contains(t, string(b), `"author_name":"Ada Staff"`)
}

func TestRepliesFor_NoRepliesIsAnEmptyList(t *testing.T) {
	for _, v := range []viewer.Viewer{viewerFor(user.RoleUser, allLevels), guestViewer()} {
		b, err := json.Marshal(ticket.RepliesFor(v, nil))
		require.NoError(t, err)
		require.JSONEq(t, `[]`, string(b))
	}
}

func TestReplyFor_IsTheOneReplyOfRepliesFor(t *testing.T) {
	r := filledReply(t)
	for _, v := range []viewer.Viewer{viewerFor(user.RoleUser, allLevels), viewerFor(user.RoleStaff, allLevels), guestViewer()} {
		one, err := json.Marshal(ticket.ReplyFor(v, r))
		require.NoError(t, err)
		many, err := json.Marshal(ticket.RepliesFor(v, []ticket.Reply{r}))
		require.NoError(t, err)
		require.JSONEq(t, "["+string(one)+"]", string(many))
	}
	// An internal note a requester must not see has no shape of its own: it is a
	// reply the viewer cannot hold, and ReplyFor says nothing about it.
	r.Internal = true
	require.Nil(t, ticket.ReplyFor(viewerFor(user.RoleUser, allLevels), r))
}

// ── H3.5 attachments ─────────────────────────────────────────────────────────

func filledAttachment(t *testing.T) ticket.Attachment {
	t.Helper()
	var a ticket.Attachment
	fill(reflect.ValueOf(&a).Elem())
	return a
}

func TestRequesterKeys_EveryAttachmentKeyIsClassified(t *testing.T) {
	allowed, never := asSet(ticket.RequesterAttachmentKeys()), asSet(ticket.RequesterNeverAttachmentKeys())
	for k := range allowed {
		require.False(t, never[k], "%q is on both lists", k)
	}
	// What an attachment puts on the wire: the row's keys and the derived one.
	produced := jsonKeysOfType(reflect.TypeOf(ticket.Attachment{}))
	produced["quarantined"] = true
	view := keysOf(t, ticket.AttachmentsFor(viewerFor(user.RoleStaff, allLevels), []ticket.Attachment{filledAttachment(t)}).([]ticket.AttachmentView)[0])
	require.Equal(t, sorted(produced), sorted(view), "the view carries exactly the row's keys and quarantined")
	for k := range produced {
		require.True(t, allowed[k] || never[k],
			"an attachment produces the JSON key %q, which is on neither the requester allowed list nor the never list: decide which (requester_view.go)", k)
	}
	for k := range allowed {
		require.True(t, produced[k], "%q is on the allowed list but nothing produces it", k)
	}
	for k := range never {
		require.True(t, produced[k], "%q is on the never list but nothing produces it", k)
	}
	require.Equal(t, []string{
		"created_at", "detected_mime", "filename", "id", "mime_type", "mismatch",
		"quarantined", "reputation_url", "sha256", "size_bytes", "virus_name",
	}, sorted(allowed))
	require.Equal(t, []string{"reputation", "ticket_id"}, sorted(never))
}

func TestAttachmentsFor_RequesterNeverReputation(t *testing.T) {
	a := filledAttachment(t)
	require.NotNil(t, a.Reputation, "the fixture carries a verdict, or this proves nothing")
	for _, v := range []viewer.Viewer{viewerFor(user.RoleUser, allLevels), viewerFor(user.Role("auditor"), allLevels), {}} {
		b, err := json.Marshal(ticket.AttachmentsFor(v, []ticket.Attachment{a}))
		require.NoError(t, err)
		var rows []map[string]json.RawMessage
		require.NoError(t, json.Unmarshal(b, &rows))
		require.Len(t, rows, 1)
		require.Equal(t, sorted(asSet(ticket.RequesterAttachmentKeys())), sorted(keysOf(t, rows[0])))
		require.NotContains(t, rows[0], "reputation")
		require.NotContains(t, rows[0], "ticket_id")
		require.Contains(t, rows[0], "reputation_url", "the link is free and everybody gets it")
	}
	// Staff get the verdict and the ticket id, as built.
	for _, role := range []user.Role{user.RoleStaff, user.RoleAdmin} {
		b, err := json.Marshal(ticket.AttachmentsFor(viewerFor(role, allLevels), []ticket.Attachment{a}))
		require.NoError(t, err)
		require.Contains(t, string(b), `"reputation":{`)
		require.Contains(t, string(b), `"ticket_id"`)
	}
}

func TestAttachmentsFor_QuarantinedFollowsVirusName(t *testing.T) {
	clean, held := filledAttachment(t), filledAttachment(t)
	clean.VirusName = nil
	for _, role := range []user.Role{user.RoleUser, user.RoleStaff, user.RoleAdmin} {
		b, err := json.Marshal(ticket.AttachmentsFor(viewerFor(role, allLevels), []ticket.Attachment{clean, held}))
		require.NoError(t, err)
		var rows []map[string]any
		require.NoError(t, json.Unmarshal(b, &rows))
		require.Equal(t, false, rows[0]["quarantined"], role)
		require.Equal(t, true, rows[1]["quarantined"], role)
	}
	b, _ := json.Marshal(ticket.AttachmentsFor(viewerFor(user.RoleUser, allLevels), nil))
	require.JSONEq(t, `[]`, string(b))
}

// ── H3.6 links ───────────────────────────────────────────────────────────────

func linkAB(a, b uuid.UUID) ticket.TicketLink {
	return ticket.TicketLink{SourceTicketID: a, TargetTicketID: b, LinkType: ticket.LinkRelatedTo}
}

func TestLinksFor_StaffInScopeDropsInvisibleOtherEnd(t *testing.T) {
	here, visible, hidden := uuid.New(), uuid.New(), uuid.New()
	links := []ticket.TicketLink{linkAB(here, visible), linkAB(here, hidden), linkAB(hidden, here)}
	asked := map[uuid.UUID]int{}
	canView := func(id uuid.UUID) (bool, error) { asked[id]++; return id != hidden, nil }

	scoped := viewer.Viewer{Kind: viewer.Staff, UserID: uuid.New(), Scope: viewer.Scope{Enforced: true}}
	got, err := ticket.LinksFor(scoped, links, canView)
	require.NoError(t, err)
	require.Equal(t, []ticket.TicketLink{linkAB(here, visible)}, got)
	require.Equal(t, 1, asked[hidden], "each ticket is asked about once, however many links name it")
}

func TestLinksFor_EnforcementOffAsksNobody(t *testing.T) {
	here, other := uuid.New(), uuid.New()
	links := []ticket.TicketLink{linkAB(here, other)}
	canView := func(uuid.UUID) (bool, error) { return false, errors.New("must not be asked") }
	for _, v := range []viewer.Viewer{
		{Kind: viewer.Admin, UserID: uuid.New(), Scope: viewer.Scope{Enforced: true}},
		{Kind: viewer.Staff, UserID: uuid.New()},
	} {
		got, err := ticket.LinksFor(v, links, canView)
		require.NoError(t, err)
		require.Equal(t, links, got)
	}
}

func TestLinksFor_AFaultIsNotAnEmptyList(t *testing.T) {
	boom := errors.New("db down")
	v := viewer.Viewer{Kind: viewer.Staff, UserID: uuid.New(), Scope: viewer.Scope{Enforced: true}}
	got, err := ticket.LinksFor(v, []ticket.TicketLink{linkAB(uuid.New(), uuid.New())}, func(uuid.UUID) (bool, error) { return false, boom })
	require.ErrorIs(t, err, boom)
	require.Nil(t, got)
}

// Links are staff data on every surface: anybody else is given none, whatever
// they were handed, and the function never asks about a ticket for them.
func TestLinksFor_NotStaffGetsNone(t *testing.T) {
	links := []ticket.TicketLink{linkAB(uuid.New(), uuid.New())}
	canView := func(uuid.UUID) (bool, error) { return true, nil }
	for _, v := range []viewer.Viewer{viewerFor(user.RoleUser, allLevels), guestViewer(), {}} {
		got, err := ticket.LinksFor(v, links, canView)
		require.NoError(t, err)
		require.Empty(t, got)
		b, _ := json.Marshal(got)
		require.JSONEq(t, `[]`, string(b))
	}
}

// The audit feed follows the links list: an entry about a link whose other end
// the viewer may not open is left out whole.
func TestAuditEntriesFor_FollowsTheLinksList(t *testing.T) {
	here, visible, hidden := uuid.New(), uuid.New(), uuid.New()
	// As read back from the database: the ids are text.
	entry := func(action string, target any) audit.Entry {
		side := map[string]any{"target_ticket_id": target, "link_type": "related_to"}
		e := audit.Entry{ID: uuid.New(), EntityType: "ticket", EntityID: here, Action: action, After: side}
		if action == "unlinked" {
			e.Before, e.After = side, nil
		}
		return e
	}
	assigned := audit.Entry{ID: uuid.New(), EntityType: "ticket", EntityID: here, Action: "assigned"}
	shownLink, shownUnlink := entry("linked", visible.String()), entry("unlinked", visible.String())
	entries := []audit.Entry{
		assigned, shownLink, shownUnlink,
		entry("linked", hidden.String()), entry("unlinked", hidden.String()),
		entry("linked", "not-an-id"), entry("linked", nil),
		{ID: uuid.New(), EntityID: here, Action: "unlinked"},
	}
	asked := map[uuid.UUID]int{}
	canView := func(id uuid.UUID) (bool, error) { asked[id]++; return id != hidden, nil }
	scoped := viewer.Viewer{Kind: viewer.Staff, UserID: uuid.New(), Scope: viewer.Scope{Enforced: true}}

	got, err := ticket.AuditEntriesFor(scoped, entries, canView)
	require.NoError(t, err)
	require.Equal(t, []audit.Entry{assigned, shownLink, shownUnlink}, got)
	require.Equal(t, 1, asked[hidden], "each ticket is asked about once")

	boom := errors.New("db down")
	got, err = ticket.AuditEntriesFor(scoped, entries, func(uuid.UUID) (bool, error) { return false, boom })
	require.ErrorIs(t, err, boom)
	require.Nil(t, got)

	got, err = ticket.AuditEntriesFor(viewerFor(user.RoleUser, allLevels), entries, canView)
	require.NoError(t, err)
	require.Equal(t, []audit.Entry{assigned}, got, "links are staff data")

	for _, v := range []viewer.Viewer{
		{Kind: viewer.Admin, UserID: uuid.New(), Scope: viewer.Scope{Enforced: true}},
		{Kind: viewer.Staff, UserID: uuid.New()},
	} {
		got, err := ticket.AuditEntriesFor(v, entries, func(uuid.UUID) (bool, error) { return false, boom })
		require.NoError(t, err)
		require.Equal(t, entries, got)
	}
}
