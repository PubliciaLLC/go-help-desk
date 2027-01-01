package notify

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/notification"
)

// Staff mail is decided in the worker, when it first takes the change's email
// row (#506), and each person's mail is a row of its own.

type splitRig struct {
	outbox *fakeOutbox
	sent   *recorder
	worker *Worker
}

func newSplitRig(users StaffUsers, groups StaffGroups, fol StaffFollowers) *splitRig {
	outbox := newFakeOutbox()
	sent := &recorder{}
	split := NewChangeSplitter(sent, outbox, nil, users, groups, fol, noOverrides, quietLog())
	w := NewWorker(outbox, map[string]notification.Dispatcher{"email": split}, quietLog())
	return &splitRig{outbox: outbox, sent: sent, worker: w}
}

func (r *splitRig) queue(t *testing.T, ev notification.Event) {
	t.Helper()
	b, err := encodeEvent(ev)
	require.NoError(t, err)
	require.NoError(t, r.outbox.Enqueue(context.Background(), uuid.New(), "email", b))
}

// drain runs the worker until it has nothing due.
func (r *splitRig) drain(t *testing.T) {
	t.Helper()
	for range 10 {
		r.outbox.makeDue()
		n, err := r.worker.RunOnce(context.Background())
		require.NoError(t, err)
		if n == 0 {
			return
		}
	}
	t.Fatal("the worker never ran out of rows")
}

// changeRow is a change the worker splits: the design's reopen-and-assign.
func changeRow(guest string, assignee, group *uuid.UUID, actor *uuid.UUID) notification.Event {
	return notification.Event{
		Type: notification.EventTicketReopened, TicketID: uuid.New(), ActorID: actor, OccurredAt: time.Now(),
		TrackingNumber: "GHD-2026-000007", Recipient: guest,
		Kinds: []notification.EventType{
			notification.EventTicketReopened, notification.EventTicketStatusChanged, notification.EventTicketAssigned,
		},
		Ticket: &notification.TicketState{AssigneeUserID: assignee, AssigneeGroupID: group},
	}
}

// The change's row becomes the requester's mail and one mail per staff member,
// the change's own row is settled, and the requester's mail uses the template
// of the first kind that has one (reopened, before status_changed).
func TestChangeSplitter_OneRowBecomesTheRequestersMailAndOnePerStaffMember(t *testing.T) {
	assignee, member, follower := staffUser("assignee"), staffUser("member"), staffUser("follower")
	g := uuid.New()
	ev := changeRow("guest@example.com", &assignee.ID, &g, nil)
	rig := newSplitRig(newFakeStaffUsers(assignee, member, follower), fakeStaffGroups{g: {member.ID}},
		fakeStaffFollowers{ev.TicketID: {follower.ID}})
	rig.queue(t, ev)

	rig.drain(t)

	require.Empty(t, liveRows(rig.outbox), "every row, the change's included, was settled")
	var requester []notification.Event
	staff := map[uuid.UUID]notification.EventType{}
	for _, e := range rig.sent.got {
		if e.StaffUserID != nil {
			staff[*e.StaffUserID] = e.Type
			continue
		}
		requester = append(requester, e)
	}
	require.Len(t, requester, 1, "one mail to the requester")
	require.Equal(t, notification.EventTicketReopened, requester[0].Type)
	require.Equal(t, "guest@example.com", requester[0].Recipient)
	require.Empty(t, requester[0].Kinds)
	// The assigned switch is on for everybody here, so the assignee and the
	// group's member hear "assigned" (the first kind in the order assigned,
	// reopened, replied); the follower is not in the group and is mailed as a
	// follower of the assignment too.
	require.Equal(t, map[uuid.UUID]notification.EventType{
		assignee.ID: notification.EventStaffAssigned,
		member.ID:   notification.EventStaffAssigned,
		follower.ID: notification.EventStaffAssigned,
	}, staff)
}

// One mail per person per change: somebody who qualifies for several kinds gets
// the mail of the first whose switch is on. Bob, new assignee, with his Assigned
// switch off, still hears of the reopen through his Activity switch.
func TestChangeSplitter_APersonGetsTheFirstKindWhoseSwitchIsOn(t *testing.T) {
	bob := staffUser("bob")
	bob.EmailNotifyAssigned = false
	ev := changeRow("", &bob.ID, nil, nil)
	rig := newSplitRig(newFakeStaffUsers(bob), fakeStaffGroups{}, fakeStaffFollowers{})
	rig.queue(t, ev)

	rig.drain(t)

	require.Len(t, rig.sent.got, 1, "one mail, not one per kind")
	require.Equal(t, notification.EventStaffReopened, rig.sent.got[0].Type)
	require.Equal(t, notification.SwitchActivity, rig.sent.got[0].StaffReason)
}

