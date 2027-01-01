package notification_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/notification"
)

// #1054: only a new ticket queues the SLA record retry, and it waits a minute.
func TestCarries_SLAOnlyForANewTicket(t *testing.T) {
	for ev, want := range map[notification.EventType]bool{
		notification.EventTicketCreated:          true,
		notification.EventTicketReplied:          false,
		notification.EventTicketStatusChanged:    false,
		notification.EventRegistrationVerify:     false,
		notification.EventPasswordResetRequested: false,
	} {
		require.Equal(t, want, notification.Carries(notification.ChannelSLA, notification.Event{Type: ev}), ev)
	}
	require.True(t, notification.Carries(notification.ChannelSLA, notification.Event{
		Type:  notification.EventTicketAssigned,
		Kinds: []notification.EventType{notification.EventTicketCreated, notification.EventTicketAssigned},
	}), "a routed new ticket is still a new ticket")

	require.Equal(t, time.Minute, notification.QueueDelay(notification.ChannelSLA))
	for _, ch := range []string{"email", "webhook", "verification"} {
		require.Zero(t, notification.QueueDelay(ch), ch)
	}
}

// #876: the account-created mail travels on "verification" with the other
// account mail, and on nothing else. It is never a webhook event.
func TestCarries_AccountCreatedOnlyOnVerification(t *testing.T) {
	ev := notification.Event{Type: notification.EventAccountCreated, Payload: map[string]any{"user_id": "x", "sso": true}}
	for ch, want := range map[string]bool{"verification": true, "email": false, "webhook": false, notification.ChannelSLA: false} {
		require.Equal(t, want, notification.Carries(ch, ev), ch)
	}
	require.False(t, notification.IsWebhookEvent(string(notification.EventAccountCreated)))
}
