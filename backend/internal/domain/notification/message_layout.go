package notification

import (
	"encoding/json"
	"fmt"
	"slices"
)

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

// CatalogueFields is every field a layout may ever hold, in the order they are
// offered. A fresh slice: a caller may keep it.
func CatalogueFields() []MessageField { return slices.Clone(catalogueOrder) }

// MessageLayout is what one event's chat message carries besides its fixed
// header ("[tracking number] headline") and its ticket link. Subject is a
// switch rather than a line because it sits on the header line in Slack and
// Discord; Lines are in display order.
type MessageLayout struct {
	Subject bool           `json:"subject"`
	Lines   []MessageField `json:"lines"`
}

// MarshalJSON writes nil lines as [] so the API never sends null for them: the
// admin page maps over them.
func (l MessageLayout) MarshalJSON() ([]byte, error) {
	type plain MessageLayout
	p := plain(l)
	if p.Lines == nil {
		p.Lines = []MessageField{}
	}
	return json.Marshal(p)
}

// MessageLayouts maps an event name to its layout, per hook. An event with no
// entry is sent as the format's default: absent IS default, so there is no
// "default" flag and no stored copy of a default to drift.
type MessageLayouts map[EventType]MessageLayout

// MarshalJSON writes nil as {} so the API never sends null for the map.
func (l MessageLayouts) MarshalJSON() ([]byte, error) {
	if l == nil {
		return []byte("{}"), nil
	}
	type plain map[EventType]MessageLayout
	return json.Marshal(plain(l))
}

// Validate reports the first thing that cannot be saved: a key that is not a
// webhook event, a line the event does not offer (OfferedFields is the ceiling),
// or a line named twice. The error names the event and the field. Events are
// checked in the order of WebhookEvents so the answer does not depend on map
// order.
func (l MessageLayouts) Validate() error {
	for e := range l {
		if !slices.Contains(WebhookEvents, e) {
			return fmt.Errorf("message layout for %q: not an event a webhook can receive", e)
		}
	}
	for _, e := range WebhookEvents {
		layout, ok := l[e]
		if !ok {
			continue
		}
		offered := OfferedFields(e)
		var seen []MessageField
		for _, f := range layout.Lines {
			if !slices.Contains(offered, f) {
				return fmt.Errorf("message layout for %s: line %q is not offered for this event", e, f)
			}
			if slices.Contains(seen, f) {
				return fmt.Errorf("message layout for %s: line %q is listed twice", e, f)
			}
			seen = append(seen, f)
		}
	}
	return nil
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
