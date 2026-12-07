package ticket_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
)

// A guest's copy budgets (WP-11b, addendum 2). A guest files for free, so a
// budget keyed on the ticket is no budget: a fresh ticket was a fresh allowance.
// The adds are counted under the guest address, under the client address the
// link request came from, and under one global guest-side day. A refused unit is
// refunded, and the units of an add that was refused are not spent.

// seedGuestTicket is a guest's ticket, with its address as the requester's.
func seedGuestTicket(t *testing.T, h *harness, email string) ticket.Ticket {
	t.Helper()
	tk := ticket.Ticket{DescriptionFormat: ticket.TextFormatPlain, SourceChannel: ticket.ChannelWeb,
		ID:             uuid.New(),
		TrackingNumber: ticket.TrackingNumber("HD-" + uuid.NewString()[:8]),
		Subject:        "Guest ticket",
		GuestEmail:     &email,
		StatusID:       h.newStatus.ID,
	}
	h.store.seed(tk)
	return tk
}

// guestAdd is one add by a guest's own link, from the given client.
func guestAdd(env *ccEnv, tk ticket.Ticket, client string, emails ...string) ([]ticket.CCAddOutcome, error) {
	actor := ticket.GuestActor(uuid.Nil).WithClientAddress(client)
	return env.h.svc.AddCCs(context.Background(), tk.ID, emails, false, actor)
}

// hourlySpentKey is the units spent under one key of the hourly copy budget.
func (e *ccEnv) hourlySpentKey(t *testing.T, key string) int {
	t.Helper()
	n, err := e.mem.Spent(context.Background(), "cc-add:"+key, time.Now())
	require.NoError(t, err)
	return n
}

func addressDigestOf(email string) string {
	sum := sha256.Sum256([]byte(email))
	return hex.EncodeToString(sum[:])
}

func requireRateLimited(t *testing.T, err error) {
	t.Helper()
	var rl *ticket.CCRateLimited
	require.True(t, errors.As(err, &rl), "want a budget refusal, got %v", err)
}

func TestGuestCopies_AddressBudgetIsNotMintedByTickets(t *testing.T) {
	env := newCCEnv(t)
	env.limits.AddsPerHour = 2
	env.limits.GuestAddsPerDay = 100
	const email = "ada@guest.example"
	first := seedGuestTicket(t, env.h, email)
	second := seedGuestTicket(t, env.h, email)
	third := seedGuestTicket(t, env.h, email)

	// Each ticket is a new one for the same person: the address's budget is shared.
	_, err := guestAdd(env, first, "client-1", "one@external.example")
	require.NoError(t, err)
	_, err = guestAdd(env, second, "client-2", "two@external.example")
	require.NoError(t, err)
	_, err = guestAdd(env, third, "client-3", "three@external.example")
	requireRateLimited(t, err)

	// Another guest address has its own budget.
	other := seedGuestTicket(t, env.h, "bob@guest.example")
	_, err = guestAdd(env, other, "client-4", "four@external.example")
	require.NoError(t, err)
}

func TestGuestCopies_ClientBudgetIsNotMintedByAddresses(t *testing.T) {
	env := newCCEnv(t)
	env.limits.AddsPerHour = 3
	env.limits.GuestAddsPerDay = 100

	// Many guest addresses, one client: the client's budget is the limit.
	for i, email := range []string{"a@guest.example", "b@guest.example", "c@guest.example"} {
		tk := seedGuestTicket(t, env.h, email)
		_, err := guestAdd(env, tk, "one-client", uuid.NewString()[:8]+"@external.example")
		require.NoError(t, err, "add %d", i)
	}
	fourth := seedGuestTicket(t, env.h, "d@guest.example")
	_, err := guestAdd(env, fourth, "one-client", "fourth@external.example")
	requireRateLimited(t, err)

	// A different client is not counted against that one.
	elsewhere := seedGuestTicket(t, env.h, "e@guest.example")
	_, err = guestAdd(env, elsewhere, "other-client", "fifth@external.example")
	require.NoError(t, err)
}

func TestGuestCopies_GlobalGuestDayBudget(t *testing.T) {
	env := newCCEnv(t)
	env.limits.AddsPerHour = 100
	env.limits.GuestAddsPerDay = 2

	for i, email := range []string{"a@guest.example", "b@guest.example"} {
		tk := seedGuestTicket(t, env.h, email)
		_, err := guestAdd(env, tk, uuid.NewString(), uuid.NewString()[:8]+"@external.example")
		require.NoError(t, err, "add %d", i)
	}
	third := seedGuestTicket(t, env.h, "c@guest.example")
	_, err := guestAdd(env, third, uuid.NewString(), "third@external.example")
	requireRateLimited(t, err)

	// The global budget is for guests: a signed-in requester is not counted by it.
	_, err = env.add(env.requester(), false, "requester@external.example")
	require.NoError(t, err)
}

func TestGuestCopies_ARefusedAddSpendsNoAddressUnit(t *testing.T) {
	env := newCCEnv(t)
	env.limits.AddsPerHour = 1
	env.limits.GuestAddsPerDay = 100
	first := seedGuestTicket(t, env.h, "first@guest.example")
	_, err := guestAdd(env, first, "shared-client", "one@external.example")
	require.NoError(t, err)

	// The client's unit is spent, so this second guest address is refused at the
	// client unit, and its own address unit is given back, not spent.
	second := seedGuestTicket(t, env.h, "second@guest.example")
	_, err = guestAdd(env, second, "shared-client", "two@external.example")
	requireRateLimited(t, err)
	require.Equal(t, 0, env.hourlySpentKey(t, "guest:"+addressDigestOf("second@guest.example")),
		"the refused add did not spend the guest address's unit")
}
