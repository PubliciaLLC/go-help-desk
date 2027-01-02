package database_test

import (
	"context"
	"crypto/sha256"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
)

// The Idempotency-Key claim is in the change's own transaction, on real
// Postgres: a change that fails after the claim takes the claim with it, and a
// claim that is already there refuses the change before anything else is written.

// Create fails after its real write, as the other steps of failingStepStore do.
func (s failingStepStore) Create(ctx context.Context, t ticket.Ticket) error {
	return s.fail("Create", s.Store.Create(ctx, t))
}

func (f *changePriorityFx) claim(scope, key string) *ticket.IdempotencyClaim {
	return &ticket.IdempotencyClaim{
		UserID:     *f.tk.ReporterUserID,
		RequestKey: ticket.RequestKey{Scope: scope, Key: key, Hash: sha256.Sum256([]byte(scope + key))},
	}
}

func (f *changePriorityFx) createInput() ticket.CreateInput {
	return ticket.CreateInput{
		Subject: "Idempotent", Description: "x", DescriptionFormat: ticket.TextFormatPlain,
		SourceChannel: ticket.ChannelWeb, CategoryID: f.tk.CategoryID, Priority: ticket.PriorityMedium,
		ReporterUserID: f.tk.ReporterUserID,
	}
}

func (f *changePriorityFx) keyRows(t *testing.T) int {
	t.Helper()
	var n int
	require.NoError(t, f.db.SQL.QueryRowContext(f.ctx, `SELECT count(*) FROM idempotency_keys`).Scan(&n))
	return n
}

func (f *changePriorityFx) ticketRows(t *testing.T) int {
	t.Helper()
	var n int
	require.NoError(t, f.db.SQL.QueryRowContext(f.ctx, `SELECT count(*) FROM tickets`).Scan(&n))
	return n
}

func (f *changePriorityFx) seqValue(t *testing.T) int64 {
	t.Helper()
	var n int64
	require.NoError(t, f.db.SQL.QueryRowContext(f.ctx, `SELECT last_value FROM ticket_seq`).Scan(&n))
	return n
}

func TestCreate_TheClaimCommitsWithTheTicketOnRealRows(t *testing.T) {
	f := newChangePriorityFx(t)
	svc := f.service(t, nil)
	in := f.createInput()
	in.Claim = f.claim(ticket.ScopeCreate, "k-1")

	created, err := svc.Create(f.ctx, in)
	require.NoError(t, err)

	rec, found, err := f.ts.GetIdempotencyKey(f.ctx, in.Claim.UserID, ticket.ScopeCreate, "k-1")
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, created.ID, rec.TicketID)
	require.Nil(t, rec.ReplyID)
	require.Equal(t, in.Claim.Hash, rec.Hash)
}

// The claim is the first write: a taken key leaves no ticket, no audit entry and
// no tracking number behind.
func TestCreate_ATakenKeyWritesNothingOnRealRows(t *testing.T) {
	f := newChangePriorityFx(t)
	svc := f.service(t, nil)
	in := f.createInput()
	in.Claim = f.claim(ticket.ScopeCreate, "k-1")
	first, err := svc.Create(f.ctx, in)
	require.NoError(t, err)

	tickets, seq, keys := f.ticketRows(t), f.seqValue(t), f.keyRows(t)
	entries, err := f.au.ListByEntity(f.ctx, "ticket", first.ID, 100, 0)
	require.NoError(t, err)

	_, err = svc.Create(f.ctx, in)
	require.ErrorIs(t, err, ticket.ErrIdempotencyKeyTaken)

	require.Equal(t, tickets, f.ticketRows(t))
	require.Equal(t, seq, f.seqValue(t), "a taken key took a tracking number")
	require.Equal(t, keys, f.keyRows(t))
	after, err := f.au.ListByEntity(f.ctx, "ticket", first.ID, 100, 0)
	require.NoError(t, err)
	require.Len(t, after, len(entries))
}

// Each store call after the claim is failed in turn: the claim goes with the
// ticket, so the same key may be sent again.
func TestCreate_AFailureAfterTheClaimTakesTheClaimWithIt(t *testing.T) {
	errStep := errors.New("injected failure")
	for _, step := range []string{"Create", "audit"} {
		t.Run(step, func(t *testing.T) {
			f := newChangePriorityFx(t)
			in := f.createInput()
			in.Claim = f.claim(ticket.ScopeCreate, "k-1")
			tickets := f.ticketRows(t)

			_, err := f.service(t, failingStepAtomic{db: f.db.SQL, step: step, err: errStep}).Create(f.ctx, in)
			require.ErrorIs(t, err, errStep)
			require.Zero(t, f.keyRows(t), "the claim of a change that rolled back survived it")
			require.Equal(t, tickets, f.ticketRows(t))

			_, err = f.service(t, nil).Create(f.ctx, in)
			require.NoError(t, err, "the key is free again")
			require.Equal(t, 1, f.keyRows(t))
		})
	}
}

