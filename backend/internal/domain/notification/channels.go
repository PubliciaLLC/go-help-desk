package notification

import (
	"slices"
	"time"
)

// WebhookEvents is the list of event types that can be subscribed to via
// webhooks. guest.link_resent is excluded because webhooks are defined as HTTP
// callbacks for ticket lifecycle events; guest link resends are not ticket
// changes.
var WebhookEvents = []EventType{
	EventTicketCreated,
	EventTicketAssigned,
	EventTicketStatusChanged,
	EventTicketReplied,
	EventTicketNoteAdded,
	EventTicketResolved,
	EventTicketClosed,
	EventTicketReopened,
	EventTicketLinked,
	EventTicketPriorityChanged,
	EventTicketClassified,
	EventTicketUnlinked,
	EventTicketAttachmentAdded,
	EventTicketFollowed,
	EventTicketUnfollowed,
	EventSLABreached,
	EventSLAAtRisk,
}

// OptInWebhookEvents are the WebhookEvents a hook receives only if it lists
// them by name. "*", and a legacy empty list, mean every event except these
// (#630, D40): who follows a ticket is personal, and the follow audit that
// staff may not see by default would be public the moment a hook subscribed to
// "everything".
var OptInWebhookEvents = []EventType{
	EventTicketFollowed,
	EventTicketUnfollowed,
}

// IsOptInWebhookEvent reports whether e is sent only to a hook that names it.
func IsOptInWebhookEvent(e EventType) bool {
	return slices.Contains(OptInWebhookEvents, e)
}

// IsWebhookEvent reports whether e is "*" or one of WebhookEvents.
// Exact, case-sensitive, untrimmed: the same comparison a hook's subscription
// makes.
func IsWebhookEvent(e string) bool {
	return e == "*" || slices.Contains(WebhookEvents, EventType(e))
}

// MailsStaff reports whether the event can mean mail to staff: an assignment,
// a reopen, a requester's reply, or an SLA breach or at-risk alert (#670). Who
// is mailed is decided by the worker when it picks the row up (#506), so the
// row has to be queued for any change that could mean someone.
func (e Event) MailsStaff() bool {
	if e.SuppressStaffMail {
		return false
	}
	for _, k := range e.AllKinds() {
		switch {
		case k == EventTicketAssigned, k == EventTicketReopened:
			return true
		case k.IsSLA():
			// Queued whole, like any change that may mean staff mail; the
			// worker decides who (#670).
			return true
		case k == EventTicketReplied && e.FromRequester:
			return true
		}
	}
	return false
}

// ChannelVerification carries the account mail somebody is waiting for: signup
// verification and password reset.
const ChannelVerification = "verification"

// ChannelWelcome carries the account-created mail of a CSV import (#876). It is
// a channel of its own because each channel is sent on its own loop, so a large
// import cannot hold up a reset or verification mail. It retries as ticket
// mail does.
const ChannelWelcome = "welcome"

// ChannelSLA is not a message to anyone. Its row is queued with a new ticket,
// in the ticket's transaction, so the ticket's SLA record can be retried if the
// write that follows the commit fails (#1054).
const ChannelSLA = "sla"

// QueueDelay is how long after it is queued a channel's row becomes due. The
// SLA row waits a minute, so it does not race the write it backs up.
func QueueDelay(channel string) time.Duration {
	if channel == ChannelSLA {
		return time.Minute
	}
	return 0
}

// Carries reports whether a channel can deliver an event at all. A row for an
// event its channel would discard is a write, a claim and a delete for
// nothing — and guest resend, which queues on every unauthenticated request,
// wrote one webhook row per request that way (#164 round 1).
func Carries(channel string, ev Event) bool {
	switch channel {
	case ChannelSLA:
		return slices.Contains(ev.AllKinds(), EventTicketCreated)
	case "webhook":
		// Any one kind is enough: the hook that subscribes to it gets the change.
		return slices.ContainsFunc(ev.AllKinds(), func(k EventType) bool { return IsWebhookEvent(string(k)) })
	case "email":
		// An account holder's status change has nobody to mail. A guest-link
		// event may have no recipient yet: the send-time step fills it in. So
		// does a staff event, whose address is read when it is sent. A change
		// that may mean staff mail is queued whole and split by the worker.
		//
		// A password reset request carries a Recipient and is still not for
		// this channel: it has its own, with the signup mail (#451).
		if ev.Type == EventPasswordResetRequested {
			return false
		}
		// A copy recipient has no address here either: it is read when the copy
		// is sent (#696).
		copies := len(ev.CCMail) > 0 || len(ev.CCAdded) > 0 || ev.CCNotifyRequester
		return ev.Recipient != "" || ev.GuestLink || ev.StaffUserID != nil || copies || (len(ev.Kinds) > 0 && ev.MailsStaff())
	case ChannelVerification:
		return ev.Type == EventRegistrationVerify || ev.Type == EventPasswordResetRequested
	case ChannelWelcome:
		return ev.Type == EventAccountCreated
	}
	return true
}
