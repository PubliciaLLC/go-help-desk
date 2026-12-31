package notify

import (
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf16"

	"github.com/google/uuid"

	"github.com/publiciallc/go-help-desk/backend/internal/database/authstore"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/notification"
)

// Format is the value of webhook_configs.payload_format.
type Format string

const (
	FormatRaw     Format = "raw"
	FormatSlack   Format = "slack"
	FormatTeams   Format = "teams"
	FormatDiscord Format = "discord"
	FormatJIRA    Format = "jira"
)

// Formats is what the admin handler validates a payload_format against.
// Order is the UI order.
var Formats = []Format{FormatRaw, FormatSlack, FormatTeams, FormatDiscord, FormatJIRA}

// IsValid reports whether f is one of Formats.
func (f Format) IsValid() bool {
	for _, v := range Formats {
		if f == v {
			return true
		}
	}
	return false
}

// renderer turns one lifecycle event into the body a service's incoming
// webhook expects. It has no network and no store: given the same summary it
// returns the same bytes, which is what makes it testable without a live
// target and what keeps the raw format untouched by any of this.
type renderer func(s summary) ([]byte, error)

// renderers is keyed by Format. FormatRaw is deliberately absent: the
// absence of a renderer for it IS raw behaviour, so bodyFor's raw path below
// has no branch added to the existing marshal-and-send flow.
var renderers = map[Format]renderer{
	FormatSlack:   renderSlack,
	FormatTeams:   renderTeams,
	FormatDiscord: renderDiscord,
	FormatJIRA:    renderJIRA,
}

// summary is the one intermediate representation every chat/ITSM renderer
// reads. Renderers never touch notification.Event.Payload directly — that
// keeps "what a chat message may contain" a decision made in exactly one
// place (summarize), rather than re-derived, and possibly re-broken, in each
// of the four renderers.
type summary struct {
	Event      notification.EventType
	TicketID   uuid.UUID
	Ref        string // tracking number, or the ticket id when none is known
	Tracking   string // the tracking number itself, "" when none is known (JIRA wants no stand-in)
	Headline   string // per-event line; see headline()
	Subject    string // "" when the event does not carry one
	Body       string // public reply body only, truncated to 1000 runes; "" otherwise
	StatusName string // ticket.status_changed only
	Internal   bool
	URL        string // baseURL + "/tickets/" + TicketID — the staff link, never the guest one

	// Also names the other kinds of the change under the headline, as
	// "Also: assigned, priority changed" (#506). Kinds only, never values: a
	// status or group NAME would be content. "" when the change is one kind.
	Also string

	// Classification and Holder are where a new ticket landed, each a line of
	// plain text or "": "Hardware > Printer", then "Group: IT Support · Assignee:
	// Jordan Blake" or "Unassigned". Only on ticket.created until a layout can
	// ask for them on other events, and only once their names have been read.
	// A layout puts them in a message (Slack and Teams show them by default);
	// each renderer escapes them for itself.
	Classification string
	Holder         string

	// PriorityText is the ticket's priority as a line ("Priority: High") and
	// StatusText its status ("Status: In Progress"), each "" when the event has
	// nothing to say (no ticket state, or no status kind among the hook's kinds).
	// A layout puts them in a message; no default layout does.
	PriorityText string
	StatusText   string

	// Layout is the lines the message carries and their order (#697). Nil is
	// "the format's default for this event" (DefaultLayout): absent IS default,
	// so a summary built with no layout renders the message as it always was.
	Layout *notification.MessageLayout

	// Extra fields the JIRA body needs and no chat renderer reads. Kept on
	// summary rather than read off Payload in format_jira.go so every
	// renderer still goes through the one function that decides what a
	// Payload key is allowed to become a rendered field.
	Priority       string // ticket.created only
	LinkedTicketID string // ticket.linked and ticket.unlinked only
	LinkType       string // ticket.linked and ticket.unlinked only

	OccurredAt time.Time
}

