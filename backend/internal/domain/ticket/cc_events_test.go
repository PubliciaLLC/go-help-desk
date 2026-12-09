package ticket_test

import (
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
