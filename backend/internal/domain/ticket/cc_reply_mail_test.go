package ticket_test

import (
	"context"
	"sort"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/notification"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// A public reply names every copy on the ticket for the send step (#696); an
// internal note names none. The splitter then decides who is actually mailed.
func TestReply_CopiesAreNamedOnAPublicReplyOnly(t *testing.T) {
	env := newCCEnv(t)
	ctx := context.Background()
	_, err := env.add(env.requester(), true, "copy@example.test")
	require.NoError(t, err)
	_ = env.rowFor(t, "copy@example.test")

	_, err = env.h.svc.AddReply(ctx, env.tk.ID, "hi", ticket.TextFormatPlain, false, true, "r@example.test",
		env.requester(), 7, env.h.newStatus.ID)
	require.NoError(t, err)
	evs := env.h.dispatcher.events
	require.NotEmpty(t, evs)
	require.Empty(t, evs[len(evs)-1].CCMail, "the requester's own reply mails no copy (owner ruling S4)")
	require.Equal(t, uuid.Nil, evs[len(evs)-1].CCWriter, "the requester wrote it, so no copy did")

	n := len(evs)
	_, err = env.h.svc.AddReply(ctx, env.tk.ID, "for staff", ticket.TextFormatPlain, true, false, "",
		env.staff(), 7, env.h.newStatus.ID)
	require.NoError(t, err)
	evs = env.h.dispatcher.events
	require.Greater(t, len(evs), n)
	require.Empty(t, evs[len(evs)-1].CCMail, "an internal note names no copy")
}

// mailedSet is who a change's mail goes to: the requester, and the copies (by
// address). It is read off the event the way the splitter reads it: the
// requester is mailed when the event carries an address or a guest link, and
// the copies are mailed only then, never the writer.
type mailedSet struct {
	Requester bool
	Copies    []string
}

func mailedOf(ev notification.Event, emailOf map[uuid.UUID]string) mailedSet {
	var got mailedSet
	got.Requester = ev.Recipient != "" || ev.GuestLink
	if !got.Requester {
		return got
	}
	for _, id := range ev.CCMail {
		if id != ev.CCWriter {
			got.Copies = append(got.Copies, emailOf[id])
		}
	}
	sort.Strings(got.Copies)
	return got
}

// Owner ruling S4: copies hear what the requester hears, and nothing else. A
// copy is mailed exactly when the requester is mailed for that change, minus the
// writer; a requester's own reply mails no copy; an internal note mails nobody.
// Two copies, named a and b, sit on each ticket.
func TestCopyMail_ExactMailedSet(t *testing.T) {
	ctx := context.Background()
	reply := func(env *ccEnv, tk ticket.Ticket, actor ticket.Actor, internal, notify bool) error {
		var to string
		if notify {
			to = env.h.svc.ReplyRecipient(ctx, tk, actor)
		}
		_, err := env.h.svc.AddReply(ctx, tk.ID, "a reply", ticket.TextFormatPlain, internal, notify, to, actor, 7, env.h.newStatus.ID)
		return err
	}
	signedInCopy := func(c ticket.CCRecord) ticket.Actor {
		id := uuid.New()
		return ticket.Actor{UserID: &id, Role: user.RoleUser, CCID: &c.ID, CCTier: ticket.CCReply}
	}
	rows := []struct {
		name    string
		guest   bool
		closed  bool
		wantErr bool
		want    mailedSet
		run     func(env *ccEnv, tk ticket.Ticket, a ticket.CCRecord) error
	}{
		{name: "staff reply, notify on", want: mailedSet{true, []string{"a", "b"}},
			run: func(env *ccEnv, tk ticket.Ticket, _ ticket.CCRecord) error {
				return reply(env, tk, env.staff(), false, true)
			}},
		{name: "staff reply, notify off", want: mailedSet{},
			run: func(env *ccEnv, tk ticket.Ticket, _ ticket.CCRecord) error {
				return reply(env, tk, env.staff(), false, false)
			}},
		{name: "staff internal note", want: mailedSet{},
			run: func(env *ccEnv, tk ticket.Ticket, _ ticket.CCRecord) error {
				return reply(env, tk, env.staff(), true, false)
			}},
		{name: "signed-in copy replies, notify on", want: mailedSet{true, []string{"b"}},
			run: func(env *ccEnv, tk ticket.Ticket, a ticket.CCRecord) error {
				return reply(env, tk, signedInCopy(a), false, true)
			}},
		{name: "copy replies by its own link", want: mailedSet{true, []string{"b"}},
			run: func(env *ccEnv, tk ticket.Ticket, a ticket.CCRecord) error {
				_, err := env.h.svc.AddCopyReplyByLink(ctx, tk.ID, a.ID, "a reply", ticket.TextFormatPlain, 7, env.h.newStatus.ID)
				return err
			}},
		{name: "requester replies on own ticket", want: mailedSet{true, nil},
			run: func(env *ccEnv, tk ticket.Ticket, _ ticket.CCRecord) error {
				return reply(env, tk, env.requester(), false, true)
			}},
		{name: "staff reply, notify on, ticket Closed", closed: true, want: mailedSet{true, []string{"a", "b"}},
			run: func(env *ccEnv, tk ticket.Ticket, _ ticket.CCRecord) error {
				return reply(env, tk, env.staff(), false, true)
			}},
		{name: "copy replies by its own link, ticket Closed", closed: true, wantErr: true, want: mailedSet{},
			run: func(env *ccEnv, tk ticket.Ticket, a ticket.CCRecord) error {
				_, err := env.h.svc.AddCopyReplyByLink(ctx, tk.ID, a.ID, "a reply", ticket.TextFormatPlain, 7, env.h.newStatus.ID)
				return err
			}},
		{name: "guest requester replies", guest: true, want: mailedSet{},
			run: func(env *ccEnv, tk ticket.Ticket, _ ticket.CCRecord) error {
				_, err := env.h.svc.AddGuestReply(ctx, tk.ID, "a reply", ticket.TextFormatPlain, 7, env.h.newStatus.ID)
				return err
			}},
		{name: "staff reply, notify on, guest ticket", guest: true, want: mailedSet{true, []string{"a", "b"}},
			run: func(env *ccEnv, tk ticket.Ticket, _ ticket.CCRecord) error {
				return reply(env, tk, env.staff(), false, true)
			}},
		{name: "copy replies by its own link, guest ticket", guest: true, want: mailedSet{true, []string{"b"}},
			run: func(env *ccEnv, tk ticket.Ticket, a ticket.CCRecord) error {
				_, err := env.h.svc.AddCopyReplyByLink(ctx, tk.ID, a.ID, "a reply", ticket.TextFormatPlain, 7, env.h.newStatus.ID)
				return err
			}},
	}
	for _, tc := range rows {
		t.Run(tc.name, func(t *testing.T) {
			env := newCCEnv(t)
			tk := env.tk
			if tc.guest {
				tk, _ = guestTicket(t, env.h)
			}
			if tc.closed {
				require.NoError(t, env.h.svc.Close(ctx, tk.ID, ticket.Actor{UserID: ptr(uuid.New()), Role: user.RoleStaff}))
			}
			a := copyRowOn(env, tk, true)
			b := copyRowOn(env, tk, true)
			env.h.dispatcher.events = nil

			err := tc.run(env, tk, a)
			if tc.wantErr {
				require.Error(t, err)
				require.Empty(t, env.h.dispatcher.events, "a refused write raises nothing")
				return
			}
			require.NoError(t, err)
			require.NotEmpty(t, env.h.dispatcher.events)
			ev := env.h.dispatcher.events[len(env.h.dispatcher.events)-1]
			require.Equal(t, tc.want, mailedOf(ev, map[uuid.UUID]string{a.ID: "a", b.ID: "b"}))
		})
	}
}