// summarize builds the shared intermediate representation for all four
// chat/ITSM renderers from one lifecycle event.
//
// The internal-note rule is enforced here, once: Payload["ReplyBody"] is
// read only when Payload["internal"] is not true. AddReply already omits
// ReplyBody from the event for an internal note (see
// internal/domain/ticket/service.go), so this is belt-and-braces — a
// renderer cannot emit body content the summary does not hold, and the
// summary will not hold one for an internal note even if some future caller
// puts it in the payload anyway.
func summarize(ev notification.Event, baseURL string) summary {
	internal, _ := ev.Payload["internal"].(bool)
	// A note is internal by definition; do not rely on the flag being present.
	if ev.Type == notification.EventTicketNoteAdded {
		internal = true
	}

	// Reply text goes only to a hook that subscribes to replies. An event now
	// announces a whole change (#506), and its Payload still holds the reply of a
	// reply that also reopened; ev.Kinds is already cut down to what this hook
	// subscribes to (forHook), so a hook on ticket.reopened alone gets its
	// message without the text, as in 1.2.x.
	var body string
	if !internal && slices.Contains(ev.AllKinds(), notification.EventTicketReplied) {
		if b, ok := ev.Payload["ReplyBody"].(string); ok {
			body = truncateRunes(b, 1000)
		}
	}

	var priority, linkedTicketID, linkType string
	switch ev.Type {
	case notification.EventTicketCreated:
		if p, ok := ev.Payload["Priority"].(string); ok {
			priority = p
		}
	case notification.EventTicketLinked, notification.EventTicketUnlinked:
		// target_id is a uuid.UUID and link_type is a ticket.LinkType (a
		// defined string type); this package does not import
		// internal/domain/ticket, so %v is used rather than a type
		// assertion — both types implement String()/have a string
		// underlying type, so %v renders exactly the value each would
		// format as on its own.
		if v, ok := ev.Payload["target_id"]; ok {
			linkedTicketID = fmt.Sprintf("%v", v)
		}
		if v, ok := ev.Payload["link_type"]; ok {
			linkType = fmt.Sprintf("%v", v)
		}
	}

	classification, holder := placementLines(ev)
	status := statusFor(ev)

	return summary{
		Event:          ev.Type,
		TicketID:       ev.TicketID,
		Ref:            ref(ev),
		Tracking:       trackingOf(ev),
		Headline:       headlineFor(ev, internal, linkedTicketID, linkType),
		Also:           alsoLine(ev),
		Classification: classification,
		Holder:         holder,
		PriorityText:   priorityLine(ev),
		StatusText:     statusLine(status),
		Subject:        sanitizeSubject(ev.Subject),
		Body:           body,
		StatusName:     status,
		Internal:       internal,
		URL:            strings.TrimRight(baseURL, "/") + "/tickets/" + ev.TicketID.String(),
		Priority:       priority,
		LinkedTicketID: linkedTicketID,
		LinkType:       linkType,
		OccurredAt:     ev.OccurredAt,
	}
}

// chatLine is one line of a chat message, as plain text a renderer escapes. The
// field says what it is, because a renderer styles some (Teams sets the
// classification and holder quietly) and quotes one (the reply).
type chatLine struct {
	Field notification.MessageField
	Text  string
}

// layout is the layout the message of format f is built from: the one the
// summary carries, or the format's default for its event.
func (s summary) layout(f Format) notification.MessageLayout {
	if s.Layout != nil {
		return *s.Layout
	}
	return DefaultLayout(f, s.Event)
}

// lines is the lines of l that have something to say, in the layout's order. A
// field with no text (a created ticket's holder when its names were not read, a
// reply line on an event with no public reply) is not a blank line, it is no
// line.
func (s summary) lines(l notification.MessageLayout) []chatLine {
	var out []chatLine
	for _, f := range l.Lines {
		var text string
		switch f {
		case notification.FieldClassification:
			text = s.Classification
		case notification.FieldHolder:
			text = s.Holder
		case notification.FieldPriority:
			text = s.PriorityText
		case notification.FieldStatus:
			text = s.StatusText
		case notification.FieldChanges:
			text = s.Also
		case notification.FieldReply:
			text = s.Body
		}
		if text != "" {
			out = append(out, chatLine{Field: f, Text: text})
		}
	}
	return out
}

// placementNameLimit caps one name in a placement line. Names are written by
// administrators, but they end up in somebody else's message.
const placementNameLimit = 100

