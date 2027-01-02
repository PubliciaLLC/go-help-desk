package ticket_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/notification"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
)

// A copy added is announced (B1, design §3.4): one ticket.cc_added event per
// committed add, carrying the new rows, and the requester is told unless the
// requester added the copy from their own signed-in session.

func TestAddCCs_RaisesCCAddedWithTheNewRowsOnly(t *testing.T) {
	env := newCCEnv(t)
	const addr = "new@external.example"

	_, err := env.add(env.requester(), true, addr)
	require.NoError(t, err)
	require.Len(t, env.h.dispatcher.events, 1, "one committed add, one event")
	ev := env.h.dispatcher.events[0]
	require.Equal(t, []notification.EventType{notification.EventTicketCCAdded}, ev.Kinds)
	require.Equal(t, notification.EventTicketCCAdded, ev.Type)
	require.Equal(t, []uuid.UUID{env.rowFor(t, addr).ID}, ev.CCAdded, "the new row, and only it")
	require.False(t, ev.CCNotifyRequester, "the requester added it from their own session")
	require.False(t, ev.CCRequesterGuest, "a signed-in requester is not a guest")

	env.h.dispatcher.events = nil
	_, err = env.add(env.requester(), true, addr)
	require.NoError(t, err)
	require.Empty(t, env.h.dispatcher.events, "a no-change re-add raises nothing")

	// A staff add of a copy the requester made is an upgrade in place: no new row,
	// nothing to announce as added.
	const upgraded = "upgrade@external.example"
	_, err = env.add(env.staff(), false, upgraded)
	require.NoError(t, err)
	env.h.dispatcher.events = nil
	_, err = env.add(env.staff(), true, upgraded)
	require.NoError(t, err)
	require.Empty(t, env.h.dispatcher.events, "an upgrade in place adds no copy, so it raises nothing")
}

func TestAddCCs_StaffAddNotifiesTheRequester(t *testing.T) {
	env := newCCEnv(t)
	const addr = "staffcopy@external.example"

	_, err := env.add(env.staff(), false, addr)
	require.NoError(t, err)
	require.Len(t, env.h.dispatcher.events, 1)
	ev := env.h.dispatcher.events[0]
	require.Equal(t, []uuid.UUID{env.rowFor(t, addr).ID}, ev.CCAdded)
	require.True(t, ev.CCNotifyRequester, "staff added a copy on the requester's ticket")
	require.False(t, ev.CCRequesterGuest, "an account ticket's requester is not a guest, so the notice names /tickets/{id}")
}

func TestAddCCs_GuestLinkAddNotifiesTheRequester(t *testing.T) {
	env := newCCEnv(t)
	guest := "guest@external.example"
	const addr = "leaked@external.example"
	tk := ticket.Ticket{DescriptionFormat: ticket.TextFormatPlain, SourceChannel: ticket.ChannelWeb,
		ID: uuid.New(), TrackingNumber: "HD-000300", Subject: "Guest ticket",
		StatusID: env.h.newStatus.ID, GuestEmail: &guest, CreatedAt: time.Now(), UpdatedAt: time.Now()}
	env.h.store.seed(tk)

	_, err := guestAdd(env, tk, "203.0.113.9", addr)
	require.NoError(t, err)
	require.Len(t, env.h.dispatcher.events, 1, "a leaked link adding a copy is announced")
	ev := env.h.dispatcher.events[0]
	require.True(t, ev.CCNotifyRequester, "the guest link is not the requester's own session")
	require.Equal(t, guest, ev.Recipient, "the notice goes to the guest's address")
	require.False(t, ev.GuestLink, "the notice mints no link, so the guest's live link is not rotated")
	require.True(t, ev.CCRequesterGuest, "a guest requester is sent the request page, not a sign-in link")
	require.Equal(t, []uuid.UUID{env.h.store.ccs[tk.ID][0].ID}, ev.CCAdded)
}

func TestCreate_OneEventCarriesCCAdded(t *testing.T) {
	env := newCCEnv(t)
	const addr = "filed@external.example"

	tk, err := createWithCopies(t, env, true, ticket.CreateInput{CCs: []string{addr}})
	require.NoError(t, err)
	require.Len(t, env.h.dispatcher.events, 1, "the create is one change, one event")
	ev := env.h.dispatcher.events[0]
	require.Equal(t, tk.ID, ev.TicketID)
	require.Equal(t, []notification.EventType{notification.EventTicketCreated}, ev.Kinds)
	require.Equal(t, []uuid.UUID{env.h.store.ccs[tk.ID][0].ID}, ev.CCAdded)
	require.True(t, ev.CCNotifyRequester, "staff filed on the requester's behalf")
}

