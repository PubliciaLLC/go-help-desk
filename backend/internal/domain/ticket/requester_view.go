package ticket

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"time"

	"github.com/google/uuid"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/viewer"
)

// What a requester sees of a ticket (Erik, 2026-10-15): the current state and
// the conversation, not the history or the staff's working data. The list below
// was approved by Erik on 2026-10-15.
//
// This is an ALLOWED LIST applied to the response on its way out, not a list of
// things to remove. A field added to Ticket is hidden from requesters until it
// is added here on purpose; TestRequesterKeys_EveryTicketKeyIsClassified fails
// until it is placed on one of the two lists below.

// requesterTicketKeys are the Ticket JSON keys a requester (an account with the
// user role, or any role this does not recognise) receives.
//
//	id, tracking_number, subject, description   the ticket itself
//	description_format                          plain or markdown: how the page shows the description (#443)
//	status_id, priority                         its current state, both shown on the page
//	category_id, type_id, item_id               its classification (the page's Classification panel)
//	created_at, resolved_at                     when it was opened and resolved (the page shows both)
//	resolution_notes                            sent to requesters before this list existed; their visibility is unchanged
var requesterTicketKeys = []string{
	"id", "tracking_number", "subject", "description", "description_format",
	"status_id", "priority",
	"category_id", "type_id", "item_id",
	"created_at", "resolved_at",
	"resolution_notes",
}

// requesterTypeKeys and requesterItemKeys are keys on the allowed list that a
// requester gets only for a level of the classification the one policy lets
// them see (catalogue.VisibleLevels, #711). The allowed list is the most a
// requester can ever be sent; FilterForViewer takes these away below it. The
// classification test still decides every key against the allowed and never
// lists, and a test holds these to being a subset of the allowed one.
//
// Withholding item_id is the strictest reading of "a registered user may not
// query down to the item level", and a decision that is easy to relax: it is
// the one condition in FilterForViewer.
var (
	requesterTypeKeys = []string{"type_id"}
	requesterItemKeys = []string{"item_id"}
)

// requesterNeverTicketKeys are the Ticket JSON keys a requester does not
// receive, so that the test over Ticket's fields can tell "left out on purpose"
// from "nobody has decided yet".
//
//	assignee_group_id                     which team holds it: staff routing
//	assignee_user_id                      who holds it: the page shows a requester no assignee and no route turns the id into a name (owner ruling Q4, 1.3.0: it was on the list approved on 2026-10-15)
//	reporter_user_id                      the requester's own id; the page never reads it
//	guest_email, guest_name, guest_phone  a guest's contact details; a requester's own tickets carry none
//	closed_at, updated_at                 history-like timestamps (Erik): when it was archived, when anything last touched it
//	pending_since, sla_paused_seconds     when and for how long the ticket waited: audit information, not state
//	reopen_count                          staff information (the Reopened badge is staff-only)
//	source_channel                        how the ticket arrived (web, api, mcp, guest, phone): operational, and "phone" says a member of staff filed it for them (#130)
var requesterNeverTicketKeys = []string{
	"assignee_group_id", "assignee_user_id", "reporter_user_id",
	"guest_email", "guest_name", "guest_phone",
	"closed_at", "updated_at",
	"pending_since", "sla_paused_seconds",
	"reopen_count",
	"source_channel",
}

// requesterWrapperKeys are the extra keys a response wraps around a ticket that
// a requester also receives. The ticket page reads none of them for a requester
// except through the conversation:
//
//	sla           already null for a requester; kept so the key is still there
//	can_reopen    always false for a requester; kept for the same reason
//	replies       shaped by RepliesFor (no internal notes, each reply cut to its own list)
//	custom_fields MCP get_ticket's held values, shaped by customfield ValuesFor
//	warnings    custom field values dropped when the ticket was created (#603): the ids the requester sent themselves and a reason code
//	follow_up     the id and tracking number of the follow-up already opened from a closed ticket (#625): their own new ticket, so the page links to it instead of offering a second
//	reply_match   where a search found the ticket in its conversation: a requester's matches are their own public conversation, because the search never reads an internal note for them (ReplyMatch, Filter.IncludeInternal)
//
// links is not one (1.3.0): a requester's page never showed the linked tickets,
// and the ids of tickets they cannot open said staff had tied theirs to others.
// Links are staff data on every surface (LinksFor).
var requesterWrapperKeys = []string{"sla", "can_reopen", "replies", "warnings", "follow_up", "reply_match", "custom_fields"}

