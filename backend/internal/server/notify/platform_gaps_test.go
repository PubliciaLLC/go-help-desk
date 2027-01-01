package notify

// Behaviours of the webhook queue that nothing else would notice losing (#1040).

import (
	"context"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/notification"
)

// cleanupOutbox records when the worker polls and what it asks the clean-up to
// delete.
type cleanupOutbox struct {
	*fakeOutbox
	claims atomic.Int32
	cutoff atomic.Pointer[time.Time]
}

func (o *cleanupOutbox) Claim(context.Context, string, int, time.Duration) ([]notification.OutboxRow, error) {
	o.claims.Add(1)
	return nil, nil
}

func (o *cleanupOutbox) DeleteFailedBefore(_ context.Context, t time.Time) (int64, error) {
	o.cutoff.Store(&t)
	return 0, nil
}

func TestWorkerTimings_PollEveryFiveSecondsAndCleanUpHourly(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		o := &cleanupOutbox{fakeOutbox: newFakeOutbox()}
		w := NewWorker(o, map[string]notification.Dispatcher{"webhook": nil}, quietLog())
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() { defer close(done); w.Run(ctx) }()
		defer func() { cancel(); <-done }()

		synctest.Wait()
		require.EqualValues(t, 1, o.claims.Load(), "one look at start")
		time.Sleep(4999 * time.Millisecond)
		synctest.Wait()
		require.EqualValues(t, 1, o.claims.Load())
		time.Sleep(time.Millisecond)
		synctest.Wait()
		require.EqualValues(t, 2, o.claims.Load(), "and again after five seconds")

		time.Sleep(time.Hour - 5*time.Second - time.Millisecond)
		synctest.Wait()
		require.Nil(t, o.cutoff.Load(), "no clean-up before the hour")
		time.Sleep(time.Millisecond)
		synctest.Wait()
		require.NotNil(t, o.cutoff.Load(), "clean-up after an hour")
		require.Equal(t, time.Now().Add(-30*24*time.Hour), *o.cutoff.Load(), "failed rows are kept 30 days")
	})
}

func TestWebhookClient_GivesUpAfterTenSeconds(t *testing.T) {
	d := NewWebhookDispatcher(newQueueStore(), WebhookQueue{}, fixtureBaseURL, quietLog())
	require.Equal(t, 10*time.Second, d.client.Timeout)
}

// Switched off and paused at once: switching it on is what has to happen first.
func TestRedeliver_DisabledAndPausedIsAnsweredAsDisabled(t *testing.T) {
	rc := newReceiver(t, 200)
	hook := hookFor(rc.srv.URL)
	rig := newQueueRig(t, rc.srv.Client(), hook)
	require.NoError(t, rig.front.Dispatch(context.Background(), fixtureReplyEvent(false)))
	rig.drain(t)
	delivery := rig.hooks.last().DeliveryID

	rig.hooks.mu.Lock()
	h := rig.hooks.hooks[hook.ID]
	h.Enabled, h.Paused, h.SecretUnreadable = false, true, true
	rig.hooks.hooks[hook.ID] = h
	rig.hooks.mu.Unlock()

	err := rig.disp.Redeliver(context.Background(), hook.ID, delivery)
	require.ErrorIs(t, err, ErrWebhookDisabled)
	require.NotErrorIs(t, err, ErrWebhookPaused)
}

// Only a change sent as ticket.replied has the reply's text looked up again,
// even when the event names a public reply.
func TestRedeliver_OnlyARepliedChangeCarriesTheReplyText(t *testing.T) {
	for _, tc := range []struct {
		name  notification.EventType
		wants bool
	}{
		{notification.EventTicketReplied, true},
		{notification.EventTicketStatusChanged, false},
		{notification.EventTicketReopened, false},
		{notification.EventTicketResolved, false},
	} {
		t.Run(string(tc.name), func(t *testing.T) {
			ev := replyEvent()
			ev.Type = tc.name
			ev.Payload = map[string]any{"internal": false, "reply_id": contentReplyID.String()}
			r := newRebuildRig(t, "slack", ev)
			// Asked of rebuild itself: the kept copy of such a change drops
			// reply_id too, which would hide a rebuild that looked it up.
			r.setTicket(TicketFacts{Subject: "Printer", TrackingNumber: "GHD-000001", StatusName: "Open"})
			r.setReply("the words of the reply", false, false)
			got, err := r.disp.rebuild(context.Background(), ev, r.src.facts[ev.TicketID])
			require.NoError(t, err)
			if tc.wants {
				require.Equal(t, "the words of the reply", got.Payload["ReplyBody"])
			} else {
				require.NotContains(t, got.Payload, "ReplyBody")
			}
		})
	}
}

// Webhooks note, rule 63: a chat or ITSM row waiting to be sent names the copy
// recipients by id. No address is stored.
func TestFanOut_AChatRowKeepsCopyRecipientsAsIDs(t *testing.T) {
	for _, format := range []string{"slack", "teams", "discord", "jira"} {
		t.Run(format, func(t *testing.T) {
			hook := hookFor("https://hooks.example.test/x")
			hook.PayloadFormat = format
			rig := newQueueRig(t, nil, hook)
			ids := []uuid.UUID{uuid.New(), uuid.New(), uuid.New(), uuid.New()}
			ev := fixtureReplyEvent(false)
			ev.Recipient = "copy@example.test"
			ev.Payload["guest_email"] = "guest@example.test"
			ev.Payload["reporter_email"] = "reporter@example.test"
			ev.CCMail, ev.CCAdded, ev.CCStaff, ev.CCWriter = ids[:1], ids[1:2], ids[2:3], ids[3]

			require.NoError(t, rig.front.Dispatch(context.Background(), ev))
			_, err := rig.worker.RunOnce(context.Background()) // fan-out only
			require.NoError(t, err)

			live := liveRows(rig.store)
			require.Len(t, live, 1)
			row := string(rig.store.rows[live[0]].event)
			for i, key := range []string{"cc_mail", "cc_added", "cc_staff", "cc_writer"} {
				require.Contains(t, row, key)
				require.Contains(t, row, ids[i].String(), key)
			}
			require.NotContains(t, row, "@example.test")
		})
	}
}
