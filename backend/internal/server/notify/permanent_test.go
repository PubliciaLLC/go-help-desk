package notify

import (
	"context"
	"errors"
	"testing"
	"text/template"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/notification"
)

// brokenTemplates has no template by any name, so every render fails the way a
// template that references a missing field would.
func brokenDispatcher() *EmailDispatcher {
	return &EmailDispatcher{
		cfg:       testBase(),
		src:       fixedSource(onEffective()),
		templates: template.New("empty"),
	}
}

// A template that cannot render never will. Dispatch used to return nil, so
// the worker deleted the row and the notification vanished with no trace.
func TestDispatch_TemplateFailureIsAPermanentError(t *testing.T) {
	err := brokenDispatcher().Dispatch(context.Background(), notification.Event{
		Type: notification.EventTicketCreated, TicketID: uuid.New(), Recipient: "to@example.com",
	})
	require.Error(t, err, "a broken template must not look like a delivered mail")
	require.ErrorIs(t, err, ErrPermanent)
}

// With email off Dispatch has nothing to deliver. The broken dispatcher tells
// the two states apart: with email on, each of these events fails permanently.
func TestDispatch_EmailOffSendsNothing(t *testing.T) {
	off := []struct {
		name  string
		state admin.EffectiveEmail
	}{
		{"not set up", admin.EffectiveSMTP(admin.SMTPEnv{}, admin.StoredSMTP{})},
		{"no from", admin.EffectiveSMTP(admin.SMTPEnv{Host: "mail.example.com"}, admin.StoredSMTP{})},
		{"switch off", offEffective()},
	}
	events := []notification.EventType{
		notification.EventTicketCreated,
		notification.EventTicketReplied,
		notification.EventTicketStatusChanged,
		notification.EventStaffAssigned,
	}
	for _, o := range off {
		for _, et := range events {
			t.Run(o.name+"/"+string(et), func(t *testing.T) {
				d := brokenDispatcher()
				d.src = fixedSource(o.state)
				err := d.Dispatch(context.Background(), notification.Event{
					Type: et, TicketID: uuid.New(), Recipient: "to@example.com",
				})
				require.NoError(t, err, "with email off there is nothing to deliver and nothing to retry")
			})
		}
	}
}

// The row is settled as delivered, not failed and not rescheduled.
func TestWorker_EmailOffSettlesTheRow(t *testing.T) {
	ctx := context.Background()
	store := newFakeOutbox()
	d := brokenDispatcher()
	d.src = fixedSource(offEffective())
	require.NoError(t, NewOutboxDispatcher(store, []string{"email"}, nil).Dispatch(ctx, notification.Event{
		Type: notification.EventTicketCreated, TicketID: uuid.New(), Recipient: "to@example.com",
	}))
	w := newTestWorker(store, map[string]notification.Dispatcher{"email": d})

	n, err := w.RunOnce(ctx)
	require.NoError(t, err)
	require.Equal(t, 1, n)
	require.Empty(t, store.channelsQueued(), "the row was not settled")
	store.mu.Lock()
	defer store.mu.Unlock()
	require.Empty(t, store.failed, "email off must not fail the row")
	require.Empty(t, store.retries, "email off must not reschedule the row")
}

func TestSendVerificationEmail_TemplateFailureIsAPermanentError(t *testing.T) {
	err := brokenDispatcher().SendVerificationEmail(context.Background(), "to@example.com", "tok", "https://help.example.com")
	require.ErrorIs(t, err, ErrPermanent)
}

// Not every error is permanent: a refused connection is retried.
func TestDispatch_OrdinaryErrorsAreNotPermanent(t *testing.T) {
	require.False(t, errors.Is(errors.New("smtp: connection refused"), ErrPermanent))
}

// The worker fails a permanent error on the first attempt: no backoff, no
// seven more tries at a template that cannot change. The reason is kept for
// the admin warning.
func TestWorker_PermanentErrorFailsAtOnce(t *testing.T) {
	store := newFakeOutbox()
	email := &recorder{fail: brokenDispatcherErr()}
	require.NoError(t, NewOutboxDispatcher(store, []string{"email"}, nil).Dispatch(context.Background(), sampleEvent()))
	w := newTestWorker(store, map[string]notification.Dispatcher{"email": email})

	_, err := w.RunOnce(context.Background())
	require.NoError(t, err)

	require.Equal(t, 1, email.count())
	require.Len(t, store.failed, 1, "a permanent error was not failed on the first attempt")
	require.Empty(t, store.retries, "a permanent error was rescheduled")
	for _, reason := range store.failed {
		require.Contains(t, reason, "rendering ticket_created.tmpl")
	}

	store.makeDue()
	_, err = w.RunOnce(context.Background())
	require.NoError(t, err)
	require.Equal(t, 1, email.count(), "a failed row was sent again")
}

// A permanent error wrapped by a dispatcher in front of the email channel (the
// guest-link step) is still permanent.
func TestWorker_PermanentErrorThroughGuestLinkWrapperFailsAtOnce(t *testing.T) {
	store := newFakeOutbox()
	inner := &recorder{fail: brokenDispatcherErr()}
	wrapped := NewGuestLinkDispatcher(inner, nil)
	require.NoError(t, NewOutboxDispatcher(store, []string{"email"}, nil).Dispatch(context.Background(), sampleEvent()))
	w := newTestWorker(store, map[string]notification.Dispatcher{"email": wrapped})

	_, err := w.RunOnce(context.Background())
	require.NoError(t, err)
	require.Len(t, store.failed, 1)
	require.Empty(t, store.retries)
}

// Pin: every other error keeps its retry behaviour (TestWorker_RetriesWithBackoffThenFails
// covers the full run; this one only pins that the first failure is a retry).
func TestWorker_OrdinaryErrorStillRetries(t *testing.T) {
	store := newFakeOutbox()
	email := &recorder{fail: errors.New("smtp: connection refused")}
	require.NoError(t, NewOutboxDispatcher(store, []string{"email"}, nil).Dispatch(context.Background(), sampleEvent()))
	w := newTestWorker(store, map[string]notification.Dispatcher{"email": email})

	_, err := w.RunOnce(context.Background())
	require.NoError(t, err)
	require.Len(t, store.retries, 1)
	require.Empty(t, store.failed)
}

func brokenDispatcherErr() error {
	return brokenDispatcher().Dispatch(context.Background(), notification.Event{
		Type: notification.EventTicketCreated, TicketID: uuid.New(), Recipient: "to@example.com",
	})
}
