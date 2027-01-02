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

	_, err = env.h.svc.AddReply(ctx, ticket.ReplyInput{
		TicketID:             env.tk.ID,
		Body:                 "hi",
		Format:               ticket.TextFormatPlain,
		NotifyCustomer:       true,
		ReporterEmail:        "r@example.test",
		Actor:                env.requester(),
		ReopenWindowDays:     7,
		ReopenTargetStatusID: env.h.newStatus.ID,
	})
	require.NoError(t, err)
	evs := env.h.dispatcher.events
	require.NotEmpty(t, evs)
	require.Empty(t, evs[len(evs)-1].CCMail, "the requester's own reply mails no copy (owner ruling S4)")
	require.Equal(t, uuid.Nil, evs[len(evs)-1].CCWriter, "the requester wrote it, so no copy did")

	n := len(evs)
	_, err = env.h.svc.AddReply(ctx, ticket.ReplyInput{
		TicketID:             env.tk.ID,
		Body:                 "for staff",
		Format:               ticket.TextFormatPlain,
		Internal:             true,
		Actor:                env.staff(),
		ReopenWindowDays:     7,
		ReopenTargetStatusID: env.h.newStatus.ID,
	})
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
		_, err := env.h.svc.AddReply(ctx, ticket.ReplyInput{
			TicketID:             tk.ID,
			Body:                 "a reply",
			Format:               ticket.TextFormatPlain,
			Internal:             internal,
			NotifyCustomer:       notify,
			ReporterEmail:        to,
			Actor:                actor,
			ReopenWindowDays:     7,
			ReopenTargetStatusID: env.h.newStatus.ID,
		})
		return err
	}
	signedInCopy := func(c ticket.CCRecord) ticket.Actor {
		id := uuid.New()
		return ticket.Actor{UserID: &id, Role: user.RoleUser, CCID: &c.ID, CCTier: ticket.CCReply}
	}
	statusChange := func(env *ccEnv, tk ticket.Ticket, to uuid.UUID, actor ticket.Actor) error {
		_, err := env.h.svc.UpdateStatus(ctx, tk.ID, to, actor)
		return err
	}
	rows := []struct {
		name     string
		guest    bool
		closed   bool
		resolved bool
		policy   string
		wantErr  bool
		want     mailedSet
		run      func(env *ccEnv, tk ticket.Ticket, a ticket.CCRecord) error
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
				_, err := env.h.svc.AddCopyReplyByLink(ctx, a.ID, ticket.ReplyInput{
					TicketID:             tk.ID,
					Body:                 "a reply",
					Format:               ticket.TextFormatPlain,
					ReopenWindowDays:     7,
					ReopenTargetStatusID: env.h.newStatus.ID,
				})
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
				_, err := env.h.svc.AddCopyReplyByLink(ctx, a.ID, ticket.ReplyInput{
					TicketID:             tk.ID,
					Body:                 "a reply",
					Format:               ticket.TextFormatPlain,
					ReopenWindowDays:     7,
					ReopenTargetStatusID: env.h.newStatus.ID,
				})
				return err
			}},
		{name: "guest requester replies", guest: true, want: mailedSet{},
			run: func(env *ccEnv, tk ticket.Ticket, _ ticket.CCRecord) error {
				_, err := env.h.svc.AddGuestReply(ctx, ticket.ReplyInput{
					TicketID:             tk.ID,
					Body:                 "a reply",
					Format:               ticket.TextFormatPlain,
					ReopenWindowDays:     7,
					ReopenTargetStatusID: env.h.newStatus.ID,
				})
				return err
			}},
		{name: "staff reply, notify on, guest ticket", guest: true, want: mailedSet{true, []string{"a", "b"}},
			run: func(env *ccEnv, tk ticket.Ticket, _ ticket.CCRecord) error {
				return reply(env, tk, env.staff(), false, true)
			}},
		{name: "copy replies by its own link, guest ticket", guest: true, want: mailedSet{true, []string{"b"}},
			run: func(env *ccEnv, tk ticket.Ticket, a ticket.CCRecord) error {
				_, err := env.h.svc.AddCopyReplyByLink(ctx, a.ID, ticket.ReplyInput{
					TicketID:             tk.ID,
					Body:                 "a reply",
					Format:               ticket.TextFormatPlain,
					ReopenWindowDays:     7,
					ReopenTargetStatusID: env.h.newStatus.ID,
				})
				return err
			}},
		// A status change mails the requester when the requester is mailed (S1 of
		// the G4 round-2 review): the copies hear the same change.
		{name: "staff resolves, guest ticket", guest: true, want: mailedSet{true, []string{"a", "b"}},
			run: func(env *ccEnv, tk ticket.Ticket, _ ticket.CCRecord) error {
				return statusChange(env, tk, env.h.resolvedStatus.ID, env.staff())
			}},
		// The Resolve door (the UI's Resolve button) is a second route into
		// resolveInTx; it must name the copies too (S1 of the G4 round-3 review).
		{name: "staff resolves by the Resolve door, guest ticket", guest: true, want: mailedSet{true, []string{"a", "b"}},
			run: func(env *ccEnv, tk ticket.Ticket, _ ticket.CCRecord) error {
				_, err := env.h.svc.Resolve(ctx, tk.ID, "notes", env.staff())
				return err
			}},
		{name: "staff reopens a resolved guest ticket", guest: true, resolved: true, want: mailedSet{true, []string{"a", "b"}},
			run: func(env *ccEnv, tk ticket.Ticket, _ ticket.CCRecord) error {
				return statusChange(env, tk, env.h.newStatus.ID, env.staff())
			}},
		{name: "staff force-reopens a closed guest ticket", guest: true, closed: true, policy: ticket.ReopenPolicyStaffAdmin,
			want: mailedSet{true, []string{"a", "b"}},
			run: func(env *ccEnv, tk ticket.Ticket, _ ticket.CCRecord) error {
				_, err := env.h.svc.Reopen(ctx, tk.ID, env.h.newStatus.ID, env.staff())
				return err
			}},
		{name: "staff closes a guest ticket", guest: true, want: mailedSet{},
			run: func(env *ccEnv, tk ticket.Ticket, _ ticket.CCRecord) error {
				return env.h.svc.Close(ctx, tk.ID, env.staff())
			}},
		{name: "staff resolves, account ticket", want: mailedSet{},
			run: func(env *ccEnv, tk ticket.Ticket, _ ticket.CCRecord) error {
				return statusChange(env, tk, env.h.resolvedStatus.ID, env.staff())
			}},
	}
	for _, tc := range rows {
		t.Run(tc.name, func(t *testing.T) {
			env := newCCEnv(t)
			env.h.policy = tc.policy
			tk := env.tk
			if tc.guest {
				tk, _ = guestTicket(t, env.h)
			}
			if tc.resolved {
				stored := env.h.store.tickets[tk.ID]
				stored.StatusID = env.h.resolvedStatus.ID
				env.h.store.tickets[tk.ID] = stored
				tk = stored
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

// A staff member who holds a copy row and writes a public reply in the staff
// persona (not as the copy) is not mailed a copy of their own reply (S2 of the
// G4 round-2 review). The other copy still hears it.
func TestCopyMail_StaffWriterWithACopyRowIsNotMailed(t *testing.T) {
	env := newCCEnv(t)
	ctx := context.Background()
	st := env.staff()
	mine := copyRowOn(env, env.tk, true)
	other := copyRowOn(env, env.tk, true)
	rows := env.h.store.ccs[env.tk.ID]
	for i := range rows {
		if rows[i].ID == mine.ID {
			rows[i].UserID = uuid.NullUUID{UUID: *st.UserID, Valid: true}
		}
	}
	env.h.dispatcher.events = nil

	to := env.h.svc.ReplyRecipient(ctx, env.tk, st)
	_, err := env.h.svc.AddReply(ctx, ticket.ReplyInput{
		TicketID:             env.tk.ID,
		Body:                 "a reply",
		Format:               ticket.TextFormatPlain,
		NotifyCustomer:       true,
		ReporterEmail:        to,
		Actor:                st,
		ReopenWindowDays:     7,
		ReopenTargetStatusID: env.h.newStatus.ID,
	})
	require.NoError(t, err)
	evs := env.h.dispatcher.events
	require.NotEmpty(t, evs)
	ev := evs[len(evs)-1]
	require.NotContains(t, ev.CCMail, mine.ID, "the writer's own copy row is not named for mail")
	require.Equal(t, []uuid.UUID{other.ID}, ev.CCMail)
	require.Equal(t, mailedSet{true, []string{"b"}}, mailedOf(ev, map[uuid.UUID]string{mine.ID: "a", other.ID: "b"}))
}

// SF-1: only a copy acting as a copy makes a change copy-caused. A staff member
// who also holds a copy row writes as staff: the row is the writer (so it is not
// mailed its own reply), but the change is charged to the staff budget, not to
// the copy budget that a copy's replies spend.
func TestCCFromCopy_OnlyACopyActingAsACopyMarksTheChange(t *testing.T) {
	ctx := context.Background()
	agent := &user.User{ID: uuid.New(), Email: "agent@example.test", Role: user.RoleStaff}
	env := newCCEnv(t, agent)
	_, err := env.add(env.requester(), true, "agent@example.test", "b@example.test")
	require.NoError(t, err)
	agentRow := env.rowFor(t, "agent@example.test")
	copyB := env.rowFor(t, "b@example.test")

	staff := ticket.Actor{UserID: &agent.ID, Role: user.RoleStaff}
	_, err = env.h.svc.AddReply(ctx, ticket.ReplyInput{
		TicketID:             env.tk.ID,
		Body:                 "from staff",
		Format:               ticket.TextFormatPlain,
		NotifyCustomer:       true,
		ReporterEmail:        env.h.svc.ReplyRecipient(ctx, env.tk, staff),
		Actor:                staff,
		ReopenWindowDays:     7,
		ReopenTargetStatusID: env.h.newStatus.ID,
	})
	require.NoError(t, err)
	evs := env.h.dispatcher.events
	staffEv := evs[len(evs)-1]
	require.Equal(t, agentRow.ID, staffEv.CCWriter, "the agent's own copy row is the writer, so it is not mailed")
	require.Contains(t, staffEv.CCMail, copyB.ID)
	require.False(t, staffEv.CCFromCopy, "staff wrote this change, so no copy made it")

	id := uuid.New()
	copyActor := ticket.Actor{UserID: &id, Role: user.RoleUser, CCID: &copyB.ID, CCTier: ticket.CCReply}
	_, err = env.h.svc.AddReply(ctx, ticket.ReplyInput{
		TicketID:             env.tk.ID,
		Body:                 "from a copy",
		Format:               ticket.TextFormatPlain,
		NotifyCustomer:       true,
		ReporterEmail:        env.h.svc.ReplyRecipient(ctx, env.tk, copyActor),
		Actor:                copyActor,
		ReopenWindowDays:     7,
		ReopenTargetStatusID: env.h.newStatus.ID,
	})
	require.NoError(t, err)
	evs = env.h.dispatcher.events
	require.True(t, evs[len(evs)-1].CCFromCopy, "a copy acting as itself made this change")
}