// Nobody is mailed about their own action.
func TestChangeSplitter_NobodyIsMailedAboutTheirOwnAction(t *testing.T) {
	actor := staffUser("actor")
	ev := changeRow("", &actor.ID, nil, &actor.ID)
	rig := newSplitRig(newFakeStaffUsers(actor), fakeStaffGroups{}, fakeStaffFollowers{})
	rig.queue(t, ev)

	rig.drain(t)

	require.Empty(t, rig.sent.got)
}

// Who is mailed is decided from the ticket as the change left it, when the
// worker picks the row up: a follow that the same change dropped is not read.
func TestChangeSplitter_ReadsFollowersWhenTheWorkerPicksTheRowUp(t *testing.T) {
	assignee, follower := staffUser("assignee"), staffUser("follower")
	ev := changeRow("", &assignee.ID, nil, nil)
	fol := fakeStaffFollowers{ev.TicketID: {follower.ID}}
	rig := newSplitRig(newFakeStaffUsers(assignee, follower), fakeStaffGroups{}, fol)
	rig.queue(t, ev)
	delete(fol, ev.TicketID) // the follow went with the reassignment, committed with the change

	rig.drain(t)

	require.Equal(t, []uuid.UUID{assignee.ID}, recipientsOf(rig.sent))
}

// A crash between queueing the children and settling the change's row has the
// worker split it again: the children keep their ids, so nobody is queued twice.
func TestChangeSplitter_ASecondSplitOfTheSameRowQueuesNothingNew(t *testing.T) {
	assignee := staffUser("assignee")
	ev := changeRow("guest@example.com", &assignee.ID, nil, nil)
	outbox := newFakeOutbox()
	split := NewChangeSplitter(&recorder{}, outbox, nil, newFakeStaffUsers(assignee), fakeStaffGroups{}, fakeStaffFollowers{}, noOverrides, quietLog())
	parent := uuid.New()
	ctx := context.WithValue(context.Background(), rowKey{}, parent)

	require.NoError(t, split.Dispatch(ctx, ev))
	first := len(outbox.rows)
	require.NoError(t, split.Dispatch(ctx, ev))

	require.Equal(t, 2, first, "the requester's mail and the assignee's")
	require.Equal(t, first, len(outbox.rows))
}

// A row queued before #506 was split on the request already: it is sent as it
// is and not split again.
func TestChangeSplitter_ARowWithoutKindsIsSentAsItIs(t *testing.T) {
	assignee := staffUser("assignee")
	old := notification.Event{Type: notification.EventStaffAssigned, TicketID: uuid.New(), StaffUserID: &assignee.ID}
	rig := newSplitRig(newFakeStaffUsers(assignee), fakeStaffGroups{}, fakeStaffFollowers{})
	rig.queue(t, old)
	oldRequester := notification.Event{Type: notification.EventTicketStatusChanged, TicketID: uuid.New(), Recipient: "g@example.com"}
	rig.queue(t, oldRequester)

	rig.drain(t)

	require.Len(t, rig.sent.got, 2)
	require.Equal(t, notification.EventStaffAssigned, rig.sent.got[0].Type)
	require.Equal(t, notification.EventTicketStatusChanged, rig.sent.got[1].Type)
}

// A lookup that fails has the worker try the change's row again, rather than
// settling it with staff unmailed.
func TestChangeSplitter_AFailedLookupRetriesTheRow(t *testing.T) {
	assignee := staffUser("assignee")
	users := newFakeStaffUsers(assignee)
	users.err = context.DeadlineExceeded
	rig := newSplitRig(users, fakeStaffGroups{}, fakeStaffFollowers{})
	rig.queue(t, changeRow("", &assignee.ID, nil, nil))

	_, err := rig.worker.RunOnce(context.Background())
	require.NoError(t, err)

	require.Len(t, rig.outbox.retries, 1, "rescheduled, not settled")
	users.err = nil
	rig.drain(t)
	require.Equal(t, []uuid.UUID{assignee.ID}, recipientsOf(rig.sent))
}

// A change with nothing to mail settles at once.
func TestChangeSplitter_ANotableChangeWithNobodyToMailIsSettled(t *testing.T) {
	rig := newSplitRig(newFakeStaffUsers(), fakeStaffGroups{}, fakeStaffFollowers{})
	rig.queue(t, changeRow("", nil, nil, nil))

	rig.drain(t)

	require.Empty(t, rig.sent.got)
	require.Empty(t, liveRows(rig.outbox))
}

