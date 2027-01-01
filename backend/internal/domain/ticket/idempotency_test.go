package ticket_test

import (
	"context"
	"crypto/sha256"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// The Idempotency-Key claim is the first write of a create's and a reply's
// transaction: it commits with the change or not at all, and a key that is
// already taken refuses the change before it spends a tracking number, a copy
// day unit or a lock.

func claimOf(account uuid.UUID, scope, key string) *ticket.IdempotencyClaim {
	return &ticket.IdempotencyClaim{
		UserID:     account,
		RequestKey: ticket.RequestKey{Scope: scope, Key: key, Hash: sha256.Sum256([]byte(scope + key))},
	}
}

func TestCreate_TheClaimCommitsWithTheTicket(t *testing.T) {
	env := newCCEnv(t)
	claim := claimOf(env.reporter, ticket.ScopeCreate, "k-1")

	tk, err := createWithCopies(t, env, false, ticket.CreateInput{Claim: claim})
	require.NoError(t, err)

	rec, found, err := env.h.store.GetIdempotencyKey(context.Background(), env.reporter, ticket.ScopeCreate, "k-1")
	require.NoError(t, err)
	require.True(t, found, "the claim was written")
	assert.Equal(t, tk.ID, rec.TicketID)
	assert.Nil(t, rec.ReplyID, "a create has no reply")
	assert.Equal(t, claim.Hash, rec.Hash)
}

func TestCreate_ATakenKeyRollsBackAndSpendsNoTrackingNumber(t *testing.T) {
	env := newCCEnv(t)
	first, err := createWithCopies(t, env, false, ticket.CreateInput{Claim: claimOf(env.reporter, ticket.ScopeCreate, "k-1")})
	require.NoError(t, err)

	tickets := len(env.h.store.tickets)
	creates := env.h.store.creates
	seq := env.h.store.seq
	events := len(env.h.dispatcher.events)
	audits := len(env.h.auditStore.entries)

	_, err = createWithCopies(t, env, false, ticket.CreateInput{Claim: claimOf(env.reporter, ticket.ScopeCreate, "k-1")})
	require.ErrorIs(t, err, ticket.ErrIdempotencyKeyTaken)

	assert.Len(t, env.h.store.tickets, tickets, "a taken key wrote a ticket")
	assert.Equal(t, creates, env.h.store.creates)
	assert.Equal(t, seq, env.h.store.seq, "a taken key took a tracking number")
	assert.Len(t, env.h.dispatcher.events, events, "a taken key announced an event")
	assert.Len(t, env.h.auditStore.entries, audits, "a taken key audited")
	rec, found, err := env.h.store.GetIdempotencyKey(context.Background(), env.reporter, ticket.ScopeCreate, "k-1")
	require.NoError(t, err)
	require.True(t, found)
	assert.Equal(t, first.ID, rec.TicketID, "the claim still points at the first ticket")
}

// The claim comes before the copies are planned, so a taken key spends none of
// the day or hour units a new copy would take.
func TestCreate_ATakenKeySpendsNoCopyDay(t *testing.T) {
	const addr = "taken-key@external.example"
	env := newCCEnv(t)
	_, err := createWithCopies(t, env, false, ticket.CreateInput{Claim: claimOf(env.reporter, ticket.ScopeCreate, "k-1")})
	require.NoError(t, err)

	_, err = createWithCopies(t, env, false, ticket.CreateInput{
		Claim: claimOf(env.reporter, ticket.ScopeCreate, "k-1"), CCs: []string{addr},
	})
	require.ErrorIs(t, err, ticket.ErrIdempotencyKeyTaken)
	assert.Zero(t, env.dailySpent(t, addr), "a taken key spent the address's day")
	assert.Zero(t, env.hourlySpent(t, env.reporter), "a taken key spent an hourly unit")
	assert.Zero(t, copyRowCount(env))
}

// Two doors, two key spaces, and two accounts, two key spaces.
func TestCreate_AKeyBelongsToTheAccountAndTheDoor(t *testing.T) {
	env := newCCEnv(t)
	other := uuid.New()
	for _, c := range []*ticket.IdempotencyClaim{
		claimOf(env.reporter, ticket.ScopeCreate, "k-1"),
		claimOf(other, ticket.ScopeCreate, "k-1"),
		claimOf(env.reporter, ticket.ScopeMCPCreate, "k-1"),
	} {
		_, err := createWithCopies(t, env, false, ticket.CreateInput{Claim: c})
		require.NoError(t, err, "%s %s", c.UserID, c.Scope)
	}
	assert.Len(t, env.h.store.idem, 3)
}

// Positive control: a create with no claim writes no key and behaves as it
// always did.
func TestCreate_WithoutAClaimIsUnchanged(t *testing.T) {
	env := newCCEnv(t)
	commits := env.h.atomic.commits
	_, err := createWithCopies(t, env, false, ticket.CreateInput{})
	require.NoError(t, err)
	assert.Empty(t, env.h.store.idem)
	assert.Equal(t, 1, env.h.atomic.commits-commits)
}

func TestAddReplyClaimed_TheClaimCommitsWithTheReply(t *testing.T) {
	h := newHarness(t)
	reporter := uuid.New()
	tk := h.seedOpenTicket(reporter)
	claim := claimOf(reporter, ticket.ScopeReply, "k-1")

	reply, err := h.svc.AddReply(context.Background(), ticket.ReplyInput{
		Claim:                claim,
		TicketID:             tk.ID,
		Body:                 "Still broken",
		Format:               ticket.TextFormatPlain,
		NotifyCustomer:       true,
		Actor:                ticket.Actor{UserID: &reporter, Role: user.RoleUser},
		ReopenWindowDays:     30,
		ReopenTargetStatusID: h.newStatus.ID,
	})
	require.NoError(t, err)

	rec, found, err := h.store.GetIdempotencyKey(context.Background(), reporter, ticket.ScopeReply, "k-1")
	require.NoError(t, err)
	require.True(t, found)
	assert.Equal(t, tk.ID, rec.TicketID)
	require.NotNil(t, rec.ReplyID)
	assert.Equal(t, reply.ID, *rec.ReplyID)
	assert.Len(t, h.store.replies[tk.ID], 1)
}

func TestAddReplyClaimed_ATakenKeyWritesNoReplyAndNoReopen(t *testing.T) {
	h := newHarness(t)
	reporter := uuid.New()
	tk := h.seedResolved(reporter)
	actor := ticket.Actor{UserID: &reporter, Role: user.RoleUser}
	taken, err := h.store.ClaimIdempotencyKey(context.Background(), *claimOf(reporter, ticket.ScopeReply, "k-1"), tk.ID, ptr(uuid.New()))
	require.NoError(t, err)
	require.True(t, taken)
	audits := len(h.auditStore.entries)
	events := len(h.dispatcher.events)

	_, err = h.svc.AddReply(context.Background(), ticket.ReplyInput{
		Claim:                claimOf(reporter, ticket.ScopeReply, "k-1"),
		TicketID:             tk.ID,
		Body:                 "It is broken again",
		Format:               ticket.TextFormatPlain,
		NotifyCustomer:       true,
		Actor:                actor,
		ReopenWindowDays:     30,
		ReopenTargetStatusID: h.newStatus.ID,
	})
	require.ErrorIs(t, err, ticket.ErrIdempotencyKeyTaken)

	assert.Empty(t, h.store.replies[tk.ID], "a taken key wrote a reply")
	stored, err := h.store.GetByID(context.Background(), tk.ID)
	require.NoError(t, err)
	assert.Equal(t, h.resolvedStatus.ID, stored.StatusID, "a taken key reopened the ticket")
	assert.Zero(t, h.store.historyCreates)
	assert.Len(t, h.auditStore.entries, audits)
	assert.Len(t, h.dispatcher.events, events)
}

// A change that fails after the claim takes the claim with it: the same key may
// be sent again and made.
func TestAddReplyClaimed_AFailureAfterTheClaimLeavesTheKeyFree(t *testing.T) {
	h := newHarness(t)
	reporter := uuid.New()
	tk := h.seedOpenTicket(reporter)
	actor := ticket.Actor{UserID: &reporter, Role: user.RoleUser}
	claim := claimOf(reporter, ticket.ScopeReply, "k-1")
	h.store.errCreateReply = errStoreDown

	_, err := h.svc.AddReply(context.Background(), ticket.ReplyInput{
		Claim:                claim,
		TicketID:             tk.ID,
		Body:                 "x",
		Format:               ticket.TextFormatPlain,
		NotifyCustomer:       true,
		Actor:                actor,
		ReopenWindowDays:     30,
		ReopenTargetStatusID: h.newStatus.ID,
	})
	require.ErrorIs(t, err, errStoreDown)
	_, found, err := h.store.GetIdempotencyKey(context.Background(), reporter, ticket.ScopeReply, "k-1")
	require.NoError(t, err)
	assert.False(t, found, "the claim of a change that rolled back survived it")

	h.store.errCreateReply = nil
	_, err = h.svc.AddReply(context.Background(), ticket.ReplyInput{
		Claim:                claim,
		TicketID:             tk.ID,
		Body:                 "x",
		Format:               ticket.TextFormatPlain,
		NotifyCustomer:       true,
		Actor:                actor,
		ReopenWindowDays:     30,
		ReopenTargetStatusID: h.newStatus.ID,
	})
	require.NoError(t, err)
}

// AddReply without a claim writes no key.
func TestAddReply_WithoutAClaimWritesNoKey(t *testing.T) {
	h := newHarness(t)
	reporter := uuid.New()
	tk := h.seedOpenTicket(reporter)
	_, err := h.svc.AddReply(context.Background(), ticket.ReplyInput{
		TicketID:             tk.ID,
		Body:                 "hi",
		Format:               ticket.TextFormatPlain,
		NotifyCustomer:       true,
		Actor:                ticket.Actor{UserID: &reporter, Role: user.RoleUser},
		ReopenWindowDays:     30,
		ReopenTargetStatusID: h.newStatus.ID,
	})
	require.NoError(t, err)
	assert.Empty(t, h.store.idem)
}

// A key is 1 to 128 visible ASCII characters, whatever surface read it.
func TestValidIdempotencyKey(t *testing.T) {
	cases := []struct {
		name string
		key  string
		want bool
	}{
		{"a uuid", uuid.NewString(), true},
		{"one character", "a", true},
		{"128 characters", strings.Repeat("k", 128), true},
		{"punctuation is visible ASCII", `!"#$%&'()*+,-./:;<=>?@[\]^_{|}~`, true},
		{"empty", "", false},
		{"129 characters", strings.Repeat("k", 129), false},
		{"a space", "two words", false},
		{"a tab", "a\tb", false},
		{"a control byte", "a\x01b", false},
		{"DEL", "a\x7fb", false},
		{"a non-ASCII letter", "café", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, ticket.ValidIdempotencyKey(tc.key))
		})
	}
}