func TestAddReplyClaimed_TheClaimCommitsWithTheReplyOnRealRows(t *testing.T) {
	f := newChangePriorityFx(t)
	svc := f.service(t, nil)
	claim := f.claim(ticket.ScopeReply, "k-1")

	reply, err := svc.AddReply(f.ctx, ticket.ReplyInput{
		Claim:                claim,
		TicketID:             f.tk.ID,
		Body:                 "hello",
		Format:               ticket.TextFormatPlain,
		Actor:                f.staff,
		ReopenWindowDays:     7,
		ReopenTargetStatusID: f.newStatusID(t),
	})
	require.NoError(t, err)

	rec, found, err := f.ts.GetIdempotencyKey(f.ctx, claim.UserID, ticket.ScopeReply, "k-1")
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, f.tk.ID, rec.TicketID)
	require.NotNil(t, rec.ReplyID)
	require.Equal(t, reply.ID, *rec.ReplyID)

	// And the reply reads back by id, as a replay needs it.
	got, err := f.ts.GetReplyByID(f.ctx, reply.ID)
	require.NoError(t, err)
	require.Equal(t, "hello", got.Body)
	require.Equal(t, f.tk.ID, got.TicketID)
	require.Equal(t, "Staff", got.AuthorName, "the author's name comes back with it, as the list's does")

	_, err = f.ts.GetReplyByID(f.ctx, uuid.New())
	require.Error(t, err, "a reply that is not there")
}

func TestAddReplyClaimed_ATakenKeyWritesNothingOnRealRows(t *testing.T) {
	f := newChangePriorityFx(t)
	svc := f.service(t, nil)
	claim := f.claim(ticket.ScopeReply, "k-1")
	_, err := svc.AddReply(f.ctx, ticket.ReplyInput{
		Claim:                claim,
		TicketID:             f.tk.ID,
		Body:                 "hello",
		Format:               ticket.TextFormatPlain,
		Actor:                f.staff,
		ReopenWindowDays:     7,
		ReopenTargetStatusID: f.newStatusID(t),
	})
	require.NoError(t, err)
	actions := f.actions(t)

	_, err = svc.AddReply(f.ctx, ticket.ReplyInput{
		Claim:                claim,
		TicketID:             f.tk.ID,
		Body:                 "hello again",
		Format:               ticket.TextFormatPlain,
		Actor:                f.staff,
		ReopenWindowDays:     7,
		ReopenTargetStatusID: f.newStatusID(t),
	})
	require.ErrorIs(t, err, ticket.ErrIdempotencyKeyTaken)

	replies, err := f.ts.ListReplies(f.ctx, f.tk.ID)
	require.NoError(t, err)
	require.Len(t, replies, 1)
	require.Equal(t, actions, f.actions(t))
}

// The reply twin of the create test above: the claim is in the reply's own
// transaction, so a reply that fails after it takes the claim with it and the
// same key may be sent again. A claim written outside the transaction would
// survive the failure and the retry would be answered with a reply that was
// never made.
func TestAddReplyClaimed_AFailureAfterTheClaimTakesTheClaimWithIt(t *testing.T) {
	errStep := errors.New("injected failure")
	f := newChangePriorityFx(t)
	claim := f.claim(ticket.ScopeReply, "k-1")

	_, err := f.service(t, failingStepAtomic{db: f.db.SQL, step: "audit", err: errStep}).
		AddReply(f.ctx, ticket.ReplyInput{
			Claim:                claim,
			TicketID:             f.tk.ID,
			Body:                 "hello",
			Format:               ticket.TextFormatPlain,
			Actor:                f.staff,
			ReopenWindowDays:     7,
			ReopenTargetStatusID: f.newStatusID(t),
		})
	require.ErrorIs(t, err, errStep)
	require.Zero(t, f.keyRows(t), "the claim of a reply that rolled back survived it")
	replies, err := f.ts.ListReplies(f.ctx, f.tk.ID)
	require.NoError(t, err)
	require.Empty(t, replies, "the reply survived its own rollback")

	_, err = f.service(t, nil).
		AddReply(f.ctx, ticket.ReplyInput{
			Claim:                claim,
			TicketID:             f.tk.ID,
			Body:                 "hello",
			Format:               ticket.TextFormatPlain,
			Actor:                f.staff,
			ReopenWindowDays:     7,
			ReopenTargetStatusID: f.newStatusID(t),
		})
	require.NoError(t, err, "the key is free again")
	require.Equal(t, 1, f.keyRows(t))
}

// Positive control: with no claim nothing is written to the table.
func TestCreateAndReply_WithoutAClaimWriteNoKey(t *testing.T) {
	f := newChangePriorityFx(t)
	svc := f.service(t, nil)
	_, err := svc.Create(f.ctx, f.createInput())
	require.NoError(t, err)
	_, err = svc.AddReply(f.ctx, ticket.ReplyInput{
		TicketID:             f.tk.ID,
		Body:                 "hello",
		Format:               ticket.TextFormatPlain,
		Actor:                f.staff,
		ReopenWindowDays:     7,
		ReopenTargetStatusID: f.newStatusID(t),
	})
	require.NoError(t, err)
	require.Zero(t, f.keyRows(t))
}
