package notify

import (
	"context"
	"errors"
	"html"
	"log/slog"
	"strings"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/notification"
)

// ccReadOnlyNotice ends the mail of a copy who may read and not reply (#696).
// It is a fixed sentence in code, never a template: a copy's mail is the
// requester's mail for the change, with this added.
// ErrCCBudgetSpent is what a CCMailPrep returns when the copy row's mail budget is
// spent: the mail is settled unsent, not retried, and logged as spent (R2).
var ErrCCBudgetSpent = errors.New("copy mail budget spent")

const ccReadOnlyNotice = "You can read the conversation through the link above."

// ccNotice is the notice every mail a copy receives ends with (DESIGN, "The CC
// notice"): why they got it, who added them, and how to stop. It is built here
// from three values the server chose (the site name, the tracking number and
// BASE_URL) and the role of who added the copy, never a name: a display name is
// text somebody chose, and mailing it to a stranger is the spoofing vector.
//
// A site named "... help desk" is not given the words twice, and a read-only copy
// is not told it can reply through the link (nit 6).
func ccNotice(site, tracking, baseURL string, byRequester, readOnly bool) string {
	who := "the " + site
	if !strings.HasSuffix(strings.ToLower(site), "help desk") {
		who += " help desk"
	}
	added := "on ticket " + tracking
	if byRequester {
		who = "the person who opened ticket " + tracking
		added = "on that ticket"
	}
	contact := "reply on the ticket through that link, or visit "
	if readOnly {
		contact = "visit "
	}
	return "You are receiving this because " + who + " added this address as a copy recipient " + added + ". " +
		"To stop receiving email about this ticket, open the link above and choose \"Remove me\". " +
		"To contact " + site + ", " + contact + baseURL + "."
}

// ccNoticeWorstBytes is how big the HTML paragraph of the longest notice is, with
// the real site name and worst-case values for the rest. The save-time size check
// counts it, so a template that just fits does not fail only on a copy's send.
func ccNoticeWorstBytes(site string) int {
	url := "https://" + strings.Repeat("h", worstURLBytes-len("https://"))
	tracking := strings.Repeat("N", worstTrackingBytes)
	worst := 0
	for _, byRequester := range []bool{true, false} {
		for _, readOnly := range []bool{true, false} {
			worst = max(worst, len(ccNoticeParagraph(ccNotice(site, tracking, url, byRequester, readOnly))))
		}
	}
	return worst
}

// ccNoticeParagraph is a notice as the HTML part's paragraph.
func ccNoticeParagraph(line string) string {
	return "<p>" + html.EscapeString(line) + "</p>"
}

// CCMailPrep is the send-time step for a copy's mail, run by the email channel
// just before it sends. It re-reads the copy row, the switches and the account,
// decides whether the copy is mailed now and, if it is, returns the event with
// the copy's address, its own link when it has one, and the read-only flag.
// ok is false when nobody is to be mailed.
type CCMailPrep func(ctx context.Context, ev notification.Event) (notification.Event, bool, error)

// CCMailDispatcher is the copy step of the email channel. A copy's mail (a copy
// row made by the splitter) goes through prep; the requester's mail and the
// requester's notice go straight on. It sits before the email dispatcher, as
// the guest link step does.
type CCMailDispatcher struct {
	next    notification.Dispatcher
	prepare CCMailPrep
	log     *slog.Logger
}

// NewCCMailDispatcher wraps next with the copy send step.
func NewCCMailDispatcher(next notification.Dispatcher, prepare CCMailPrep) *CCMailDispatcher {
	return &CCMailDispatcher{next: next, prepare: prepare, log: slog.Default()}
}

// NewEmailChannel is the send side of the email channel, in the order the worker
// runs it: a staff row gets its address at send (#441), a guest's link is minted
// (#164), a copy's mail is prepared (#696), and what is left is sent. The server
// wires the channel through here, so a test can drive the same chain.
//
// enabled is asked before any of it. The steps write (a new guest link replaces
// the one the guest holds), and with email off nothing would carry the new link.
func NewEmailChannel(enabled func() bool, send notification.Dispatcher, users StaffUsers, access StaffAccess,
	guest func(context.Context, notification.Event) (notification.Event, bool, error), cc CCMailPrep) notification.Dispatcher {
	return emailChannel{enabled: enabled,
		next: NewStaffMailDispatcher(NewGuestLinkDispatcher(NewCCMailDispatcher(send, cc), guest), users, access)}
}

type emailChannel struct {
	enabled func() bool
	next    notification.Dispatcher
}

// Dispatch settles the row unsent when email is off, as the sender itself does.
func (c emailChannel) Dispatch(ctx context.Context, ev notification.Event) error {
	if !c.enabled() {
		return nil
	}
	return c.next.Dispatch(ctx, ev)
}

// isCopyMail reports whether ev is a copy's own mail: a row the splitter made
// for one copy, either a copy of the change or "you were copied". The
// requester's notice is not one (it names the requester's address).
func isCopyMail(ev notification.Event) bool {
	if ev.CCNotifyRequester {
		return false
	}
	return len(ev.CCMail) > 0 || len(ev.CCAdded) > 0
}

// ccRowAttrs names the copy row in a log line: the event and the copy's id.
func ccRowAttrs(ev notification.Event) []any {
	attrs := []any{"event", ev.Type}
	if len(ev.CCMail) > 0 {
		return append(attrs, "cc_id", ev.CCMail[0])
	}
	return append(attrs, "cc_id", ev.CCAdded[0])
}

func (d *CCMailDispatcher) Dispatch(ctx context.Context, ev notification.Event) error {
	if !isCopyMail(ev) {
		return d.next.Dispatch(ctx, ev)
	}
	// A copy's mail carries no link but its own. Whatever the requester's link
	// fields hold are cleared here, and prepare makes the copy's own (S2).
	ev.GuestLink, ev.GuestToken = false, ""
	sent, ok, err := d.prepare(ctx, ev)
	if errors.Is(err, ErrCCBudgetSpent) {
		// Settled, not retried: the copy's mail budget for this hour is spent. The
		// change is still stored and the requester still mailed. The log names the
		// ticket, never the address.
		d.log.InfoContext(ctx, "notification outbox: copy mail not sent; the copy's mail budget for this hour is spent", ccRowAttrs(ev)...)
		return nil
	}
	if err != nil {
		return err // retried by the worker
	}
	if !ok {
		// Settled, not retried: the copy was removed, its account is gone or
		// disabled, or the position no longer reaches an email-only copy. The
		// log names the ticket, never the address.
		d.log.InfoContext(ctx, "notification outbox: copy mail not sent; nobody to send it to", ccRowAttrs(ev)...)
		return nil
	}
	return d.next.Dispatch(ctx, sent)
}
