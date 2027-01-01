package notification

import (
	"context"
	"time"

	"github.com/google/uuid"
)

// EventType identifies the kind of thing that happened to a ticket.
type EventType string

const (
	EventTicketCreated       EventType = "ticket.created"
	EventTicketAssigned      EventType = "ticket.assigned"
	EventTicketStatusChanged EventType = "ticket.status_changed"
	// EventTicketReplied is a customer-visible reply only. A staff-only note
	// is EventTicketNoteAdded, so a subscriber can ask for one without the
	// other (#448).
	EventTicketReplied   EventType = "ticket.replied"
	EventTicketNoteAdded EventType = "ticket.note_added"
	EventTicketResolved  EventType = "ticket.resolved"
	EventTicketClosed    EventType = "ticket.closed"
	EventTicketReopened  EventType = "ticket.reopened"
	EventTicketLinked    EventType = "ticket.linked"

	// EventTicketUnlinked, EventTicketAttachmentAdded, EventTicketFollowed and
	// EventTicketUnfollowed are writes that announced nothing before (#630).
	// Followed and unfollowed are opt-in (OptInWebhookEvents): personal, so a
	// hook gets them only by listing them. Their payloads carry ids:
	// target_id and link_type, attachment_id, and user_id.
	EventTicketUnlinked        EventType = "ticket.unlinked"
	EventTicketAttachmentAdded EventType = "ticket.attachment_added"
	EventTicketFollowed        EventType = "ticket.followed"
	EventTicketUnfollowed      EventType = "ticket.unfollowed"

	// EventTicketPriorityChanged and EventTicketClassified (category, type or
	// item) are raised by changes that announced nothing before (#506). Both
	// are names a webhook can subscribe to; neither carries an id on the wire.
	EventTicketPriorityChanged EventType = "ticket.priority_changed"
	EventTicketClassified      EventType = "ticket.classified"

	// EventGuestLinkResent is a guest asking for a fresh access link, which is
	// not a change to the ticket. It exists so the mail goes out through the
	// one path that sends mail, rather than giving the HTTP layer a mailer of
	// its own.
	EventGuestLinkResent EventType = "guest.link_resent"

	// EventRegistrationVerify queues a signup's verification email (#348).
	// Its payload is only {"pending_id": "<uuid>"}; the address and token are
	// read from the pending registration when the email is sent. Never a
	// webhook event, and no ticket.
	EventRegistrationVerify EventType = "registration.verify"

	// EventPasswordResetRequested queues a "forgot password" request (#451).
	// It carries only the address that was typed, in Recipient; whether that
	// address has an account that may be mailed is decided when the mail would
	// be sent, and the link's token is made then, so it is never stored in the
	// outbox. Never a webhook event, no ticket, and not for the email channel:
	// it travels on "verification" with the signup mail.
	EventPasswordResetRequested EventType = "password.reset_requested"

	// EventStaffAssigned, EventStaffRequesterReplied and EventStaffReopened are
	// the email a staff member gets about a ticket (#441, #464). They are made
	// from EventTicketAssigned, a requester's EventTicketReplied and
	// EventTicketReopened, one per person to be mailed, by
	// notify.StaffFanout, and never dispatched by domain code. Not webhook
	// events: a webhook subscriber already has the events they derive from.
	EventStaffAssigned         EventType = "staff.assigned"
	EventStaffRequesterReplied EventType = "staff.requester_replied"
	EventStaffReopened         EventType = "staff.reopened"

	// EventStaffSLABreached and EventStaffSLAAtRisk are the mail a staff member
	// gets from an sla.breached or sla.at_risk event (#670), made the same way
	// and, like the three above, never webhook events.
	EventStaffSLABreached EventType = "staff.sla_breached"
	EventStaffSLAAtRisk   EventType = "staff.sla_at_risk"

	// EventSLABreached and EventSLAAtRisk are raised only by the SLA sweep
	// (#670), at most one per ticket per pass: the sweep has just stamped a
	// breach, or a target reaching 80%. Their Payload carries targets (and
	// at_risk_targets on a breach), policy_id and record_id, and no actor.
	EventSLABreached EventType = "sla.breached"
	EventSLAAtRisk   EventType = "sla.at_risk"

	// EventTicketCCAdded names a copy recipient being added (#696). It is
	// internal: the "you were copied" mail and the requester's notice are rows
	// made from it, and no hook is ever told of it, so it is in neither
	// KindOrder nor WebhookEvents.
	EventTicketCCAdded EventType = "ticket.cc_added"

	// EventTicketRequesterChanged names the new requester of a ticket, who is
	// told the ticket has been moved to them (#1124). It is internal: the mail is
	// the one row made from it, and no hook is told of it, so it is in neither
	// KindOrder nor WebhookEvents.
	EventTicketRequesterChanged EventType = "ticket.requester_changed"
)

