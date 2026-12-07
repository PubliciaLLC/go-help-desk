package notify

import (
	"context"
	"log/slog"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/notification"
)

// ccReadOnlyNotice ends the mail of a copy who may read and not reply (#696).
// It is a fixed sentence in code, never a template: a copy's mail is the
// requester's mail for the change, with this added.
const ccReadOnlyNotice = "You can read the conversation through the link above."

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

// isCopyMail reports whether ev is a copy's own mail: a row the splitter made
// for one copy, either a copy of the change or "you were copied". The
// requester's notice is not one (it names the requester's address).
func isCopyMail(ev notification.Event) bool {
	if ev.CCNotifyRequester {
		return false
	}
	return len(ev.CCMail) > 0 || len(ev.CCAdded) > 0
}

func (d *CCMailDispatcher) Dispatch(ctx context.Context, ev notification.Event) error {
	if !isCopyMail(ev) {
		return d.next.Dispatch(ctx, ev)
	}
	sent, ok, err := d.prepare(ctx, ev)
	if err != nil {
		return err // retried by the worker
	}
	if !ok {
		// Settled, not retried: the copy was removed, its account is gone or
		// disabled, or the position no longer reaches an email-only copy. The
		// log names the ticket, never the address.
		attrs := []any{"event", ev.Type}
		if len(ev.CCMail) > 0 {
			attrs = append(attrs, "cc_id", ev.CCMail[0])
		} else {
			attrs = append(attrs, "cc_id", ev.CCAdded[0])
		}
		d.log.InfoContext(ctx, "notification outbox: copy mail not sent; nobody to send it to", attrs...)
		return nil
	}
	return d.next.Dispatch(ctx, sent)
}
