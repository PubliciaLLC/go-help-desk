package notify

import (
	"slices"

	"github.com/publiciallc/go-help-desk/backend/internal/database/authstore"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/notification"
)

// hasChatLayout reports whether a message of format f is laid out: Slack, Teams
// and Discord. Raw is ids only and JIRA keeps its fixed keys; a layout stored on
// a hook of either is kept and does nothing.
func hasChatLayout(f Format) bool {
	return f == FormatSlack || f == FormatTeams || f == FormatDiscord
}

// layoutFor is the layout the message a hook sends for event e is built from:
// the hook's own for that event, or the format's default. The zero layout for a
// format with none.
func layoutFor(hook authstore.WebhookConfig, e notification.EventType) notification.MessageLayout {
	f := Format(hook.PayloadFormat)
	if !hasChatLayout(f) {
		return notification.MessageLayout{}
	}
	if l, ok := hook.MessageLayouts[e]; ok {
		return l
	}
	return DefaultLayout(f, e)
}

// needsNames reports whether l has a line made of names read from the database
// (the category path, who holds the ticket). A layout without one costs no query.
func needsNames(l notification.MessageLayout) bool {
	return slices.Contains(l.Lines, notification.FieldClassification) || slices.Contains(l.Lines, notification.FieldHolder)
}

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
	if !hasChatLayout(f) {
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