// Routing a create to its own creator (#506, ruling B): the person who filed the
// ticket did not pick the assignee, routing did, so they hear of it, once. Only
// this case; acting on your own ticket by hand still mails you nothing.
func routedCreate(creator, assignee *uuid.UUID) notification.Event {
	return notification.Event{
		Type: notification.EventTicketCreated, TicketID: uuid.New(), ActorID: creator, OccurredAt: time.Now(),
		TrackingNumber: "GHD-2026-000007", RoutedAssignment: true,
		Kinds:  []notification.EventType{notification.EventTicketCreated, notification.EventTicketAssigned},
		Ticket: &notification.TicketState{AssigneeUserID: assignee},
	}
}

func TestChangeSplitter_ACreatorRoutedToThemselvesIsMailedOnce(t *testing.T) {
	creator := staffUser("creator")
	rig := newSplitRig(newFakeStaffUsers(creator), fakeStaffGroups{}, fakeStaffFollowers{})
	rig.queue(t, routedCreate(&creator.ID, &creator.ID))

	rig.drain(t)

	require.Equal(t, []uuid.UUID{creator.ID}, recipientsOf(rig.sent), "exactly one mail, not none")
	require.Equal(t, notification.EventStaffAssigned, rig.sent.got[0].Type)
}

func TestChangeSplitter_ARoutedCreateMailsTheAssigneeAndNotTheCreator(t *testing.T) {
	creator, assignee := staffUser("creator"), staffUser("assignee")
	rig := newSplitRig(newFakeStaffUsers(creator, assignee), fakeStaffGroups{}, fakeStaffFollowers{})
	rig.queue(t, routedCreate(&creator.ID, &assignee.ID))

	rig.drain(t)

	require.Equal(t, []uuid.UUID{assignee.ID}, recipientsOf(rig.sent))
}

// The same event without the routing mark is the person's own action.
func TestChangeSplitter_AnAssignmentTheActorMadeStillMailsNobody(t *testing.T) {
	actor := staffUser("actor")
	ev := routedCreate(&actor.ID, &actor.ID)
	ev.RoutedAssignment = false
	rig := newSplitRig(newFakeStaffUsers(actor), fakeStaffGroups{}, fakeStaffFollowers{})
	rig.queue(t, ev)

	rig.drain(t)

	require.Empty(t, rig.sent.got)
}

// One mail per recipient address per change, compared without case or
// surrounding space. When the requester's mail and a staff member's resolve to
// the same address, the staff mail is the one sent.
func guestRoutedCreate(guest string, assignee *uuid.UUID) notification.Event {
	ev := routedCreate(nil, assignee)
	ev.Recipient = guest
	return ev
}

func mailsTo(r *recorder) (requester, staff int) {
	for _, e := range r.got {
		if e.StaffUserID != nil {
			staff++
		} else {
			requester++
		}
	}
	return
}

func TestChangeSplitter_ASharedAddressGetsTheStaffMailOnly(t *testing.T) {
	for name, guest := range map[string]string{
		"the same address":           "assignee@example.com",
		"the same address, any case": "  Assignee@Example.COM ",
	} {
		t.Run(name, func(t *testing.T) {
			assignee := staffUser("assignee") // assignee@example.com
			rig := newSplitRig(newFakeStaffUsers(assignee), fakeStaffGroups{}, fakeStaffFollowers{})
			rig.queue(t, guestRoutedCreate(guest, &assignee.ID))

			rig.drain(t)

			req, st := mailsTo(rig.sent)
			require.Equal(t, 1, req+st, "one mail to the address")
			require.Equal(t, 1, st, "and it is the staff mail, with the staff link and the more specific reason")
		})
	}
}

func TestChangeSplitter_ADifferentAddressKeepsBothMails(t *testing.T) {
	assignee := staffUser("assignee")
	rig := newSplitRig(newFakeStaffUsers(assignee), fakeStaffGroups{}, fakeStaffFollowers{})
	rig.queue(t, guestRoutedCreate("guest@example.com", &assignee.ID))

	rig.drain(t)

	req, st := mailsTo(rig.sent)
	require.Equal(t, 1, req)
	require.Equal(t, 1, st)
}

