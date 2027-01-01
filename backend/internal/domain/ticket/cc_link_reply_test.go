package ticket_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
)

// A copy's reply by its own link (WP-11b 2): the reply is written as the copy's,
// with its row (cc_id, by_cc) and its tier judged as a signed-in copy's is. A
// read-only copy is refused (ErrForbidden, which the guest answers 404), and the
// lifecycle is the requester's: a Closed ticket and a Resolved one past its window
// take no reply.

const linkReply = "a reply from a copy's link"

// copyRowOn puts a copy row on the ticket in the fake store, with the tier its
// fields give, and returns it.
func copyRowOn(e *ccEnv, tk ticket.Ticket, canReply bool) ticket.CCRecord {
	row := ticket.CCRecord{ID: uuid.New(), TicketID: tk.ID, Email: "copy-" + uuid.NewString()[:8] + "@external.example",
		AddedBy: "staff", CanReply: canReply, StaffGrant: true}
	e.h.store.ccs[tk.ID] = append(e.h.store.ccs[tk.ID], row)
	return row
}

func TestAddCopyReplyByLink_TheCopyReplies(t *testing.T) {
	env := newCCEnv(t)
	row := copyRowOn(env, env.tk, true)

	got, err := env.h.svc.AddCopyReplyByLink(context.Background(), row.ID, ticket.ReplyInput{
		TicketID:             env.tk.ID,
		Body:                 linkReply,
		Format:               ticket.TextFormatPlain,
		ReopenWindowDays:     7,
		ReopenTargetStatusID: uuid.New(),
	})
	require.NoError(t, err)
	require.NotNil(t, got.CCID)
	require.Equal(t, row.ID, *got.CCID, "the reply names the copy row it came by")
	require.True(t, got.ByCC, "a copy's reply is on the copy side")
	require.Nil(t, got.AuthorID, "a link has no account, so the reply has no author")

	stored := env.h.store.replies[env.tk.ID]
	require.Len(t, stored, 1)
	require.Equal(t, row.ID, *stored[0].CCID)
	require.True(t, stored[0].ByCC)
}

func TestAddCopyReplyByLink_ReadOnlyIsForbidden(t *testing.T) {
	env := newCCEnv(t)
	row := copyRowOn(env, env.tk, false)

	_, err := env.h.svc.AddCopyReplyByLink(context.Background(), row.ID, ticket.ReplyInput{
		TicketID:             env.tk.ID,
		Body:                 linkReply,
		Format:               ticket.TextFormatPlain,
		ReopenWindowDays:     7,
		ReopenTargetStatusID: uuid.New(),
	})
	require.ErrorIs(t, err, ticket.ErrForbidden)
	require.Empty(t, env.h.store.replies[env.tk.ID], "a read-only copy writes nothing")
}

func TestAddCopyReplyByLink_LifecycleIsTheRequestersOwn(t *testing.T) {
	t.Run("a Closed ticket takes no reply from a copy", func(t *testing.T) {
		env := newCCEnv(t)
		row := copyRowOn(env, env.tk, true)
		staff := env.staff()
		require.NoError(t, env.h.svc.Close(context.Background(), env.tk.ID, staff))

		_, err := env.h.svc.AddCopyReplyByLink(context.Background(), row.ID, ticket.ReplyInput{
			TicketID:             env.tk.ID,
			Body:                 linkReply,
			Format:               ticket.TextFormatPlain,
			ReopenWindowDays:     7,
			ReopenTargetStatusID: uuid.New(),
		})
		require.ErrorIs(t, err, ticket.ErrClosed)
	})

	t.Run("a Resolved ticket past its window takes no reply from a copy", func(t *testing.T) {
		env := newCCEnv(t)
		reporter := uuid.New()
		tk := env.h.seedResolved(reporter)
		row := copyRowOn(env, tk, true)

		_, err := env.h.svc.AddCopyReplyByLink(context.Background(), row.ID, ticket.ReplyInput{
			TicketID:             tk.ID,
			Body:                 linkReply,
			Format:               ticket.TextFormatPlain,
			ReopenTargetStatusID: uuid.New(),
		})
		require.ErrorIs(t, err, ticket.ErrReopenWindowClosed)
	})
}

func TestAddCopyReplyByLink_UnknownRowIsNotFound(t *testing.T) {
	env := newCCEnv(t)
	_, err := env.h.svc.AddCopyReplyByLink(context.Background(), uuid.New(), ticket.ReplyInput{
		TicketID:             env.tk.ID,
		Body:                 linkReply,
		Format:               ticket.TextFormatPlain,
		ReopenWindowDays:     7,
		ReopenTargetStatusID: uuid.New(),
	})
	require.ErrorIs(t, err, ticket.ErrNotFound)
}

// The copy's row is the one the reply is judged by: a copy of another ticket is
// no copy of this one.
func TestAddCopyReplyByLink_RowOfAnotherTicketIsNotFound(t *testing.T) {
	env := newCCEnv(t)
	other := env.h.seedOpen()
	row := copyRowOn(env, other, true)

	_, err := env.h.svc.AddCopyReplyByLink(context.Background(), row.ID, ticket.ReplyInput{
		TicketID:             env.tk.ID,
		Body:                 linkReply,
		Format:               ticket.TextFormatPlain,
		ReopenWindowDays:     7,
		ReopenTargetStatusID: uuid.New(),
	})
	require.ErrorIs(t, err, ticket.ErrNotFound)
}
