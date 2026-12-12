package notify

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/google/uuid"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/notification"
)

// ChangeSplitter is the first stop of the email channel in the worker (#506).
//
// A ticket change is queued as ONE email row, written in the change's own
// transaction. Who is mailed is decided here, when the worker first takes that
// row: the requester's mail and each staff member's become rows of their own,
// and the change's row is settled. Each person's mail then retries on its own.
//
// Rows that do not carry Kinds are not changes in the new shape: a row queued
// before #506 has already been split on the request, and a row this splitter
// made is a single mail. They go straight on to send.
type ChangeSplitter struct {
	send   notification.Dispatcher // the rest of the email channel
	fan    *StaffFanout
	outbox notification.Outbox
	wake   func()
}

// NewChangeSplitter splits changes into rows queued on outbox and hands every
// other row to send. wake, if not nil, asks the worker to look at the new rows.
func NewChangeSplitter(send notification.Dispatcher, outbox notification.Outbox, wake func(),
	users StaffUsers, groups StaffGroups, followers StaffFollowers,
	overrides func(context.Context) notification.StaffOverrides, log *slog.Logger) *ChangeSplitter {
	d := &ChangeSplitter{send: send, outbox: outbox, wake: wake}
	d.fan = NewStaffFanout(&collector{}, users, groups, followers, overrides, log)
	return d
}

// collector gathers the mails a change is split into, to be queued together.
type collector struct{ got []notification.Event }

func (c *collector) Dispatch(_ context.Context, ev notification.Event) error {
	c.got = append(c.got, ev)
	return nil
}

func (d *ChangeSplitter) Dispatch(ctx context.Context, ev notification.Event) error {
	if len(ev.Kinds) == 0 {
		return d.send.Dispatch(ctx, ev)
	}
	// A collector of its own per change: the splitter serves one worker loop, but
	// nothing about it says it must.
	col := &collector{}
	fan := *d.fan
	fan.next = col
	if err := fan.Dispatch(ctx, ev); err != nil {
		return err
	}
	var staff []uuid.UUID
	for _, m := range col.got {
		if m.StaffUserID != nil {
			staff = append(staff, *m.StaffUserID)
		}
	}
	return d.queue(ctx, append(col.got, copyMails(ev, staff)...))
}

// copyMails are the copy rows of a change, each built fresh from the change's
// ids and its typed ticket fields, and nothing else of it: one copy mail per
// copy to be mailed (the copy who wrote the change excluded), one "you were
// copied" mail per copy added, and one notice to the requester when a copy was
// added on their behalf (#696). A copy's address is read when its mail is sent.
// A change with no kind that has a requester's mail sends no copy mail, and
// neither does one the requester is not mailed about. Each copy row names the
// staff the change mails, so that a copy who is one of them is not mailed twice.
func copyMails(ev notification.Event, staff []uuid.UUID) []notification.Event {
	base := notification.Event{TicketID: ev.TicketID, OccurredAt: ev.OccurredAt, TrackingNumber: ev.TrackingNumber,
		// A copy made the change when the domain says so (CCFromCopy, set only for
		// a copy acting as itself); its copy rows are then charged to the copy's
		// own mail budget (R2). CCWriter alone does not say it (SF-1).
		CCFromCopy: ev.CCFromCopy}
	var out []notification.Event
	// A copy hears about a change only when the requester does (S17): a reply
	// sent with notify_customer off has no requester mail, so no copy mail.
	if kind, ok := templateKind(ev.AllKinds()); ok && (ev.Recipient != "" || ev.GuestLink) {
		for _, id := range ev.CCMail {
			if id == ev.CCWriter {
				continue
			}
			e := base
			e.Type, e.CCMail, e.CCStaff = kind, []uuid.UUID{id}, staff
			out = append(out, e)
		}
	}
	for _, id := range ev.CCAdded {
		e := base
		e.Type, e.CCAdded, e.CCStaff = notification.EventTicketCCAdded, []uuid.UUID{id}, staff
		out = append(out, e)
	}
	if ev.CCNotifyRequester && (ev.Recipient != "" || ev.GuestLink) {
		// No guest link: a mail that mints one rotates the guest's live link, the
		// one that made the change, and the notice has no need of a link.
		e := base
		e.Type, e.Recipient = notification.EventTicketCCAdded, ev.Recipient
		e.CCNotifyRequester, e.CCAdded, e.CCRequesterGuest = true, ev.CCAdded, ev.CCRequesterGuest
		out = append(out, e)
	}
	return out
}

// queue writes all the mails and settles the change's row in one step where the
// outbox can (the real one does, in one transaction), so a failure part way
// leaves nothing queued and the change to be tried again. Their ids derive from
// the change's row as well, so a repeat after a crash between queueing and
// settling does not queue anyone twice while their rows still wait.
func (d *ChangeSplitter) queue(ctx context.Context, mails []notification.Event) error {
	parent := RowID(ctx)
	rows := make([]notification.NewRow, 0, len(mails))
	for _, ev := range mails {
		body, err := encodeEvent(ev)
		if err != nil {
			return fmt.Errorf("encoding mail: %w", err)
		}
		id := uuid.New()
		if parent != uuid.Nil {
			id = uuid.NewSHA1(parent, childKey(ev))
		}
		rows = append(rows, notification.NewRow{ID: id, Channel: "email", Event: body})
	}
	if err := queueChildren(ctx, d.outbox, parent, rows); err != nil {
		return err
	}
	if d.wake != nil && len(rows) > 0 {
		d.wake()
	}
	return nil
}

// queueChildren queues the rows a parent is split into. On an outbox that can
// split (the real one), the rows are queued and the parent taken in one
// transaction, and a parent that was already taken queues nothing. Any other
// outbox gets the rows one at a time, the parent left for its caller to settle.
func queueChildren(ctx context.Context, outbox notification.Outbox, parent uuid.UUID, rows []notification.NewRow) error {
	if sp, ok := outbox.(notification.Splitter); ok && parent != uuid.Nil {
		return sp.Split(ctx, parent, rows)
	}
	for _, r := range rows {
		if err := outbox.Enqueue(ctx, r.ID, r.Channel, r.Event); err != nil {
			return err
		}
	}
	return nil
}

// childKey names a child within its parent: one requester mail, one mail per
// staff member, and the copy rows (#696), each by the copy it is for.
func childKey(ev notification.Event) []byte {
	switch {
	case ev.StaffUserID != nil:
		return append([]byte("staff:"), ev.StaffUserID[:]...)
	case ev.CCNotifyRequester:
		return []byte("cc-notice")
	case len(ev.CCAdded) > 0:
		return append([]byte("cc-added:"), ev.CCAdded[0][:]...)
	case len(ev.CCMail) > 0:
		return append([]byte("cc:"), ev.CCMail[0][:]...)
	}
	return []byte("requester")
}
