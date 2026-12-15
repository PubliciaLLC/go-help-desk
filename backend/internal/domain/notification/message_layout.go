package notification

import "slices"

// MessageField is one line a chat message (Slack, Teams, Discord) may carry
// besides its fixed header and its link (#697). The set below is the ceiling:
// every field is either already sent to chat hooks today, or an id the outbox
// row already holds, resolved to a name an administrator wrote. Nothing
// personal, free-form or restricted has a field: no address, note text, ticket
// description, attachment, custom field value, guest link or person's name
// other than the assignee.
type MessageField string

const (
	FieldClassification MessageField = "classification" // Category > Type > Item, names read at send
	FieldHolder         MessageField = "holder"         // Group: G · Assignee: A, or Unassigned
	FieldPriority       MessageField = "priority"       // Priority: High
	FieldStatus         MessageField = "status"         // Status: In Progress
	FieldChanges        MessageField = "changes"        // Also: assigned, priority changed
	FieldReply          MessageField = "reply"          // the public reply text, quoted
)

// catalogueOrder is the order fields are offered in.
var catalogueOrder = []MessageField{
	FieldClassification, FieldHolder, FieldPriority, FieldStatus, FieldChanges, FieldReply,
}

// MessageLayout is what one event's chat message carries besides its fixed
// header ("[tracking number] headline") and its ticket link. Subject is a
// switch rather than a line because it sits on the header line in Slack and
// Discord; Lines are in display order.
type MessageLayout struct {
	Subject bool           `json:"subject"`
	Lines   []MessageField `json:"lines"`
}

// OfferedFields is the fields a message for event e may carry, in catalogue
// order. Nothing for an event that is not a webhook event.
//
// Status is offered where the event is about a status (the #506 rule: only a
// hook that subscribes to a status kind is told one). Reply is offered where
// the text of a public reply can ride: a change is announced under the hook's
// first subscribed kind, so a reply that also reassigned reaches a hook
// subscribed to both under ticket.assigned, and every kind that sorts before
// ticket.replied in KindOrder can announce one. Never on ticket.created.
func OfferedFields(e EventType) []MessageField {
	if !slices.Contains(WebhookEvents, e) {
		return nil
	}
	out := []MessageField{FieldClassification, FieldHolder, FieldPriority}
	switch e {
	case EventTicketStatusChanged, EventTicketResolved, EventTicketClosed, EventTicketReopened:
		out = append(out, FieldStatus)
	}
	out = append(out, FieldChanges)
	if canCarryReply(e) {
		out = append(out, FieldReply)
	}
	return out
}

func canCarryReply(e EventType) bool {
	i := slices.Index(KindOrder, e)
	return e != EventTicketCreated && i >= 0 && i <= slices.Index(KindOrder, EventTicketReplied)
}