// EventAccountCreated queues the mail that tells an imported person their
// account exists (#876). Its payload is {"user_id": "<uuid>", "sso": bool}: no
// address, name or credential. The account is read when the mail is sent. It is
// written in the transaction that creates the account, travels on
// "verification" with the other account mail, and is never a webhook event.
const EventAccountCreated EventType = "account.created"

// IsSLA reports whether e is one of the two events the SLA sweep raises.
func (e EventType) IsSLA() bool { return e == EventSLABreached || e == EventSLAAtRisk }

// SLATarget names one of a ticket's two SLA targets, as an event lists it.
type SLATarget string

const (
	SLATargetResponse   SLATarget = "response"
	SLATargetResolution SLATarget = "resolution"
)

// SLAAlert is what an SLA event says, as enums: the targets that breached and
// the ones that reached 80% while still outstanding, each in the order response
// then resolution. A typed field, not Payload keys, because email never reads
// Payload.
type SLAAlert struct {
	Breached []SLATarget `json:"breached,omitempty"`
	AtRisk   []SLATarget `json:"at_risk,omitempty"`
}

// Event carries the data for a single lifecycle event on a ticket.
type Event struct {
	Type       EventType
	TicketID   uuid.UUID
	ActorID    *uuid.UUID     // nil for system-generated events
	Payload    map[string]any // event-specific data; do not rely on type assertions in domain code
	OccurredAt time.Time

	// TrackingNumber and Recipient are the only two values an email is allowed
	// to carry, and both must be read off the persisted ticket rather than out
	// of Payload.
	//
	// Payload is a free-form map that mixes in whatever the request supplied —
	// the subject line, the reply body, a guest's address. An email built from
	// it is a message this server sends, from its own domain, containing text
	// somebody else chose: content spoofing, CWE-640. Passing these two as
	// typed fields keeps that mixing impossible rather than merely discouraged.
	//
	// Both are excluded from JSON so the webhook payload shape is unchanged and
	// so a webhook subscriber does not gain a customer's address.
	TrackingNumber string `json:"-"`
	Recipient      string `json:"-"`

	// GuestToken is the raw access token minted for this change, when the
	// recipient is a guest. It is the guest's whole credential, so it is
	// excluded from JSON like the two above — a webhook subscriber receiving
	// one would hold the customer's access to their own ticket.
	GuestToken string `json:"-"`

	// QueuedAt is when the row being delivered was queued, set by the worker and
	// never stored in the event. Making a link removes only links that existed
	// then, so an older mail retried for a day cannot kill a newer mail's link.
	// Zero outside the worker.
	QueuedAt time.Time `json:"-"`

	// GuestLink marks an event whose email should carry a fresh guest link.
	// The link is created when the email is sent, by ticket.Service's
	// IssueGuestLink, so the raw token is never stored in the outbox (#164).
	// Excluded from JSON like GuestToken: a webhook has no use for it.
	GuestLink bool `json:"-"`

	// FollowUp marks a ticket.created that is a follow-up of a closed ticket
	// (#625), so its mail says "we have opened a new ticket to follow up on
	// your earlier one" and not "we have received your ticket". A typed field,
	// not a Payload key, because email never reads Payload; the outbox codec
	// stores it. Excluded from JSON like GuestLink: the webhook body is
	// unchanged.
	FollowUp bool `json:"-"`

	// SLA is what an sla.breached or sla.at_risk event says (#670), for the
	// staff mail that names the targets. Nil on every other event. Stored by
	// the outbox codec like FollowUp and excluded from JSON like it: the
	// webhook body carries the same facts as Payload keys.
	SLA *SLAAlert `json:"-"`

	// Copy recipients (#696), ids only: an address is read when the mail is
	// sent. CCMail are the copies mailed about this change (the writer of a
	// reply excluded by the splitter); CCAdded are the copies this change added;
	// CCNotifyRequester asks that the requester be told a copy was added on
	// their behalf; CCWriter is the copy who wrote the change, uuid.Nil for none.
	// Excluded from JSON: the webhook body does not change.
	CCMail            []uuid.UUID `json:"-"`
	CCAdded           []uuid.UUID `json:"-"`
	CCNotifyRequester bool        `json:"-"`
	// CCRequesterGuest says the requester of a CCNotifyRequester notice is a guest,
	// so the notice names the request page (/track) and not a sign-in link. Stored
	// by the outbox codec; excluded from JSON like the rest of the copy fields.
	CCRequesterGuest bool      `json:"-"`
	CCWriter         uuid.UUID `json:"-"`
	// CCFromCopy is set when a copy, acting as itself, made the change: the domain
	// sets it on the change, and the splitter copies it onto each copy row, which
	// is then charged to the copy budget (R2). A staff member who holds a copy row
	// is CCWriter but does not set it (SF-1).
	CCFromCopy bool `json:"-"`
	// CCStaff are the staff accounts the change mails, set on a copy's row by the
	// splitter, so a copy who is one of them is not mailed twice (S3).
	CCStaff []uuid.UUID `json:"-"`
	// CCReadOnly is set on a copy's mail at send time, never stored: the copy
	// reads the ticket and cannot reply, so its mail ends with the notice.
	CCReadOnly bool `json:"-"`
	// CCAddedByRequester is set on a copy's mail at send time, never stored: the
	// copy's row was added by the requester (not by staff), so its notice names
	// the person who opened the ticket rather than the help desk (S5).
	CCAddedByRequester bool `json:"-"`

	// Kinds is everything that happened in the change this event announces,
	// as the existing event names, in KindOrder (#506). Consumers match on it:
	// a hook fires when any kind is one it subscribes to. Empty on an event
	// raised the old way and on the rows made by splitting a change (a staff.*
	// row, the requester's mail row): AllKinds then reads it as [Type].
	// Excluded from JSON: the webhook body does not change.
	Kinds []EventType `json:"-"`

	// Changes is each field that moved, from and to, ids and enums only
	// (never text). Excluded from JSON like Kinds.
	Changes []Change `json:"-"`

	// Ticket is the ticket as committed, for the webhook filter and for staff
	// mail (who holds it now). It replaces the Attrs, AssigneeUserID and
	// AssigneeGroupID fields, which were each a part of it. Nil means "not
	// known": an event that names no ticket. Excluded from JSON like Kinds.
	Ticket *TicketState `json:"-"`

	// RoutedAssignment marks an assignment that routing made inside a create,
	// not the person who filed the ticket. Two things read it: staff mail skips
	// "nobody is mailed about their own action" for it (routing picked the
	// assignee, they did not, and a creator the routing assigned to must still
	// hear of it, as in 1.2.x), and the webhook sender names no actor for a hook
	// told ticket.assigned (routing is the system's act). The outbox codec
	// persists it. Excluded from the webhook JSON.
	//
	// Known limit: only create's routing sets it, and create raises no manual
	// assignment in the same transaction. Changes.Raise ORs it and keeps the
	// first actor, so if a future change lets one transaction raise both a
	// routed and a manual assignment, the human's actor would be nulled under
	// ticket.assigned. That would need per-kind actors on the event.
	RoutedAssignment bool `json:"-"`

	// FromRequester marks a ticket.replied that the requester wrote (an
	// account holder with the user role, or a guest) and that is not an
	// internal note. It is what makes a reply a reason to mail staff.
	FromRequester bool `json:"-"`

	// SuppressStaffMail makes the change announce itself to webhooks and mail
	// no member of staff. Set by the bulk unassignments (a deleted user or
	// group, #630): one "assigned to you" mail per ticket is a burst about
	// nothing anybody did to the recipient. Merged like the other flags: true
	// if any piece said so.
	SuppressStaffMail bool `json:"-"`

	// StaffUserID is the one staff member a staff.* event is for. Their
	// address is read at send time rather than copied here, so the outbox
	// holds no address for them and a deleted or disabled account is skipped
	// instead of mailed.
	StaffUserID *uuid.UUID `json:"-"`

	// StaffReason is why StaffUserID is being mailed: SwitchAssigned for the
	// person who holds the ticket, SwitchGroup for a member of the group that
	// does. It words the email, and it is what the send-time check confirms
	// is still true.
	StaffReason StaffSwitch `json:"-"`

	// Subject and StatusName exist for the webhook chat/ITSM renderers
	// (internal/server/notify), which need a human-readable line for events
	// whose Payload carries only ids — ticket.status_changed's Payload is
	// {"new_status_id": <uuid>}, and "moved to 3f2a..." is useless in a Slack
	// message. Adding a key to Payload for this would change the raw webhook
	// body, which is exactly what a "raw" subscription promises not to do,
	// so these follow the same json:"-" precedent as TrackingNumber above
	// instead: readable by a dispatcher, invisible on the wire.
	Subject    string `json:"-"`
	StatusName string `json:"-"`

	// Placement is the names of where a new ticket landed, for the Slack and
	// Teams ticket.created message. Unlike Subject it is never queued: the
	// outbox row holds the ids (Ticket) and the dispatcher reads the names when
	// it builds the message, on every attempt. Nil means "not read", which a
	// renderer shows as nothing at all, never as "unassigned".
	Placement *Placement `json:"-"`

	// TargetWebhook, when set, makes the event a delivery to that one hook
	// instead of an announcement to all of them: the webhook channel's queued
	// row is first fanned out into one row per subscribed hook, so each hook
	// is retried on its own (#448). Never part of the wire body.
	TargetWebhook uuid.UUID `json:"-"`

	// TargetURLHash is the SHA-256 (hex) of the hook's URL when the per-hook row
	// was queued. A URL can carry a token, so the outbox holds a fingerprint of
	// it and never the URL; at send time a row whose hash no longer matches the
	// hook's URL is dropped (#448). Never part of the wire body.
	TargetURLHash string `json:"-"`
}

