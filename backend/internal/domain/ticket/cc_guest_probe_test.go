package ticket_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// Addendum 5(a): a guest's probes that reach the holder lookup and are refused
// keep their per-client unit; the (N+1)th probe is the budget refusal. Nothing
// is refunded once the lookup ran, so a refused probe is never free.
func TestGuestCopies_ProbesRefusedAfterTheLookupKeepTheClientUnit(t *testing.T) {
	svc := ccAccount(user.RoleUser, ccService, func(u *user.User) { u.Email = "svc@customer.example" })
	env := newCCEnv(t, svc)
	env.limits.AddsPerHour = 3
	for i := 0; i < 3; i++ {
		tk := seedGuestTicket(t, env.h, uuid.NewString()[:8]+"@guest.example")
		_, err := guestAdd(env, tk, "prober", "svc@customer.example")
		require.ErrorIs(t, err, ticket.ErrCCAddressUnavailable, "probe %d", i)
	}
	tk := seedGuestTicket(t, env.h, uuid.NewString()[:8]+"@guest.example")
	_, err := guestAdd(env, tk, "prober", "svc@customer.example")
	requireRateLimited(t, err)
}

// Addendum 5(b): a guest actor with no client key fails closed. Every key-less
// guest actor shares one client budget, not none, so a missing key is no way
// round the per-client unit.
func TestGuestCopies_KeyLessGuestActorsShareOneClientBudget(t *testing.T) {
	env := newCCEnv(t)
	env.limits.AddsPerHour = 2
	for i := 0; i < 2; i++ {
		tk := seedGuestTicket(t, env.h, uuid.NewString()[:8]+"@guest.example")
		_, err := env.h.svc.AddCCs(context.Background(), tk.ID,
			[]string{uuid.NewString()[:8] + "@external.example"}, false, ticket.GuestActor(uuid.Nil))
		require.NoError(t, err, "add %d", i)
	}
	tk := seedGuestTicket(t, env.h, uuid.NewString()[:8]+"@guest.example")
	_, err := env.h.svc.AddCCs(context.Background(), tk.ID,
		[]string{"third@external.example"}, false, ticket.GuestActor(uuid.Nil))
	requireRateLimited(t, err)
}