// A staff lookup that fails once must not cost the guest a second mail. The
// requester's mail is only queued once everyone is resolved, so the retry of the
// change starts clean; before, it was queued first, sent and deleted, and then
// queued again by the retry, each time issuing a new guest link.
func TestChangeSplitter_AStaffLookupFailingOnceMailsTheGuestOnce(t *testing.T) {
	assignee := staffUser("assignee")
	users := newFakeStaffUsers(assignee)
	users.failFirst = 1
	outbox := newFakeOutbox()
	sent := &recorder{}
	links := 0
	send := NewGuestLinkDispatcher(sent, func(_ context.Context, ev notification.Event) (notification.Event, bool, error) {
		links++
		return ev, true, nil
	})
	split := NewChangeSplitter(send, outbox, nil, users, fakeStaffGroups{}, fakeStaffFollowers{}, noOverrides, quietLog())
	w := NewWorker(outbox, map[string]notification.Dispatcher{"email": split}, quietLog())
	w.Backoff = func(int) time.Duration { return time.Hour } // the retry waits; the queued mail would not
	ev := guestRoutedCreate("guest@example.com", &assignee.ID)
	ev.GuestLink = true
	b, err := encodeEvent(ev)
	require.NoError(t, err)
	require.NoError(t, outbox.Enqueue(context.Background(), uuid.New(), "email", b))

	// Everything that is due now: the change fails, and whatever it queued is sent.
	for range 5 {
		n, err := w.RunOnce(context.Background())
		require.NoError(t, err)
		if n == 0 {
			break
		}
	}
	// Then the retry comes due.
	for range 5 {
		outbox.makeDue()
		n, err := w.RunOnce(context.Background())
		require.NoError(t, err)
		if n == 0 {
			break
		}
	}

	req, st := mailsTo(sent)
	require.Equal(t, 1, req, "exactly one mail to the guest")
	require.Equal(t, 1, st)
	require.Equal(t, 1, links, "and exactly one guest link issued")
}

// Two staff accounts sharing one address: one mail to it, and it is the one with
// the stronger reason (holding the ticket beats being in its group), so the
// send-time check that drops a mail whose reason no longer holds is least likely
// to leave the address with nothing.
func TestChangeSplitter_TwoStaffSharingAnAddressGetOneMail_TheStrongerReason(t *testing.T) {
	assignee, member := staffUser("shared"), staffUser("shared2")
	member.Email = " SHARED@example.com " // the assignee's address, in another case
	g := uuid.New()
	ev := changeRow("", &assignee.ID, &g, nil)
	// The group member is listed first by the group, ahead of the assignee's
	// own candidacy being ranked.
	rig := newSplitRig(newFakeStaffUsers(assignee, member), fakeStaffGroups{g: {member.ID}}, fakeStaffFollowers{})
	rig.queue(t, ev)

	rig.drain(t)

	require.Equal(t, []uuid.UUID{assignee.ID}, recipientsOf(rig.sent), "one mail, to the person who holds it")
}

// flakyOutbox fails the nth row insert once, like a database that blips mid-split.
// Split is all or nothing, as the real store's transaction is.
type flakyOutbox struct {
	*fakeOutbox
	inserts, failAt int
}

func (f *flakyOutbox) hit() error {
	f.inserts++
	if f.inserts == f.failAt {
		return context.DeadlineExceeded
	}
	return nil
}

func (f *flakyOutbox) Enqueue(ctx context.Context, id uuid.UUID, ch string, ev []byte) error {
	if err := f.hit(); err != nil {
		return err
	}
	return f.fakeOutbox.Enqueue(ctx, id, ch, ev)
}

func (f *flakyOutbox) Split(ctx context.Context, parent uuid.UUID, rows []notification.NewRow) error {
	for range rows {
		if err := f.hit(); err != nil {
			return err // nothing was inserted, and the parent stays
		}
	}
	for _, r := range rows {
		if err := f.fakeOutbox.Enqueue(ctx, r.ID, r.Channel, r.Event); err != nil {
			return err
		}
	}
	return f.fakeOutbox.Delete(ctx, parent)
}

// A child insert that fails after an earlier child was queued must leave nothing
// behind: all of a change's rows are queued, and its row settled, in one step.
// Otherwise the first child is sent, deleted, and queued again by the retry.
func TestChangeSplitter_AFailedInsertLeavesNoChildAndEachMailIsSentOnce(t *testing.T) {
	assignee, follower := staffUser("assignee"), staffUser("follower")
	ev := changeRow("guest@example.com", &assignee.ID, nil, nil)
	outbox := &flakyOutbox{fakeOutbox: newFakeOutbox(), failAt: 2} // the second child
	sent := &recorder{}
	split := NewChangeSplitter(sent, outbox, nil, newFakeStaffUsers(assignee, follower), fakeStaffGroups{},
		fakeStaffFollowers{ev.TicketID: {follower.ID}}, noOverrides, quietLog())
	w := NewWorker(outbox, map[string]notification.Dispatcher{"email": split}, quietLog())
	w.Backoff = func(int) time.Duration { return time.Hour }
	b, err := encodeEvent(ev)
	require.NoError(t, err)
	parent := uuid.New()
	require.NoError(t, outbox.fakeOutbox.Enqueue(context.Background(), parent, "email", b))

	for range 5 { // everything due now: the change fails, and nothing else is queued
		n, err := w.RunOnce(context.Background())
		require.NoError(t, err)
		if n == 0 {
			break
		}
	}
	require.Empty(t, sent.got, "no child was queued, so none was sent")
	require.Len(t, outbox.rows, 1, "only the change's own row, waiting to be retried")

	for range 10 {
		outbox.makeDue()
		n, err := w.RunOnce(context.Background())
		require.NoError(t, err)
		if n == 0 {
			break
		}
	}
	require.Len(t, sent.got, 3, "the guest, the assignee and the follower, once each")
	require.Equal(t, 1, countRequester(sent), "and the guest only once")
}