// guestTicketKeys are the Ticket keys a guest receives: a subset of the
// requester's, since a guest has no account and needs only to read their own
// ticket by its tracking number. Plus guestWrapperKeys, which are not Ticket
// fields: the status's name (derived), the conversation, and whether a
// follow-up has been opened (#625). Only the boolean: the guest's new ticket
// has its own link, which goes by mail, so its tracking number is not sent here.
var guestTicketKeys = []string{"tracking_number", "subject", "description", "description_format", "created_at"}
var guestWrapperKeys = []string{"status", "replies", "has_follow_up"}

// RequesterTicketKeys returns a copy of the allowed list.
func RequesterTicketKeys() []string { return append([]string(nil), requesterTicketKeys...) }

// RequesterNeverTicketKeys returns a copy of the explicit never list.
func RequesterNeverTicketKeys() []string { return append([]string(nil), requesterNeverTicketKeys...) }

// RequesterWrapperKeys returns a copy of the wrapper keys a requester keeps.
func RequesterWrapperKeys() []string { return append([]string(nil), requesterWrapperKeys...) }

// RequesterTypeKeys and RequesterItemKeys return the keys withheld when Types or
// Items is not visible to the requester.
func RequesterTypeKeys() []string { return append([]string(nil), requesterTypeKeys...) }
func RequesterItemKeys() []string { return append([]string(nil), requesterItemKeys...) }

// GuestTicketKeys returns a copy of the Ticket keys a guest receives.
func GuestTicketKeys() []string { return append([]string(nil), guestTicketKeys...) }

// FilterForViewer is the exit point for any response that carries tickets. For
// staff and administrators x is returned as it is. A guest is cut to the guest's
// list (FilterForGuest). For anyone else (a requester, or a role this does not
// recognise, or a viewer nobody built: fail closed) x is encoded and, inside
// each top-level object, or each object of a top-level array, only the keys on
// the allowed list and the wrapper keys are kept. That covers one ticket, a list
// of tickets, and a ticket wrapped with extra fields. Values are not rewritten,
// and nested values (replies, custom fields) are not looked into: they are not
// tickets.
//
// v.Levels is what the one policy lets this caller see of the classification
// (catalogue.VisibleLevels): below the category, a level that is not visible is
// not sent, so a requester whose Items is off receives no item_id, in a ticket,
// a list or a wrapped ticket alike. The viewer carries it, so a caller cannot
// send a requester more than the policy allows by omission.
func FilterForViewer(v viewer.Viewer, x any) (any, error) {
	if v.IsStaff() {
		return x, nil
	}
	if v.Kind == viewer.Guest {
		return FilterForGuest(x)
	}
	hidden := map[string]bool{}
	if !v.Levels.Types {
		for _, k := range requesterTypeKeys {
			hidden[k] = true
		}
	}
	if !v.Levels.Types || !v.Levels.Items { // an item hangs under a type
		for _, k := range requesterItemKeys {
			hidden[k] = true
		}
	}
	keep := make([]string, 0, len(requesterTicketKeys)+len(requesterWrapperKeys))
	for _, k := range append(append([]string(nil), requesterTicketKeys...), requesterWrapperKeys...) {
		if !hidden[k] {
			keep = append(keep, k)
		}
	}
	return keepKeys(x, keep)
}

// FilterForGuest is the guest's view of a ticket, a subset of the requester's.
func FilterForGuest(v any) (any, error) {
	return keepKeys(v, append(append([]string(nil), guestTicketKeys...), guestWrapperKeys...))
}

func keepKeys(v any, keep []string) (any, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("encoding response: %w", err)
	}
	allowed := make(map[string]bool, len(keep))
	for _, k := range keep {
		allowed[k] = true
	}
	// UseNumber: a float64 would round an integer above 2^53 on the way through.
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	var top any
	if err := dec.Decode(&top); err != nil {
		return nil, fmt.Errorf("decoding response: %w", err)
	}
	filter := func(o map[string]any) {
		for k := range o {
			if !allowed[k] {
				delete(o, k)
			}
		}
	}
	switch x := top.(type) {
	case map[string]any:
		filter(x)
	case []any:
		for _, e := range x {
			if o, ok := e.(map[string]any); ok {
				filter(o)
			}
		}
	default:
		return v, nil
	}
	out, err := json.Marshal(top)
	if err != nil {
		return nil, fmt.Errorf("encoding filtered response: %w", err)
	}
	return json.RawMessage(out), nil
}

// ── replies ──────────────────────────────────────────────────────────────────