// The hash covers the door, the ticket in the path and the request, and nothing
// else: the same request hashes the same, and any of the three changing
// changes it.
func TestNewRequestKey_HashCoversDoorTicketAndRequest(t *testing.T) {
	tk := uuid.New()
	req := map[string]any{"body": "hello", "internal": false}
	base, err := ticket.NewRequestKey(ticket.ScopeReply, "k", tk, req)
	require.NoError(t, err)

	same, err := ticket.NewRequestKey(ticket.ScopeReply, "other-key", tk, map[string]any{"internal": false, "body": "hello"})
	require.NoError(t, err)
	assert.Equal(t, base.Hash, same.Hash, "the key and the order of the members are not part of the request")

	for name, c := range map[string]struct {
		scope string
		tk    uuid.UUID
		req   any
	}{
		"another door":   {ticket.ScopeMCPReply, tk, req},
		"another ticket": {ticket.ScopeReply, uuid.New(), req},
		"another body":   {ticket.ScopeReply, tk, map[string]any{"body": "bye", "internal": false}},
	} {
		got, err := ticket.NewRequestKey(c.scope, "k", c.tk, c.req)
		require.NoError(t, err, name)
		assert.NotEqual(t, base.Hash, got.Hash, name)
	}
}

// The sweep deletes what is older than IdempotencyKeyTTL, so the cutoff it hands
// the store is a day in the past, not now and not tomorrow. A cutoff on the wrong
// side of now would empty the table every hour and the feature would stop
// working after the first sweep.
func TestSweepExpiredIdempotencyKeys_TheCutoffIsTheTTLAgo(t *testing.T) {
	h := newHarness(t)
	require.Equal(t, 24*time.Hour, ticket.IdempotencyKeyTTL, "a key is kept 24 hours (owner ruling)")

	before := time.Now()
	_, err := h.svc.SweepExpiredIdempotencyKeys(context.Background())
	after := time.Now()
	require.NoError(t, err)

	require.Len(t, h.store.sweepCutoffs, 1)
	cutoff := h.store.sweepCutoffs[0]
	assert.False(t, cutoff.Before(before.Add(-ticket.IdempotencyKeyTTL)), "cutoff %s is more than 24 hours ago", cutoff)
	assert.False(t, cutoff.After(after.Add(-ticket.IdempotencyKeyTTL)), "cutoff %s is less than 24 hours ago", cutoff)
}