func countRequester(r *recorder) int {
	n, _ := mailsTo(r)
	return n
}

// flakyFollowers and flakyGroups fail their first lookup and then answer, like a
// database that blips once.
type flakyFollowers struct {
	fakeStaffFollowers
	failFirst int
}

func (f *flakyFollowers) ListMailableFollowerIDs(ctx context.Context, id uuid.UUID) ([]uuid.UUID, error) {
	if f.failFirst > 0 {
		f.failFirst--
		return nil, errors.New("database blipped")
	}
	return f.fakeStaffFollowers.ListMailableFollowerIDs(ctx, id)
}

type flakyGroups struct {
	fakeStaffGroups
	failFirst int
}

func (f *flakyGroups) ListMailableMembers(ctx context.Context, id uuid.UUID) ([]uuid.UUID, error) {
	if f.failFirst > 0 {
		f.failFirst--
		return nil, errors.New("database blipped")
	}
	return f.fakeStaffGroups.ListMailableMembers(ctx, id)
}

// A follower or group-member lookup that fails must retry the change's row, as a
// failed read of staff accounts does, and queue no one while it fails (all or
// nothing). After the retry each person has exactly one mail.
func TestChangeSplitter_AFailedFollowerOrGroupLookupRetriesTheRowAndMailsEveryoneOnce(t *testing.T) {
	assignee, follower, member := staffUser("assignee"), staffUser("follower"), staffUser("member")
	group := uuid.New()
	for _, tc := range []struct {
		name string
		rig  func(ev notification.Event) *splitRig
	}{
		{"followers", func(ev notification.Event) *splitRig {
			fol := &flakyFollowers{fakeStaffFollowers: fakeStaffFollowers{ev.TicketID: {follower.ID}}, failFirst: 1}
			return newSplitRig(newFakeStaffUsers(assignee, follower, member), fakeStaffGroups{group: {member.ID}}, fol)
		}},
		{"group members", func(ev notification.Event) *splitRig {
			grp := &flakyGroups{fakeStaffGroups: fakeStaffGroups{group: {member.ID}}, failFirst: 1}
			return newSplitRig(newFakeStaffUsers(assignee, follower, member), grp, fakeStaffFollowers{ev.TicketID: {follower.ID}})
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ev := changeRow("", &assignee.ID, &group, nil)
			rig := tc.rig(ev)
			rig.queue(t, ev)

			_, err := rig.worker.RunOnce(context.Background())
			require.NoError(t, err)
			require.Len(t, rig.outbox.retries, 1, "rescheduled, not settled")
			require.Empty(t, rig.sent.got, "nothing queued or sent while a lookup fails")

			rig.drain(t)
			got := recipientsOf(rig.sent)
			require.ElementsMatch(t, []uuid.UUID{assignee.ID, follower.ID, member.ID}, got, "one mail per person")
		})
	}
}

// An existing user somebody else filed a ticket for (#444) is mailed through the
// same row as a guest would be, with the address on the event and no guest
// link: one "We have received your ticket" mail, to that address, once.
func filedForAccount(addr string, filer, assignee *uuid.UUID) notification.Event {
	ev := routedCreate(filer, assignee)
	ev.Recipient = addr
	if assignee == nil {
		ev.Kinds, ev.RoutedAssignment, ev.Ticket = []notification.EventType{notification.EventTicketCreated}, false, nil
	}
	return ev
}

func TestChangeSplitter_AnAccountFiledForIsMailedOnce(t *testing.T) {
	filer := staffUser("filer")
	rig := newSplitRig(newFakeStaffUsers(filer), fakeStaffGroups{}, fakeStaffFollowers{})
	rig.queue(t, filedForAccount("requester@example.com", &filer.ID, nil))

	rig.drain(t)

	require.Len(t, rig.sent.got, 1)
	got := rig.sent.got[0]
	require.Equal(t, notification.EventTicketCreated, got.Type)
	require.Equal(t, "requester@example.com", got.Recipient)
	require.False(t, got.GuestLink)
	require.Nil(t, got.StaffUserID, "the requester's mail, not a staff one")
}

