package notify

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/outboxstore"
	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

// A fan-out that committed is not run again: the fan-out row is gone, so a
// repeat (a lease expiry after the settle) queues nothing. The children are
// deleted here as if sent and settled, so only the parent's deletion keeps
// them from being queued a second time.
func TestFanOut_ARerunOfATakenParentQueuesNothing(t *testing.T) {
	db, closeDB := testutil.NewDB(t)
	defer closeDB()
	ctx := context.Background()
	ob := outboxstore.NewWithDB(db.SQL)

	parent := uuid.New()
	var rows []uuid.UUID // every row this test queues, removed before the DB closes
	defer func() {
		for _, id := range append(rows, parent) {
			_ = ob.Delete(ctx, id)
		}
	}()
	body, err := encodeEvent(fixtureReplyEvent(false))
	require.NoError(t, err)
	require.NoError(t, ob.Enqueue(ctx, parent, "webhook", body))

	hs := newQueueStore(hookFor("http://127.0.0.1:1/a"), hookFor("http://127.0.0.1:1/b"))
	disp := NewWebhookDispatcher(hs, fixtureBaseURL, quietLog()).
		WithQueue(WebhookQueue{Outbox: ob, Hooks: hs, History: hs})
	rctx := context.WithValue(ctx, rowKey{}, parent)
	ev := fixtureReplyEvent(false)

	require.NoError(t, disp.Dispatch(rctx, ev))
	var children []uuid.UUID
	for _, h := range hs.hooks {
		children = append(children, uuid.NewSHA1(parent, h.ID[:]))
	}
	rows = append(rows, children...)
	for _, id := range children {
		require.NoError(t, ob.Delete(ctx, id), "as if sent and settled")
	}

	require.NoError(t, disp.Dispatch(rctx, ev), "a lease expiry runs the fan-out again")
	for _, id := range append(children, parent) {
		var n int
		require.NoError(t, db.SQL.QueryRowContext(ctx,
			"SELECT count(*) FROM notification_outbox WHERE id = $1", id).Scan(&n))
		require.Zero(t, n, "row %s was queued again", id)
	}
}
