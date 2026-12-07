package ticket_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
)

// A public reply names every copy on the ticket for the send step (#696); an
// internal note names none. The splitter then decides who is actually mailed.
func TestReply_CopiesAreNamedOnAPublicReplyOnly(t *testing.T) {
	env := newCCEnv(t)
	ctx := context.Background()
	_, err := env.add(env.requester(), true, "copy@example.test")
	require.NoError(t, err)
	row := env.rowFor(t, "copy@example.test")

	_, err = env.h.svc.AddReply(ctx, env.tk.ID, "hi", ticket.TextFormatPlain, false, true, "r@example.test",
		env.requester(), 7, env.h.newStatus.ID)
	require.NoError(t, err)
	evs := env.h.dispatcher.events
	require.NotEmpty(t, evs)
	require.Equal(t, []uuid.UUID{row.ID}, evs[len(evs)-1].CCMail, "a public reply names the copy")
	require.Equal(t, uuid.Nil, evs[len(evs)-1].CCWriter, "the requester wrote it, so no copy did")

	n := len(evs)
	_, err = env.h.svc.AddReply(ctx, env.tk.ID, "for staff", ticket.TextFormatPlain, true, false, "",
		env.staff(), 7, env.h.newStatus.ID)
	require.NoError(t, err)
	evs = env.h.dispatcher.events
	require.Greater(t, len(evs), n)
	require.Empty(t, evs[len(evs)-1].CCMail, "an internal note names no copy")
}
