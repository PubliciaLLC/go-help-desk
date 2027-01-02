package notification

import (
	"context"
	"time"

	"github.com/google/uuid"
)

// OutboxRow is one queued delivery: one event on one channel.
type OutboxRow struct {
	ID       uuid.UUID
	Channel  string
	Event    []byte // the serialised event; never holds a guest's raw token
	Attempts int    // including the claim that returned this row
	QueuedAt time.Time
}

// Outbox is the durable queue notifications are delivered from (#164).
// Requests enqueue and return; a worker claims, sends and settles each row.
type Outbox interface {
	Enqueue(ctx context.Context, id uuid.UUID, channel string, event []byte) error
	// Claim leases up to limit due rows of one channel to the caller for lease.
	// A row whose lease runs out without being settled is due again.
	Claim(ctx context.Context, channel string, limit int, lease time.Duration) ([]OutboxRow, error)
	// Delete settles a delivered row.
	Delete(ctx context.Context, id uuid.UUID) error
	// Retry releases a row to be tried again at the given time.
	Retry(ctx context.Context, id uuid.UUID, at time.Time, lastErr string) error
	// Fail gives up on a row; it is kept for inspection until cleaned up.
	Fail(ctx context.Context, id uuid.UUID, lastErr string) error
	DeleteFailedBefore(ctx context.Context, cutoff time.Time) (int64, error)
}

// EmailHealth is what the outbox says about email delivery right now.
type EmailHealth struct {
	// Failing counts email rows that are retrying after an error or gave up
	// within the last day. Zero when mail is flowing.
	Failing int
	// LastError is the newest of their error texts, address-redacted by the
	// worker before it was stored. Empty when Failing is zero.
	LastError string
}

// HealthReader reports email delivery health for the admin warning (#456), and
// acts on the mail that was given up on. Separate from Outbox so the worker's
// contract does not grow.
type HealthReader interface {
	EmailHealth(ctx context.Context) (EmailHealth, error)
	// CountFailedEmail counts the ticket and welcome mail the worker gave up on.
	CountFailedEmail(ctx context.Context) (int64, error)
	// RequeueFailedEmail queues that mail again, its attempts starting over,
	// and reports how many rows it was.
	RequeueFailedEmail(ctx context.Context) (int64, error)
}

// NewRow is a row to be queued.
type NewRow struct {
	ID      uuid.UUID
	Channel string
	Event   []byte
}

// Splitter is implemented by an outbox that can queue the rows a change's row is
// split into AND settle that row in one transaction (#506). All or nothing: a
// failure part way leaves no child queued and the change's row in place to be
// tried again. Queued one at a time, a child inserted before the failure could be
// sent and deleted before the retry, which would queue it a second time.
type Splitter interface {
	Split(ctx context.Context, parent uuid.UUID, rows []NewRow) error
}
