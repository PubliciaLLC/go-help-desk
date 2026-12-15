package main

import (
	"context"
	"log/slog"
)

// sweepIdempotencyKeys is the hourly housekeeping step that removes the
// Idempotency-Key rows past their 24 hours (ticket.IdempotencyKeyTTL). sweep
// reports how many it removed, and the count it returns with an error is what
// was removed before the failure. A failure is logged and ends this step only:
// the caller goes on to the next sweep, and the next hour carries on.
//
// A key is looked up without regard to its age, so a sweep that runs late only
// keeps a key longer; nothing depends on it running on time.
func sweepIdempotencyKeys(ctx context.Context, lg *slog.Logger, sweep func(context.Context) (int64, error)) {
	n, err := sweep(ctx)
	if err != nil {
		lg.WarnContext(ctx, "sweeping expired idempotency keys failed", "removed", n, "error", err)
		return
	}
	if n > 0 {
		lg.InfoContext(ctx, "swept expired idempotency keys", "count", n)
	}
}
