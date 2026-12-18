package ticket_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/notification"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// A staff add of copies on a ticket whose requester account was soft-deleted
// succeeds (S3 of the G4 round-2 review). The requester has no address to mail,
// so the add raises its event and no notice goes anywhere.
func TestAddCCs_DeletedRequesterStillTakesCopies(t *testing.T) {
	env := newCCEnv(t)
	env.h.svc.SetUserEmailLookup(func(context.Context, uuid.UUID) (string, error) { return "", user.ErrNotFound })
	env.h.dispatcher.events = nil

	out, err := env.add(env.staff(), true, "new@external.example")
	require.NoError(t, err, "a deleted requester does not stop a staff add")
	require.Len(t, out, 1)
	require.Len(t, env.rows(t), 1)

	evs := env.h.dispatcher.events
	require.Len(t, evs, 1)
	ev := evs[0]
	require.Equal(t, []notification.EventType{notification.EventTicketCCAdded}, ev.Kinds)
	require.Len(t, ev.CCAdded, 1)
	require.False(t, ev.GuestLink)
	require.Empty(t, ev.Recipient, "there is no address to send the requester's notice to")
}