// The person filed for is also who routing assigned the ticket to: one mail to
// the address, the staff one.
func TestChangeSplitter_AnAccountFiledForWhoIsAlsoTheAssigneeGetsOneMail(t *testing.T) {
	filer, assignee := staffUser("filer"), staffUser("assignee") // assignee@example.com
	rig := newSplitRig(newFakeStaffUsers(filer, assignee), fakeStaffGroups{}, fakeStaffFollowers{})
	rig.queue(t, filedForAccount("assignee@example.com", &filer.ID, &assignee.ID))

	rig.drain(t)

	req, st := mailsTo(rig.sent)
	require.Equal(t, 0, req)
	require.Equal(t, 1, st)
}

// The copy rows of a change are rows of their own, one per copy mailed (the
// writer of the reply is not), one "you were copied" row per copy added, and one
// requester notice. Each is built from the change's ids alone, so no copy field
// and no Payload leaks from one row into another, and the requester's mail is
// the same as before the copies existed.
func TestSplit_CCRowsFresh(t *testing.T) {
	mailA, writer, added := uuid.New(), uuid.New(), uuid.New()
	ev := notification.Event{
		Type: notification.EventTicketReplied, TicketID: uuid.New(), OccurredAt: time.Now(),
		TrackingNumber: "GHD-2026-000009", Recipient: "guest@example.com",
		Kinds:             []notification.EventType{notification.EventTicketReplied},
		Payload:           map[string]any{"reply_id": uuid.New().String()},
		CCMail:            []uuid.UUID{mailA, writer},
		CCWriter:          writer,
		CCAdded:           []uuid.UUID{added},
		CCNotifyRequester: true,
	}
	outbox := newFakeOutbox()
	split := NewChangeSplitter(&recorder{}, outbox, nil, newFakeStaffUsers(), fakeStaffGroups{}, fakeStaffFollowers{}, noOverrides, quietLog())
	ctx := context.WithValue(context.Background(), rowKey{}, uuid.New())

	require.NoError(t, split.Dispatch(ctx, ev))
	require.NoError(t, split.Dispatch(ctx, ev), "a second split of the same row")

	require.Len(t, outbox.rows, 4, "the requester, one copy mail, one added copy, the notice; the writer has none")
	var requester, copyMail, copyAdded, notice *notification.Event
	for _, row := range outbox.rows {
		got, err := notification.DecodeEvent(row.event)
		require.NoError(t, err)
		switch {
		case got.CCNotifyRequester:
			notice = &got
		case len(got.CCAdded) > 0:
			copyAdded = &got
		case len(got.CCMail) > 0:
			copyMail = &got
		default:
			requester = &got
		}
	}
	require.NotNil(t, requester)
	require.NotNil(t, copyMail)
	require.NotNil(t, copyAdded)
	require.NotNil(t, notice)

	require.Equal(t, notification.EventTicketReplied, requester.Type)
	require.Equal(t, "guest@example.com", requester.Recipient)
	require.Empty(t, requester.CCMail)
	require.Empty(t, requester.CCAdded)
	require.Equal(t, uuid.Nil, requester.CCWriter)

	require.Equal(t, []uuid.UUID{mailA}, copyMail.CCMail, "the writer is not mailed")
	require.Equal(t, notification.EventTicketReplied, copyMail.Type)
	require.Empty(t, copyMail.Recipient, "a copy's address is read when it is sent")
	require.Empty(t, copyMail.Kinds)
	require.Nil(t, copyMail.Payload, "built fresh, not a copy of the change")
	require.Empty(t, copyMail.CCAdded)

	require.Equal(t, []uuid.UUID{added}, copyAdded.CCAdded)
	require.Equal(t, notification.EventTicketCCAdded, copyAdded.Type)
	require.Empty(t, copyAdded.CCMail)
	require.Empty(t, copyAdded.Recipient)

	require.Equal(t, "guest@example.com", notice.Recipient, "the requester is told")
	require.Equal(t, notification.EventTicketCCAdded, notice.Type)
	require.Empty(t, notice.CCMail)
	require.Nil(t, notice.Payload)
}

