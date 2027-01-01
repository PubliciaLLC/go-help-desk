package notify

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/notification"
)

// The off gate drops a row, settled unsent, on both channels while mail is not
// on. Nothing under it runs: no guest link is minted and no copy budget spent.
func TestEmailOffGate_DropsWhileOffBeforeMinting(t *testing.T) {
	ctx := context.Background()
	for name, e := range map[string]admin.EffectiveEmail{
		"switch off": offEffective(),
		"not set up": {Source: admin.SourceNone},
	} {
		t.Run(name, func(t *testing.T) {
			next := &recorder{}
			var guest, cc int
			ch := NewEmailOffGate(NewEmailChannel(next, nil, nil,
				func(_ context.Context, ev notification.Event) (notification.Event, bool, error) {
					guest++
					return ev, true, nil
				},
				func(_ context.Context, ev notification.Event) (notification.Event, bool, error) {
					cc++
					return ev, true, nil
				}), fixedSource(e))
			require.NoError(t, ch.Dispatch(ctx, sampleEvent()))
			copyRow := sampleEvent()
			copyRow.CCMail = []uuid.UUID{uuid.New()}
			require.NoError(t, ch.Dispatch(ctx, copyRow))
			require.Zero(t, guest, "a guest link was minted for mail that is dropped")
			require.Zero(t, cc, "a copy budget was spent on mail that is dropped")
			require.Zero(t, next.count())
		})
	}
}

// Verification mail is gated before its token is made.
func TestEmailOffGate_DropsVerificationBeforeSending(t *testing.T) {
	ev := notification.Event{Type: notification.EventRegistrationVerify,
		Payload: map[string]any{"pending_id": uuid.NewString()}}
	var sent int
	send := func(context.Context, uuid.UUID) error { sent++; return nil }

	require.NoError(t, NewEmailOffGate(NewVerificationDispatcher(send), fixedSource(offEffective())).Dispatch(context.Background(), ev))
	require.Zero(t, sent, "the verification step ran with email off")

	on := admin.EffectiveSMTP(admin.SMTPEnv{Host: "mail.example.com", From: "h@example.com"}, admin.StoredSMTP{})
	require.NoError(t, NewEmailOffGate(NewVerificationDispatcher(send), fixedSource(on)).Dispatch(context.Background(), ev))
	require.Equal(t, 1, sent, "with email on the step runs once")
}

// A failed read is returned, so the worker retries it. It is not dropped.
func TestEmailOffGate_ReadErrorIsReturnedNotDropped(t *testing.T) {
	boom := errors.New("database unavailable")
	next := &recorder{}
	src := EmailConfig(func(context.Context) (admin.EffectiveEmail, error) { return admin.EffectiveEmail{}, boom })
	err := NewEmailOffGate(next, src).Dispatch(context.Background(), sampleEvent())
	require.ErrorIs(t, err, boom)
	require.NotErrorIs(t, err, ErrPermanent)
	require.Zero(t, next.count())
}

// With email on the gate passes the row through untouched.
func TestEmailOffGate_PassesWhenOn(t *testing.T) {
	on := admin.EffectiveSMTP(admin.SMTPEnv{Host: "mail.example.com", From: "h@example.com"}, admin.StoredSMTP{})
	next := &recorder{}
	require.NoError(t, NewEmailOffGate(next, fixedSource(on)).Dispatch(context.Background(), sampleEvent()))
	require.Equal(t, 1, next.count())
}