func TestCreate_RequesterFiledAddsNoNotice(t *testing.T) {
	env := newCCEnv(t)
	const addr = "mine@external.example"

	tk, err := createWithCopies(t, env, false, ticket.CreateInput{CCs: []string{addr}})
	require.NoError(t, err)
	require.Len(t, env.h.dispatcher.events, 1)
	ev := env.h.dispatcher.events[0]
	require.Equal(t, []uuid.UUID{env.h.store.ccs[tk.ID][0].ID}, ev.CCAdded)
	require.False(t, ev.CCNotifyRequester, "the requester filed it, and added the copy from their own session")
}

func TestAddCCs_RolledBackAddRaisesNothing(t *testing.T) {
	env := newCCEnv(t)
	env.h.auditStore.failOnCall = env.h.auditStore.calls + 1

	_, err := env.add(env.requester(), false, "lost@external.example")
	require.Error(t, err)
	require.Empty(t, env.h.dispatcher.events, "a rolled-back add announces nothing")
}

// A create that files copies for a guest requester names the guest as a guest,
// as a later add does: the notice goes to the guest's address and is marked
// CCRequesterGuest, so it names /track rather than a signed-in ticket page.
func TestCreate_CopyNoticeNamesAGuestRequesterAsAGuest(t *testing.T) {
	const guest = "walkin@external.example"
	const copyAddr = "copy@external.example"
	cases := []struct {
		name       string
		build      func(t *testing.T, env *ccEnv) (ticket.Ticket, error)
		wantNotify bool
		wantGuest  bool
	}{
		{
			name: "staff file for a guest address",
			build: func(t *testing.T, env *ccEnv) (ticket.Ticket, error) {
				filer := uuid.New()
				g := guest
				return env.h.svc.Create(context.Background(), ticket.CreateInput{
					DescriptionFormat: ticket.TextFormatPlain, SourceChannel: ticket.ChannelWeb,
					Subject: "Printer broken", Description: "d", CategoryID: uuid.New(),
					GuestEmail: &g, GuestName: "Walk In",
					FiledBy: &filer, CCStaff: true, CCs: []string{copyAddr},
				})
			},
			wantNotify: true,
			wantGuest:  true,
		},
		{
			name: "staff file for an account",
			build: func(t *testing.T, env *ccEnv) (ticket.Ticket, error) {
				return createWithCopies(t, env, true, ticket.CreateInput{CCs: []string{copyAddr}})
			},
			wantNotify: true,
			wantGuest:  false,
		},
		{
			name: "the requester files their own",
			build: func(t *testing.T, env *ccEnv) (ticket.Ticket, error) {
				return createWithCopies(t, env, false, ticket.CreateInput{CCs: []string{copyAddr}})
			},
			wantNotify: false,
			wantGuest:  false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := newCCEnv(t)
			_, err := tc.build(t, env)
			require.NoError(t, err)
			require.Len(t, env.h.dispatcher.events, 1, "the create is one change, one event")
			ev := env.h.dispatcher.events[0]
			require.Equal(t, []notification.EventType{notification.EventTicketCreated}, ev.Kinds)
			require.Len(t, ev.CCAdded, 1)
			require.Equal(t, tc.wantNotify, ev.CCNotifyRequester)
			require.Equal(t, tc.wantGuest, ev.CCRequesterGuest)
			if tc.wantGuest {
				require.Equal(t, guest, ev.Recipient, "the notice goes to the guest's address")
				require.True(t, ev.GuestLink, "the ticket-received mail keeps the guest's first link")
			}
		})
	}
}

// An existing ticket's staff add of a copy names a guest requester as a guest.
// No test pinned this before; the guest-link add above is the only guest add.
func TestAddCCs_StaffAddOnAGuestTicketNotifiesAsAGuest(t *testing.T) {
	env := newCCEnv(t)
	guest := "guest@external.example"
	const addr = "staffcopy@external.example"
	tk := ticket.Ticket{DescriptionFormat: ticket.TextFormatPlain, SourceChannel: ticket.ChannelWeb,
		ID: uuid.New(), TrackingNumber: "HD-000301", Subject: "Guest ticket",
		StatusID: env.h.newStatus.ID, GuestEmail: &guest, CreatedAt: time.Now(), UpdatedAt: time.Now()}
	env.h.store.seed(tk)

	_, err := env.h.svc.AddCCs(context.Background(), tk.ID, []string{addr}, false, env.staff())
	require.NoError(t, err)
	require.Len(t, env.h.dispatcher.events, 1)
	ev := env.h.dispatcher.events[0]
	require.True(t, ev.CCNotifyRequester, "staff added a copy on the guest's ticket")
	require.True(t, ev.CCRequesterGuest, "a guest requester is sent the request page, not a sign-in link")
	require.False(t, ev.GuestLink, "the notice mints no link")
}
