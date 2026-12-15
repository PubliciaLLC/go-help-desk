package notify

import (
	"slices"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/notification"
)

// DefaultLayout is the message a hook of format f sends for event e when no
// layout says otherwise: the message as it was before layouts existed, as data.
// "No layout" is not a stored copy of this; the absence of one means it, so
// there is nothing to drift. The renderers read a default and a chosen layout
// through the same path.
//
// Slack and Teams name where a new ticket landed (classification and holder) on
// ticket.created. Discord never did. Every layout then names the change's other
// kinds, and a reply's text is on the events that can announce one
// (notification.OfferedFields).
//
// A format with no chat layout (raw, JIRA) has the zero layout. The Lines are a
// fresh slice: a caller may edit what it is handed.
func DefaultLayout(f Format, e notification.EventType) notification.MessageLayout {
	if f != FormatSlack && f != FormatTeams && f != FormatDiscord {
		return notification.MessageLayout{}
	}
	var lines []notification.MessageField
	if e == notification.EventTicketCreated && f != FormatDiscord {
		lines = append(lines, notification.FieldClassification, notification.FieldHolder)
	}
	lines = append(lines, notification.FieldChanges)
	if slices.Contains(notification.OfferedFields(e), notification.FieldReply) {
		lines = append(lines, notification.FieldReply)
	}
	return notification.MessageLayout{Subject: true, Lines: lines}
}