// placementLines is where the ticket is, for a message whose layout asks for it:
// the classification as "Category > Type > Item" (only the levels with a
// name), and who holds it as "Group: G · Assignee: A" (only the parts that
// have one), or "Unassigned" when the ticket holds nothing. Plain text, "" for
// a part that has nothing to say, and both "" for a ticket whose placement has
// not been read.
//
// Any event can carry them (#697): Slack and Teams show them on ticket.created
// by default, and a layout can ask for them on any other. The lines are built
// whenever the names were read, and shown only by a layout that has them.
//
// Who holds the ticket is shown to every hook whose layout asks for it, whatever
// it subscribes to: it is a fact about the ticket (on a creation, as filed:
// routing assigns inside the create, and the ids are the committed ones), not a
// separate change the hook did not ask about. A ticket whose assignee has an id
// and no readable name (a deleted account) adds nothing to the line, and is
// never "Unassigned": it was assigned. Unassigned is decided from the ids, never
// from a missing name.
func placementLines(ev notification.Event) (classification, holder string) {
	p := ev.Placement
	if p == nil {
		return "", ""
	}
	var levels []string
	for _, n := range []string{p.Category, p.Type, p.Item} {
		if n = placementName(n); n != "" {
			levels = append(levels, n)
		}
	}
	return strings.Join(levels, " > "), holderLine(ev, p)
}

func holderLine(ev notification.Event, p *notification.Placement) string {
	if ev.Ticket == nil {
		return ""
	}
	held := ev.Ticket.AssigneeUserID != nil || ev.Ticket.AssigneeGroupID != nil
	if !held {
		return "Unassigned"
	}
	var parts []string
	if g := placementName(p.Group); g != "" {
		parts = append(parts, "Group: "+g)
	}
	if a := placementName(p.Assignee); a != "" {
		parts = append(parts, "Assignee: "+a)
	}
	return strings.Join(parts, " · ")
}

// placementName is one name as one short line: any run of whitespace, line
// breaks and Unicode line separators included, is one space (a break would forge
// a line of the message), and no more than placementNameLimit characters.
func placementName(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > placementNameLimit {
		return string(r[:placementNameLimit]) + "…"
	}
	return s
}

// priorityLine is the ticket's priority as a line, from the state the row holds.
// It is an enum word ("high"), shown with a capital. "" for a row with no ticket
// state (queued before #413): never a guess.
func priorityLine(ev notification.Event) string {
	if ev.Ticket == nil {
		return ""
	}
	p := []rune(placementName(ev.Ticket.Priority))
	if len(p) == 0 {
		return ""
	}
	p[0] = unicode.ToUpper(p[0])
	return "Priority: " + string(p)
}

// statusLine is the status name statusFor allowed as a line, one line however
// the administrator wrote it.
func statusLine(status string) string {
	if status = placementName(status); status == "" {
		return ""
	}
	return "Status: " + status
}

// kindPhrases word a kind for the "Also" line.
var kindPhrases = map[notification.EventType]string{
	notification.EventTicketCreated:         "created",
	notification.EventTicketReopened:        "reopened",
	notification.EventTicketResolved:        "resolved",
	notification.EventTicketClosed:          "closed",
	notification.EventTicketStatusChanged:   "status changed",
	notification.EventTicketAssigned:        "assigned",
	notification.EventTicketPriorityChanged: "priority changed",
	notification.EventTicketClassified:      "reclassified",
	notification.EventTicketReplied:         "replied",
	notification.EventTicketNoteAdded:       "note added",
	notification.EventTicketLinked:          "linked",

	notification.EventTicketUnlinked:        "unlinked",
	notification.EventTicketAttachmentAdded: "attachment added",
	notification.EventTicketFollowed:        "followed",
	notification.EventTicketUnfollowed:      "unfollowed",
}

// alsoLine is the one line under the headline that names the change's other
// kinds, the ones the headline (the hook's own name for the change) does not.
func alsoLine(ev notification.Event) string {
	var words []string
	for _, k := range ev.Kinds {
		if k == ev.Type {
			continue
		}
		if w, ok := kindPhrases[k]; ok {
			words = append(words, w)
		}
	}
	if len(words) == 0 {
		return ""
	}
	return "Also: " + strings.Join(words, ", ")
}