// requesterReplyKeys are the Reply keys a requester receives, derived from what
// the page shows and not from what the API happened to send:
//
//	id, body, body_format, created_at   the message
//	author_name                         who wrote it, never empty (unknownAuthor when there is no name to give)
//	copy_recipient                      null, or {self}: a copy wrote it, and whether that copy is the viewer
var requesterReplyKeys = []string{"id", "body", "body_format", "created_at", "author_name", "copy_recipient"}

// requesterNeverReplyKeys are the Reply keys a requester never receives.
//
//	author_id        names an account: a requester has no route that turns it into more than the name they are given
//	ticket_id        the ticket they are already looking at
//	internal         the answer is always false for them (internal notes are dropped)
//	notify_customer  staff's mail choice
var requesterNeverReplyKeys = []string{"author_id", "ticket_id", "internal", "notify_customer"}

// copyNotesReply is the reply a copy at reply_notes is given: the requester's
// keys, plus internal, so the copy can tell a note it may read from a public
// reply. A requester never gets internal, so requesterReply keeps its own keys.
type copyNotesReply struct {
	requesterReply
	Internal bool `json:"internal"`
}

// unknownAuthor stands in for an author's name a requester cannot be given.
const unknownAuthor = "Unknown user"

// RequesterReplyKeys and RequesterNeverReplyKeys return copies of the lists.
func RequesterReplyKeys() []string { return append([]string(nil), requesterReplyKeys...) }
func RequesterNeverReplyKeys() []string {
	return append([]string(nil), requesterNeverReplyKeys...)
}

// requesterReply is a reply as a requester receives it; its tags are
// requesterReplyKeys (a test holds the two together).
type requesterReply struct {
	ID            uuid.UUID      `json:"id"`
	Body          string         `json:"body"`
	BodyFormat    TextFormat     `json:"body_format"`
	CreatedAt     time.Time      `json:"created_at"`
	AuthorName    string         `json:"author_name"`
	CopyRecipient *CopyRecipient `json:"copy_recipient"`
}

// guestReply is a reply as a guest, or a copy on a link, receives it. It names
// nobody. from_you is true only for the viewer's own words, and side says who
// wrote the reply from the viewer's seat: you, requester, copy or support.
type guestReply struct {
	ID         uuid.UUID  `json:"id"`
	Body       string     `json:"body"`
	BodyFormat TextFormat `json:"body_format"`
	CreatedAt  time.Time  `json:"created_at"`
	FromYou    bool       `json:"from_you"`
	Side       string     `json:"side"`
}

// The sides a link's reply is labelled with.
const (
	sideYou       = "you"
	sideRequester = "requester"
	sideCopy      = "copy"
	sideSupport   = "support"
)

// guestSide is who wrote a reply, from a link viewer's seat. The guest's own link
// (GuestCCID is nil) and a copy's link differ only in which reply is "you": the
// copy's own words on its link, the guest's words on the guest's. A reply with no
// author and no copy row is the guest's (nothing else writes one).
func guestSide(v viewer.Viewer, r Reply) string {
	onCopyLink := v.GuestCCID != uuid.Nil
	switch {
	case r.ByCC:
		if onCopyLink && r.CCID != nil && *r.CCID == v.GuestCCID {
			return sideYou
		}
		return sideCopy
	case r.AuthorID == nil:
		if onCopyLink {
			return sideRequester
		}
		return sideYou
	case r.AuthorIsRequester:
		return sideRequester
	}
	return sideSupport
}

// seesNotes says whether the viewer is shown internal notes. A copy is judged by
// its tier alone (P3): a copy at reply_notes reads the notes, read-only, and no
// other copy does. Anybody else reads them if they are staff or an administrator.
func seesNotes(v viewer.Viewer) bool {
	if v.CC != nil {
		return v.CC.Access == viewer.CCReplyNotes
	}
	return v.IsStaff()
}

// staffCopy is a reply as staff are given it: with the copy's address, when a
// copy wrote it. The side is ByCC, which survives the copy's row being removed,
// so the address is read from the stored column. Staff are never the copy, so
// Self stays false.
func staffCopy(r Reply) Reply {
	if r.ByCC {
		r.CopyRecipient = &CopyRecipient{Email: r.CCEmail}
	}
	return r
}

// requesterCopy is the copy_recipient a requester is given: nothing about who
// the copy is, only whether it is the viewer. A copy's reply is still labelled
// after its row is removed (ByCC); only Self needs the row, and it is then false.
func requesterCopy(v viewer.Viewer, r Reply) *CopyRecipient {
	if !r.ByCC {
		return nil
	}
	return &CopyRecipient{Self: v.CC != nil && r.CCID != nil && v.CC.RowID == *r.CCID}
}

