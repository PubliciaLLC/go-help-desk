package notify

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/notification"
	"github.com/publiciallc/go-help-desk/backend/internal/ratelimit"
)

// A send-time budget is charged once per row for as long as the marker lasts.
// A marker shorter than the retries lets a late retry be charged again, or
// refused. Twice the span leaves room for downtime and a backlog.
func TestOnceMarkerOutlastsTheRetries(t *testing.T) {
	w := NewWorker(newFakeOutbox(), nil, quietLog())
	var span time.Duration
	for a := 1; a <= w.EmailAttempts; a++ {
		span += w.SendTimeout + w.ChannelOverrun + w.Backoff(a)
	}
	require.Greater(t, ratelimit.OnceMarkerWindow, 2*span)
}

// The link step needs to know when the row was queued.
func TestWorker_HandsTheSendItsRowsQueueTime(t *testing.T) {
	store := newFakeOutbox()
	got := &recorder{}
	w := newTestWorker(store, map[string]notification.Dispatcher{"email": got})
	require.NoError(t, NewOutboxDispatcher(store, []string{"email"}, nil).Dispatch(context.Background(), sampleEvent()))
	_, err := w.RunOnce(context.Background())
	require.NoError(t, err)
	require.False(t, got.got[0].QueuedAt.IsZero())
}