// A copy's row holds no credential: its link is minted when it is sent, so the
// row is queued without a token, and a row that somehow carries a raw token is
// refused whatever copy fields it has.
func TestEncodeEvent_CCRowsHoldNoToken(t *testing.T) {
	row := notification.Event{Type: notification.EventTicketReplied, TicketID: uuid.New(),
		CCMail: []uuid.UUID{uuid.New()}, GuestLink: true}
	b, err := encodeEvent(row)
	require.NoError(t, err)
	require.NotContains(t, string(b), "token")
	got, err := notification.DecodeEvent(b)
	require.NoError(t, err)
	require.Empty(t, got.GuestToken)
	require.Len(t, got.CCMail, 1)

	raw := row
	raw.GuestToken = "raw-credential"
	_, err = encodeEvent(raw)
	require.ErrorIs(t, err, notification.ErrRawGuestToken)
}

// A change's guest link is the requester's, and it stays on the requester's mail
// only: no copy row is made with one, whatever the change carries (S2).
func TestSplit_CCRowsNeverCarryAGuestLink(t *testing.T) {
	ev := notification.Event{
		Type: notification.EventTicketReplied, TicketID: uuid.New(), OccurredAt: time.Now(),
		TrackingNumber: "GHD-2026-000012", Recipient: "guest@example.com", GuestLink: true,
		Kinds:             []notification.EventType{notification.EventTicketReplied},
		Payload:           map[string]any{"reply_id": uuid.New().String()},
		CCMail:            []uuid.UUID{uuid.New()},
		CCAdded:           []uuid.UUID{uuid.New()},
		CCNotifyRequester: true,
	}
	outbox := newFakeOutbox()
	split := NewChangeSplitter(&recorder{}, outbox, nil, newFakeStaffUsers(), fakeStaffGroups{}, fakeStaffFollowers{}, noOverrides, quietLog())
	ctx := context.WithValue(context.Background(), rowKey{}, uuid.New())
	require.NoError(t, split.Dispatch(ctx, ev))

	copies := 0
	for _, row := range outbox.rows {
		got, err := notification.DecodeEvent(row.event)
		require.NoError(t, err)
		if len(got.CCMail) == 0 && len(got.CCAdded) == 0 && !got.CCNotifyRequester {
			require.True(t, got.GuestLink, "the requester's own mail keeps its link")
			continue
		}
		if got.CCNotifyRequester {
			require.False(t, got.GuestLink, "the notice mints no link")
			require.Empty(t, got.GuestToken)
			continue
		}
		copies++
		require.False(t, got.GuestLink, "a copy's row carries a guest link")
		require.Empty(t, got.GuestToken, "a copy's row carries a token")
	}
	require.Equal(t, 2, copies, "the copy and the added copy; the notice is the requester's")
}

// A copy's row names the staff the change mails, so the send step can see that a
// copy who is one of them is not mailed twice (S3). The row gains nothing else.
func TestSplit_CCRowsNameTheStaffMailed(t *testing.T) {
	assignee, follower := staffUser("assignee"), staffUser("follower")
	copyID := uuid.New()
	ev := changeRow("guest@example.com", &assignee.ID, nil, nil)
	ev.CCMail = []uuid.UUID{copyID}
	outbox := newFakeOutbox()
	split := NewChangeSplitter(&recorder{}, outbox, nil, newFakeStaffUsers(assignee, follower), fakeStaffGroups{},
		fakeStaffFollowers{ev.TicketID: {follower.ID}}, noOverrides, quietLog())
	ctx := context.WithValue(context.Background(), rowKey{}, uuid.New())
	require.NoError(t, split.Dispatch(ctx, ev))

	var staffIDs []uuid.UUID
	var copyRow *notification.Event
	for _, row := range outbox.rows {
		got, err := notification.DecodeEvent(row.event)
		require.NoError(t, err)
		switch {
		case got.StaffUserID != nil:
			staffIDs = append(staffIDs, *got.StaffUserID)
		case len(got.CCMail) > 0:
			copyRow = &got
		}
	}
	require.NotEmpty(t, staffIDs, "the change mails staff")
	require.NotNil(t, copyRow)
	require.ElementsMatch(t, staffIDs, copyRow.CCStaff, "the copy's row names the staff the change mails")
	require.Equal(t, []uuid.UUID{copyID}, copyRow.CCMail)
}