// statusFor is the status name a message may carry: only for a hook whose
// cut-down kinds include a status kind. A hook subscribed to ticket.assigned
// alone must not learn the status of a change that also moved it.
func statusFor(ev notification.Event) string {
	for _, k := range ev.AllKinds() {
		switch k {
		case notification.EventTicketStatusChanged, notification.EventTicketResolved,
			notification.EventTicketClosed, notification.EventTicketReopened:
			return ev.StatusName
		}
	}
	return ""
}

// ref prefers the typed TrackingNumber field (set at every dispatch site),
// falls back to the payload key of the same name for any event that
// predates that, and falls back to the ticket id so a renderer never has to
// handle an empty reference.
func ref(ev notification.Event) string {
	if tn := trackingOf(ev); tn != "" {
		return tn
	}
	return ev.TicketID.String()
}

// trackingOf is the tracking number alone, "" when the event has none. A
// field that means "tracking number" (JIRA's) must not be handed a ticket id.
func trackingOf(ev notification.Event) string {
	if ev.TrackingNumber != "" {
		return ev.TrackingNumber
	}
	if tn, ok := ev.Payload["TrackingNumber"].(string); ok && tn != "" {
		return tn
	}
	return ""
}

// headlineFor is the headline of ev: headline, except that an sla.breached that
// also names a target at risk says so (#670). The list is read off Payload, where
// the raw body carries it too, so a replay from the history says the same; it is
// a []string as raised and a []any once it has been through the outbox.
func headlineFor(ev notification.Event, internal bool, linkedTicketID, linkType string) string {
	if ev.Type == notification.EventSLABreached && listLen(ev.Payload["at_risk_targets"]) > 0 {
		return "SLA breached; another target at risk"
	}
	return headline(ev.Type, ev.StatusName, internal, linkedTicketID, linkType)
}

func listLen(v any) int {
	switch l := v.(type) {
	case []string:
		return len(l)
	case []any:
		return len(l)
	}
	return 0
}

// headline is the one-line summary every format leads with.
func headline(t notification.EventType, statusName string, internal bool, linkedTicketID, linkType string) string {
	switch t {
	case notification.EventTicketCreated:
		return "New ticket"
	case notification.EventTicketNoteAdded:
		return "Internal note added"
	case notification.EventTicketReplied:
		if internal {
			return "Internal note added"
		}
		return "New reply"
	case notification.EventTicketStatusChanged:
		if statusName == "" {
			return "Status changed"
		}
		return "Status changed to " + statusName
	case notification.EventTicketAssigned:
		return "Assigned"
	// Kinds only, no value: the priority, category and type names are content,
	// and Priority is rendered for ticket.created alone.
	case notification.EventTicketPriorityChanged:
		return "Priority changed"
	case notification.EventTicketClassified:
		return "Reclassified"
	case notification.EventTicketResolved:
		return "Resolved"
	case notification.EventTicketClosed:
		return "Closed"
	case notification.EventTicketReopened:
		return "Reopened"
	case notification.EventTicketLinked:
		return fmt.Sprintf("Linked to %s (%s)", linkedTicketID, linkType)
	case notification.EventTicketUnlinked:
		return fmt.Sprintf("Unlinked from %s (%s)", linkedTicketID, linkType)
	case notification.EventTicketAttachmentAdded:
		return "Attachment added"
	// The person is an id on the event, and a chat message does not look one up.
	case notification.EventTicketFollowed:
		return "Ticket followed"
	case notification.EventTicketUnfollowed:
		return "Ticket unfollowed"
	// Neither names a target or a policy: the receiver has the ids.
	case notification.EventSLABreached:
		return "SLA breached"
	case notification.EventSLAAtRisk:
		return "SLA at risk"
	default:
		return string(t)
	}
}

// sanitizeSubject strips CR/LF from a reporter-controlled subject before any
// renderer sees it. Every chat renderer treats the subject as one line
// within a fixed, known set of lines (headline+subject, optional quoted
// body, URL); a subject containing a newline could otherwise forge an
// extra line — e.g. a fake bolded "event line" in Discord or Slack — that
// reads as if the server emitted it. Replacing with a space, rather than
// deleting, avoids running two words together.
func sanitizeSubject(s string) string {
	s = strings.ReplaceAll(s, "\r\n", " ")
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	return s
}

