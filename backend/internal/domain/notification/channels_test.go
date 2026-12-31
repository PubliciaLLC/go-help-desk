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