// TicketState is the ticket as committed by the change an event announces.
// Priority is ticket.Priority as a string: ticket imports notification, not
// the reverse. The three json keys that predate #506 (category_id, priority,
// assignee_group_id) keep their names, so a row queued before it still reads.
type TicketState struct {
	StatusID        uuid.UUID  `json:"status_id"`
	AssigneeUserID  *uuid.UUID `json:"assignee_user_id,omitempty"`
	AssigneeGroupID *uuid.UUID `json:"assignee_group_id,omitempty"` // nil = no group
	Priority        string     `json:"priority"`
	CategoryID      uuid.UUID  `json:"category_id"`
	TypeID          *uuid.UUID `json:"type_id,omitempty"`
	ItemID          *uuid.UUID `json:"item_id,omitempty"`
	ReopenCount     int        `json:"reopen_count,omitempty"`
}

// Placement is the names behind the ids of a TicketState: the classification
// and who holds the ticket. Display names only, as an administrator sees them in
// the help desk. A level that is not set, or whose row is gone, is "": the
// caller cannot tell the two apart and does not need to.
type Placement struct {
	Category, Type, Item string
	Group, Assignee      string
}

// AllKinds is what the event announces: its Kinds, or just its Type when it
// has none.
func (e Event) AllKinds() []EventType {
	if len(e.Kinds) > 0 {
		return e.Kinds
	}
	return []EventType{e.Type}
}

// RetryAfterError asks the outbox worker to wait at least After before the
// next attempt, because the receiver said so (a Retry-After header). The
// worker never waits longer than its longest backoff.
type RetryAfterError struct {
	Err   error
	After time.Duration
}

func (e *RetryAfterError) Error() string { return e.Err.Error() }
func (e *RetryAfterError) Unwrap() error { return e.Err }

// Dispatcher delivers events to whatever sinks are registered.
// Callers fire and forget — the dispatcher is responsible for retry/durability.
type Dispatcher interface {
	Dispatch(ctx context.Context, event Event) error
}

// Noop satisfies Dispatcher without doing anything. Use in tests and when all
// notification channels are disabled.
type Noop struct{}

func (Noop) Dispatch(_ context.Context, _ Event) error { return nil }
