package ticket_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// cancelAwareStore behaves as the Postgres limiter store does on a cancelled
// context: a refund runs a query on the request's context, and the query fails
// with the context's error.
type cancelAwareStore struct{ *memLimitStore }

func (c cancelAwareStore) Refund(ctx context.Context, key string, w time.Time) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return c.memLimitStore.Refund(ctx, key, w)
}

// A client that hangs up after the day unit is taken and before the add commits
// must not keep the address's day: the refund runs on a context that is already
// cancelled, and it has to run anyway.
func TestAddCCs_CancelledAddGivesTheAddressDayBack(t *testing.T) {
	env := newCCEnv(t)
	env.wire(cancelAwareStore{env.mem})
	env.h.auditStore.failOnCall = env.h.auditStore.calls + 1
	const addr = "cancelled@external.example"

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	id := env.reporter
	_, err := env.h.svc.AddCCs(ctx, env.tk.ID, []string{addr}, false, ticket.Actor{UserID: &id, Role: user.RoleUser})
	require.Error(t, err)
	assert.Empty(t, env.rows(t), "the add did not commit")
	assert.Zero(t, env.dailySpent(t, addr), "a cancelled add used up the address's day")
}

// The same for a create: the copy's day unit is taken while the copies are
// planned, the tracking number fails, and the refund runs on the cancelled request.
func TestCreate_CancelledCreateGivesTheAddressDayBack(t *testing.T) {
	env := newCCEnv(t)
	env.wire(cancelAwareStore{env.mem})
	env.h.store.errNextSeq = errors.New("sequence is down")
	const addr = "cancelled-create@external.example"

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	rid := env.reporter
	_, err := env.h.svc.Create(ctx, ticket.CreateInput{
		DescriptionFormat: ticket.TextFormatPlain, SourceChannel: ticket.ChannelWeb,
		Subject: "Printer broken", Description: "d", CategoryID: uuid.New(), ReporterUserID: &rid,
		Requester: true, CCs: []string{addr},
	})
	require.Error(t, err)
	assert.Equal(t, 1, env.hourlySpent(t, env.reporter), "the create never reached its copies, so the probe proves nothing")
	assert.Zero(t, env.dailySpent(t, addr), "a cancelled create used up the address's day")
}
