package notification

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// ticket.cc_added is internal: a name the change carries for the copy mail,
// never a webhook event and never in the order a hook is told kinds in (#696).
// ticket.requester_changed is internal too: the new requester's mail, never a
// webhook event (#1124).
func TestEventTicketRequesterChanged_IsInternal(t *testing.T) {
	require.False(t, slices.Contains(KindOrder, EventTicketRequesterChanged), "not in KindOrder")
	require.False(t, slices.Contains(WebhookEvents, EventTicketRequesterChanged), "not in WebhookEvents")
	require.False(t, IsWebhookEvent(string(EventTicketRequesterChanged)), "a hook cannot name it")
}

func TestEventTicketCCAdded_IsInternal(t *testing.T) {
	require.False(t, slices.Contains(KindOrder, EventTicketCCAdded), "not in KindOrder")
	require.False(t, slices.Contains(WebhookEvents, EventTicketCCAdded), "not in WebhookEvents")
	require.False(t, IsWebhookEvent(string(EventTicketCCAdded)), "a hook cannot name it")
}

// The copy rows reach the email channel with no requester address: the address
// is read at send time. A change that only adds copies is still carried by email
// and never by a webhook.
func TestCarries_CCRowsReachTheEmailChannel(t *testing.T) {
	id := uuid.New()
	cases := []struct {
		name    string
		channel string
		ev      Event
		want    bool
	}{
		{"copy mail, no address", "email", Event{Type: EventTicketReplied, CCMail: []uuid.UUID{id}}, true},
		{"copy added, no address", "email", Event{Type: EventTicketCCAdded, CCAdded: []uuid.UUID{id}}, true},
		{"requester notice", "email", Event{Type: EventTicketCCAdded, CCNotifyRequester: true}, true},
		{"copies never go to a webhook", "webhook",
			Event{Type: EventTicketCCAdded, Kinds: []EventType{EventTicketCCAdded}, CCAdded: []uuid.UUID{id}}, false},
		{"nothing to send", "email", Event{Type: EventTicketCCAdded}, false},
		{"requester changed, the new requester", "email",
			Event{Type: EventTicketRequesterChanged, Kinds: []EventType{EventTicketRequesterChanged}, Recipient: "new.test"}, true},
		{"requester changed is never a webhook", "webhook",
			Event{Type: EventTicketRequesterChanged, Kinds: []EventType{EventTicketRequesterChanged}}, false},
		{"requester changed, nobody to mail", "email",
			Event{Type: EventTicketRequesterChanged, Kinds: []EventType{EventTicketRequesterChanged}}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, Carries(tc.channel, tc.ev))
		})
	}
}

// Raising two pieces of one change merges their copy fields like the rest: the
// copy ids are a set in the order raised, the flags are true if any piece set
// them, and the writer is the last one named.
func TestChanges_MergesCCFields(t *testing.T) {
	ticket, a, b, c, writer := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	var ch Changes
	ch.Raise(Event{Type: EventTicketReplied, TicketID: ticket, CCMail: []uuid.UUID{a}, CCWriter: writer})
	ch.Raise(Event{Type: EventTicketCCAdded, TicketID: ticket,
		CCMail: []uuid.UUID{a, b}, CCAdded: []uuid.UUID{c}, CCNotifyRequester: true})

	evs := ch.Events()
	require.Len(t, evs, 1, "one event for the ticket")
	require.Equal(t, []uuid.UUID{a, b}, evs[0].CCMail)
	require.Equal(t, []uuid.UUID{c}, evs[0].CCAdded)
	require.True(t, evs[0].CCNotifyRequester)
	require.Equal(t, writer, evs[0].CCWriter)
}

// The copy fields survive the outbox, and a row without them has no keys for
// them (the JSON an older row or a plain change has is unchanged).
func TestEventCodec_RoundTripsCCFields(t *testing.T) {
	mail, added, writer := uuid.New(), uuid.New(), uuid.New()
	b, err := EncodeEvent(Event{Type: EventTicketReplied, TicketID: uuid.New(),
		CCMail: []uuid.UUID{mail}, CCAdded: []uuid.UUID{added}, CCNotifyRequester: true, CCWriter: writer})
	require.NoError(t, err)
	got, err := DecodeEvent(b)
	require.NoError(t, err)
	require.Equal(t, []uuid.UUID{mail}, got.CCMail)
	require.Equal(t, []uuid.UUID{added}, got.CCAdded)
	require.True(t, got.CCNotifyRequester)
	require.Equal(t, writer, got.CCWriter)

	b, err = EncodeEvent(Event{Type: EventTicketReplied, TicketID: uuid.New()})
	require.NoError(t, err)
	require.NotContains(t, string(b), "cc_")
}

// The copy fields are never part of the webhook body.
func TestEvent_CCFieldsAreNotJSON(t *testing.T) {
	ev := Event{Type: EventTicketReplied, CCMail: []uuid.UUID{uuid.New()}, CCNotifyRequester: true, CCWriter: uuid.New()}
	b, err := json.Marshal(ev)
	require.NoError(t, err)
	for _, key := range []string{"CCMail", "CCAdded", "CCNotifyRequester", "CCWriter"} {
		require.NotContains(t, string(b), key)
	}
}

// The outbox keeps the guest-requester flag, so the send step knows which page
// the requester's notice names, and the flag is not in the webhook body.
func TestEvent_CCRequesterGuestSurvivesTheOutbox(t *testing.T) {
	ev := Event{Type: EventTicketCCAdded, CCNotifyRequester: true, CCRequesterGuest: true, CCAdded: []uuid.UUID{uuid.New()}}
	b, err := EncodeEvent(ev)
	require.NoError(t, err)
	got, err := DecodeEvent(b)
	require.NoError(t, err)
	require.True(t, got.CCRequesterGuest)
	j, err := json.Marshal(ev)
	require.NoError(t, err)
	require.NotContains(t, string(j), "CCRequesterGuest")
}