// RepliesFor is the one answer to "which replies, which keys of each".
//
//   - Staff and administrators get every reply as built, with the copy's address
//     where a copy wrote one.
//   - A copy gets the requester's shape (requesterReplyKeys), and the internal
//     notes only at reply_notes (seesNotes).
//   - A requester gets no internal notes and requesterReplyKeys of the rest.
//     A role nobody recognises is a requester (KindOfRole).
//   - Anybody else gets no internal notes and {id, body, body_format, created_at,
//     from_you}: a guest, and also a viewer nobody built or a kind nobody
//     defined, which fail closed to the shape that names no author.
//
// The result is always a list, never null.
func RepliesFor(v viewer.Viewer, replies []Reply) any {
	visible := replies
	if !seesNotes(v) {
		visible = VisibleReplies(replies, user.RoleUser)
	}
	if v.IsStaff() && v.CC == nil {
		out := make([]Reply, 0, len(visible))
		for _, r := range visible {
			out = append(out, staffCopy(r))
		}
		return out
	}
	out := make([]any, 0, len(visible))
	for _, r := range visible {
		out = append(out, replyView(v, r))
	}
	return out
}

// ReplyFor is RepliesFor for one reply, the answer to a write. It is nil for a
// reply the viewer cannot hold: an internal note, for anybody who may not read
// the notes.
func ReplyFor(v viewer.Viewer, r Reply) any {
	if r.Internal && !seesNotes(v) {
		return nil
	}
	if v.IsStaff() && v.CC == nil {
		return staffCopy(r)
	}
	return replyView(v, r)
}

// replyView is a reply as a viewer who is not staff holds it. Only a Requester is
// told who answered; everybody else gets the guest's shape, so a caller that
// forgot to build a viewer cannot be handed a staff member's name.
func replyView(v viewer.Viewer, r Reply) any {
	if v.Kind != viewer.Requester {
		side := guestSide(v, r)
		return guestReply{ID: r.ID, Body: r.Body, BodyFormat: r.BodyFormat, CreatedAt: r.CreatedAt,
			FromYou: side == sideYou, Side: side}
	}
	name := r.AuthorName
	if name == "" {
		name = unknownAuthor
	}
	rr := requesterReply{ID: r.ID, Body: r.Body, BodyFormat: r.BodyFormat, CreatedAt: r.CreatedAt, AuthorName: name,
		CopyRecipient: requesterCopy(v, r)}
	if v.CC != nil && seesNotes(v) {
		return copyNotesReply{requesterReply: rr, Internal: r.Internal}
	}
	return rr
}

// ── attachments ──────────────────────────────────────────────────────────────

// requesterAttachmentKeys are the attachment keys a requester receives: what
// the page shows of a file, including the scanner's finding (a quarantined file
// is theirs to be told about) and the free link to a public report.
var requesterAttachmentKeys = []string{
	"id", "filename", "mime_type", "size_bytes", "created_at",
	"detected_mime", "sha256", "virus_name", "mismatch", "reputation_url", "quarantined",
}

// requesterNeverAttachmentKeys are the keys a requester never receives.
//
//	ticket_id   the ticket they are already looking at
//	reputation  the paid verdict, a staff triage tool: a customer refreshing their own ticket must not spend the operator's allowance, and it is not theirs to read
var requesterNeverAttachmentKeys = []string{"ticket_id", "reputation"}

// RequesterAttachmentKeys and RequesterNeverAttachmentKeys return copies of the lists.
func RequesterAttachmentKeys() []string {
	return append([]string(nil), requesterAttachmentKeys...)
}
func RequesterNeverAttachmentKeys() []string {
	return append([]string(nil), requesterNeverAttachmentKeys...)
}

// AttachmentView is an attachment as staff receive it: the row, plus the one
// derived key both surfaces carry.
type AttachmentView struct {
	Attachment
	// Quarantined is virus_name being set, spelled out so a client does not
	// have to know that is what the column means.
	Quarantined bool `json:"quarantined"`
}

// AttachmentsFor is the one answer to "which keys of an attachment": staff get
// the row as built plus quarantined; anybody else gets requesterAttachmentKeys.
// A list, never null. Nothing here reads the file's bytes or its path
// (Attachment.StoragePath is never on the wire).
func AttachmentsFor(v viewer.Viewer, atts []Attachment) any {
	views := make([]AttachmentView, len(atts))
	for i, a := range atts {
		views[i] = AttachmentView{Attachment: a, Quarantined: a.VirusName != nil}
	}
	if v.IsStaff() {
		return views
	}
	out, err := keepKeys(views, requesterAttachmentKeys)
	if err != nil {
		return []any{} // never the unfiltered rows
	}
	return out
}