// The guest flag a copy-added notice carries is the one the change carries: a
// guest requester's notice is the one that names the request page, and a
// signed-in requester's notice does not. The splitter builds the notice row fresh
// and must copy the flag onto it.
func TestSplit_TheNoticeCarriesTheGuestFlag(t *testing.T) {
	cases := []struct {
		name  string
		guest bool
	}{
		{"a guest requester", true},
		{"a signed-in requester", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ev := notification.Event{
				Type: notification.EventTicketCCAdded, TicketID: uuid.New(), OccurredAt: time.Now(),
				TrackingNumber: "GHD-2026-000010", Recipient: "requester@example.com",
				Kinds:             []notification.EventType{notification.EventTicketCCAdded},
				CCAdded:           []uuid.UUID{uuid.New()},
				CCNotifyRequester: true,
				CCRequesterGuest:  tc.guest,
			}
			outbox := newFakeOutbox()
			split := NewChangeSplitter(&recorder{}, outbox, nil, newFakeStaffUsers(), fakeStaffGroups{}, fakeStaffFollowers{}, noOverrides, quietLog())
			ctx := context.WithValue(context.Background(), rowKey{}, uuid.New())
			require.NoError(t, split.Dispatch(ctx, ev))

			var notices []notification.Event
			for _, row := range outbox.rows {
				got, err := notification.DecodeEvent(row.event)
				require.NoError(t, err)
				if got.CCNotifyRequester {
					notices = append(notices, got)
				}
			}
			require.Len(t, notices, 1, "one notice to the requester")
			require.Equal(t, tc.guest, notices[0].CCRequesterGuest)
		})
	}
}

// A guest create with copies: the domain now emits one create event that names
// the guest as the requester notified as a guest. The splitter must put that flag
// on the notice row, and the rendered notice must name /track and not a
// signed-in ticket page. This passes before the domain fix by design: the domain
// test is what proves the defect; this pins the end-to-end mail for the shape the
// domain now emits.
func TestSplit_GuestCreateWithCopiesSendsTheGuestNotice(t *testing.T) {
	cases := []struct {
		name  string
		guest bool
	}{
		{"a guest requester", true},
		{"a signed-in requester", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ev := notification.Event{
				Type: notification.EventTicketCreated, TicketID: goldenTicketID, OccurredAt: time.Now(),
				TrackingNumber: "GHD-2026-000010", Recipient: "walkin@example.com", GuestLink: tc.guest,
				Kinds:             []notification.EventType{notification.EventTicketCreated},
				CCAdded:           []uuid.UUID{uuid.New()},
				CCNotifyRequester: true,
				CCRequesterGuest:  tc.guest,
			}
			outbox := newFakeOutbox()
			split := NewChangeSplitter(&recorder{}, outbox, nil, newFakeStaffUsers(), fakeStaffGroups{}, fakeStaffFollowers{}, noOverrides, quietLog())
			ctx := context.WithValue(context.Background(), rowKey{}, uuid.New())
			require.NoError(t, split.Dispatch(ctx, ev))

			var notice notification.Event
			n := 0
			for _, row := range outbox.rows {
				got, err := notification.DecodeEvent(row.event)
				require.NoError(t, err)
				if got.CCNotifyRequester {
					notice = got
					n++
				}
			}
			require.Equal(t, 1, n, "one notice to the requester")
			require.Equal(t, notification.EventTicketCCAdded, notice.Type)
			require.Equal(t, tc.guest, notice.CCRequesterGuest)
			require.False(t, notice.GuestLink, "the notice mints no link")
			require.Empty(t, notice.GuestToken)

			body := captureMessage(t, func(d *EmailDispatcher) error {
				return d.Dispatch(context.Background(), notice)
			}, nil)
			if tc.guest {
				require.Contains(t, body, "https://help.example.com/track")
				require.Contains(t, body, "Use your original link")
				require.NotContains(t, body, "/tickets/")
				require.NotContains(t, body, "/g#")
			} else {
				require.Contains(t, body, "https://help.example.com/tickets/"+goldenTicketID.String())
				require.NotContains(t, body, "/track")
			}
		})
	}
}

// A requester change mails the new requester once: no staff member is mailed
// for it, and no copy row is made (#1124).
func TestChangeSplitter_RequesterChangedIsOneMailToTheNewRequester(t *testing.T) {
	assignee, member := staffUser("assignee"), staffUser("member")
	ev := notification.Event{
		Type: notification.EventTicketRequesterChanged, TicketID: uuid.New(), OccurredAt: time.Now(),
		TrackingNumber: "GHD-2026-000021", Recipient: "new@example.com",
		Kinds: []notification.EventType{notification.EventTicketRequesterChanged},
	}
	rig := newSplitRig(newFakeStaffUsers(assignee, member), fakeStaffGroups{}, fakeStaffFollowers{})
	rig.queue(t, ev)

	rig.drain(t)

	require.Len(t, rig.sent.got, 1, "one mail, to the new requester")
	got := rig.sent.got[0]
	require.Equal(t, notification.EventTicketRequesterChanged, got.Type)
	require.Equal(t, "new@example.com", got.Recipient)
	require.Nil(t, got.StaffUserID)
	require.Empty(t, got.Kinds)
}