// escapeChatMarkdown neutralizes the markdown control characters common to
// Teams' Adaptive Card TextBlock and Discord's message content, so
// reporter-controlled text (ticket Subject, reply Body) cannot become a
// masked link ("[text](url)"), a heading, a code span, bold/italic/strike
// markers, or a table pipe when either renderer parses it. Backslash-escaping
// is the standard escape both renderers honour: it turns the character into
// literal text instead of markup.
//
// Slack does not use this — its mrkdwn has no "[text](url)" link syntax (a
// link there requires the "<url|text>" form the renderer itself constructs),
// and it has its own escaping (slackEscape) for the characters that *are*
// special to it (&, <, >).
//
// The backslash itself is escaped too, or one typed before a special character
// would use up the backslash written here.
//
// ">" is only special at the start of a line (blockquote syntax), so it is
// escaped only there; escaping it mid-sentence would be visible noise for no
// security benefit.
func escapeChatMarkdown(s string) string {
	var b strings.Builder
	atLineStart := true
	for _, r := range s {
		switch r {
		case '\\', '[', ']', '(', ')', '*', '_', '~', '`', '|', '#':
			b.WriteByte('\\')
			b.WriteRune(r)
			atLineStart = false
		case '>':
			if atLineStart {
				b.WriteByte('\\')
			}
			b.WriteRune(r)
			atLineStart = false
		case '\n':
			b.WriteRune(r)
			atLineStart = true
		case ' ', '\t':
			b.WriteRune(r)
			// leading whitespace does not end "line start" — markdown
			// blockquotes tolerate up to three leading spaces.
		default:
			b.WriteRune(r)
			atLineStart = false
		}
	}
	return b.String()
}

// chatLines makes every character a chat product may break a line at a "\n", so
// the quote mark written after each line break reaches every line of a reply.
var chatLines = strings.NewReplacer("\r\n", "\n", "\r", "\n", "\v", "\n", "\f", "\n", "\u0085", "\n", "\u2028", "\n", "\u2029", "\n")

// quoteLines is a reply's text, already escaped, with each line after the first
// marked as part of the quote.
func quoteLines(s string) string { return strings.ReplaceAll(s, "\n", "\n> ") }

// truncateRunes caps a body at n runes rather than n bytes, so multi-byte
// text is not sliced mid-character.
func truncateRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}

// bodyFor picks the bytes a hook receives. raw (and "", for a row written
// before the payload_format column existed) returns the pre-marshalled
// event untouched — the existing marshal-and-send path gains no branch.
// An unrecognised format is refused rather than silently sent as raw: a
// Slack URL fed the full raw JSON is a delivery bug, not a fallback.
func bodyFor(hook authstore.WebhookConfig, ev notification.Event, raw []byte, baseURL string) ([]byte, error) {
	f := Format(hook.PayloadFormat)
	if f == "" || f == FormatRaw {
		return raw, nil
	}
	r, ok := renderers[f]
	if !ok {
		return nil, fmt.Errorf("webhook %s: unknown payload_format %q", hook.ID, hook.PayloadFormat)
	}
	s := summarize(ev, baseURL)
	if l, ok := hook.MessageLayouts[ev.Type]; ok {
		s.Layout = &l
	}
	return r(s)
}

// utf16Len returns the number of UTF-16 code units needed to encode s.
// Each rune takes either 1 or 2 units (surrogates for code points outside BMP).
func utf16Len(s string) int {
	count := 0
	for _, r := range s {
		count += utf16.RuneLen(r)
	}
	return count
}

// truncateUTF16 returns the longest prefix of s that fits within n UTF-16 code
// units, never splitting a rune. Returns s itself if it is already short enough.
func truncateUTF16(s string, n int) string {
	if n < 0 {
		n = 0
	}
	units := 0
	for i, r := range s {
		rlen := utf16.RuneLen(r)
		if units+rlen > n {
			return s[:i]
		}
		units += rlen
	}
	return s
}