// AttachmentFor is AttachmentsFor for one file, the answer to an upload: the
// same keys, kept by the same list, so the 201 cannot carry one the list does
// not. It fails closed to an empty object, never the unfiltered row.
func AttachmentFor(v viewer.Viewer, a Attachment) any {
	view := AttachmentView{Attachment: a, Quarantined: a.VirusName != nil}
	if v.IsStaff() {
		return view
	}
	out, err := keepKeys(view, requesterAttachmentKeys)
	if err != nil {
		return map[string]any{}
	}
	return out
}

// ── links ────────────────────────────────────────────────────────────────────

// LinksFor is the one answer to "which links": staff data on every surface, so
// anybody who is not staff or an administrator is given none (the REST route
// refuses them before it gets here; MCP get_ticket asks and is told none).
//
// A staff member in scope (#391) is given only the links whose BOTH ends they
// may see, by the same rule as every other surface: canView says whether the
// viewer may open the ticket with one id (ticket.CanView, on the ticket read for
// it). Each id is asked about once. An administrator, and a staff member with
// scope enforcement off, see every ticket (CanView), so nobody is asked. A fault in canView is returned, never
// read as "invisible": an outage must not look like an empty panel.
func LinksFor(v viewer.Viewer, links []TicketLink, canView func(uuid.UUID) (bool, error)) ([]TicketLink, error) {
	if !v.IsStaff() {
		return []TicketLink{}, nil
	}
	if v.Kind == viewer.Admin || !v.Scope.Enforced {
		return links, nil
	}
	seen := map[uuid.UUID]bool{}
	visible := func(id uuid.UUID) (bool, error) {
		if ok, known := seen[id]; known {
			return ok, nil
		}
		ok, err := canView(id)
		if err != nil {
			return false, err
		}
		seen[id] = ok
		return ok, nil
	}
	out := make([]TicketLink, 0, len(links))
	for _, l := range links {
		src, err := visible(l.SourceTicketID)
		if err != nil {
			return nil, err
		}
		dst, err := visible(l.TargetTicketID)
		if err != nil {
			return nil, err
		}
		if src && dst {
			out = append(out, l)
		}
	}
	return out, nil
}

// AuditEntriesFor is a ticket's audit feed as far as v may read it, when it names
// another ticket v may not open. A link entry is left out whole, since "a link
// was added" alone says such a ticket exists. A follow-up's "created" entry stays
// and loses follow_up_of. LinksFor decides both, so the feed and the links list
// cannot disagree. An id that cannot be read is treated as one v may not open.
func AuditEntriesFor(v viewer.Viewer, entries []audit.Entry, canView func(uuid.UUID) (bool, error)) ([]audit.Entry, error) {
	if v.Kind == viewer.Admin || (v.IsStaff() && !v.Scope.Enforced) {
		return entries, nil // they see every ticket
	}
	var links []TicketLink
	for _, e := range entries {
		if other, ok := auditedOtherTicket(e); ok {
			links = append(links, TicketLink{SourceTicketID: e.EntityID, TargetTicketID: other})
		}
	}
	links, err := LinksFor(v, links, canView)
	if err != nil {
		return nil, err
	}
	shown := make(map[uuid.UUID]bool, len(links))
	for _, l := range links {
		shown[l.TargetTicketID] = true
	}
	out := make([]audit.Entry, 0, len(entries))
	for _, e := range entries {
		other, ok := auditedOtherTicket(e)
		hidden := !ok || !shown[other]
		switch {
		case e.Action == AuditActionLinked || e.Action == AuditActionUnlinked:
			if hidden {
				continue
			}
		case hidden && e.After["follow_up_of"] != nil:
			e.After = maps.Clone(e.After) // the store's map is not ours to edit
			delete(e.After, "follow_up_of")
		}
		out = append(out, e)
	}
	return out, nil
}

// auditedOtherTicket reads the other ticket an entry names: the far end of a link
// entry (auditLink), or the original of a follow-up.
func auditedOtherTicket(e audit.Entry) (uuid.UUID, bool) {
	var id any
	switch e.Action {
	case AuditActionLinked:
		id = e.After["target_ticket_id"]
	case AuditActionUnlinked:
		id = e.Before["target_ticket_id"]
	default:
		id = e.After["follow_up_of"]
	}
	s, _ := id.(string)
	other, err := uuid.Parse(s)
	return other, err == nil
}
