package notify

import (
	"context"
	"errors"
	"io"
	"net/http"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/authstore"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/notification"
)

// The layout through the dispatcher (#697): read from the hook at every
// attempt, names read only when it needs them, nothing of it stored in a row.

func layoutOf(subject bool, lines ...notification.MessageField) notification.MessageLayout {
	return notification.MessageLayout{Subject: subject, Lines: lines}
}

type layoutRig struct {
	*queueRig
	rc     *receiver
	src    *fakeSource
	hookID uuid.UUID
	mu     sync.Mutex
	bodies []string
	// beforeReply runs on each request the receiver gets, with its number (0
	// first), before it answers: an administrator editing mid-delivery.
	beforeReply func(n int)
}

func newLayoutRig(t *testing.T, format string, l notification.MessageLayouts, codes ...int) *layoutRig {
	t.Helper()
	rc := newReceiver(t, codes...)
	hook := hookFor(rc.srv.URL)
	hook.PayloadFormat = format
	hook.MessageLayouts = l
	rig := newQueueRig(t, rc.srv.Client(), hook)
	src := newFakeSource()
	src.placement = itSupport
	rig.disp.queue.Source = src
	r := &layoutRig{queueRig: rig, rc: rc, src: src, hookID: hook.ID}
	rc.onRequest(func(_ http.ResponseWriter, req *http.Request) bool {
		b, _ := io.ReadAll(req.Body)
		r.mu.Lock()
		n := len(r.bodies)
		r.bodies = append(r.bodies, string(b))
		f := r.beforeReply
		r.mu.Unlock()
		if f != nil {
			f(n)
		}
		return false
	})
	return r
}

func (r *layoutRig) sent() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.bodies...)
}

func (r *layoutRig) setLayouts(l notification.MessageLayouts) {
	r.setHook(r.hookID, func(h *authstore.WebhookConfig) { h.MessageLayouts = l })
}

func (r *layoutRig) send(t *testing.T, ev notification.Event) {
	t.Helper()
	require.NoError(t, r.front.Dispatch(context.Background(), ev))
	r.drain(t)
}

func layoutAssigned() notification.Event {
	ev := placementCreatedEvent()
	ev.Type = notification.EventTicketAssigned
	ev.Kinds = []notification.EventType{notification.EventTicketAssigned}
	return ev
}

// A layout edit while a delivery is retrying changes the next attempt's
// message: the layout is the hook's as it is now. The delivery id stays, and
// each attempt is signed over the bytes it sends.
func TestWebhook_LayoutReadAtEachAttempt(t *testing.T) {
	r := newLayoutRig(t, "slack", nil, 503, 200)
	r.beforeReply = func(n int) {
		if n == 0 {
			r.setLayouts(notification.MessageLayouts{notification.EventTicketAssigned: layoutOf(false, notification.FieldPriority)})
		}
	}
	r.send(t, layoutAssigned())

	got := r.sent()
	require.Len(t, got, 2)
	require.NotContains(t, got[0], "Priority: Medium")
	require.Contains(t, got[1], `Priority: Medium`)
	require.NotContains(t, got[1], "Test 3", "the new layout has no subject")
	require.Equal(t, r.rc.header(0, "X-GHD-Delivery"), r.rc.header(1, "X-GHD-Delivery"), "one delivery")
}

// Each attempt is signed over the layout's bytes, as every body is.
func TestWebhookSignatureV2_SignsRenderedLayoutBody(t *testing.T) {
	srv, c := newSigCapture(t, 200)
	hook := hookFor(srv.URL)
	hook.PayloadFormat = "teams"
	hook.Secret = "a-secret-of-16-chars"
	hook.MessageLayouts = notification.MessageLayouts{notification.EventTicketAssigned: layoutOf(true, notification.FieldPriority, notification.FieldHolder)}
	rig := newQueueRig(t, srv.Client(), hook)
	src := newFakeSource()
	src.placement = itSupport
	rig.disp.queue.Source = src

	require.NoError(t, rig.front.Dispatch(context.Background(), layoutAssigned()))
	rig.drain(t)

	require.Len(t, c.body, 1)
	require.Contains(t, string(c.body[0]), "Priority: Medium")
	require.Contains(t, string(c.body[0]), "Group: IT Support")
	require.True(t, verifyV2(hook.Secret, c.hdrs[0], c.body[0]))
}

// Names are read only for a layout that shows them. A default that shows none
// costs no query, and a custom layout that drops them does not either.
func TestWebhook_NamesReadOnlyWhenLayoutNeedsThem(t *testing.T) {
	cls, hold, pri, chg := notification.FieldClassification, notification.FieldHolder, notification.FieldPriority, notification.FieldChanges
	cases := []struct {
		name   string
		format string
		ev     notification.Event
		layout notification.MessageLayouts
		asked  int
	}{
		{"default on an assignment: none", "slack", layoutAssigned(), nil, 0},
		{"holder on an assignment", "slack", layoutAssigned(), notification.MessageLayouts{notification.EventTicketAssigned: layoutOf(true, hold)}, 1},
		{"classification on an assignment", "teams", layoutAssigned(), notification.MessageLayouts{notification.EventTicketAssigned: layoutOf(true, cls)}, 1},
		{"both are one read", "discord", layoutAssigned(), notification.MessageLayouts{notification.EventTicketAssigned: layoutOf(true, cls, hold)}, 1},
		{"priority needs no names", "slack", layoutAssigned(), notification.MessageLayouts{notification.EventTicketAssigned: layoutOf(true, pri)}, 0},
		{"slack default on a creation", "slack", placementCreatedEvent(), nil, 1},
		{"discord default on a creation: none", "discord", placementCreatedEvent(), nil, 0},
		{"a creation whose layout drops the names", "slack", placementCreatedEvent(),
			notification.MessageLayouts{notification.EventTicketCreated: layoutOf(true, chg)}, 0},
		{"another event's layout does not ask", "slack", layoutAssigned(),
			notification.MessageLayouts{notification.EventTicketCreated: layoutOf(true, cls, hold)}, 0},
		{"discord with a layout that wants them", "discord", placementCreatedEvent(),
			notification.MessageLayouts{notification.EventTicketCreated: layoutOf(true, cls)}, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := newLayoutRig(t, tc.format, tc.layout, 200)
			r.send(t, tc.ev)
			require.Len(t, r.sent(), 1)
			require.Len(t, r.src.placeAsked, tc.asked)
		})
	}
}

// The names are an addition to a message that is complete without them: a read
// that fails sends the rest of the layout, and does not say "Unassigned".
func TestWebhook_NamesReadFailureSendsWithoutLines(t *testing.T) {
	l := notification.MessageLayouts{notification.EventTicketAssigned: layoutOf(true,
		notification.FieldClassification, notification.FieldHolder, notification.FieldPriority)}
	r := newLayoutRig(t, "slack", l, 200)
	r.src.placementErr = errors.New("connection refused")
	r.send(t, layoutAssigned())

	got := r.sent()
	require.Len(t, got, 1)
	require.Contains(t, got[0], "Priority: Medium")
	require.Contains(t, got[0], "Test 3")
	require.NotContains(t, got[0], "Hardware")
	require.NotContains(t, got[0], "Unassigned")
}

// A raw or JIRA hook with layouts sends what it always sent, and reads no names.
func TestWebhook_RawAndJiraHooksAreNeitherAskedNorChanged(t *testing.T) {
	l := notification.MessageLayouts{notification.EventTicketCreated: layoutOf(true, notification.FieldClassification, notification.FieldHolder)}
	for _, format := range []string{"raw", "jira"} {
		t.Run(format, func(t *testing.T) {
			plain := newLayoutRig(t, format, nil, 200)
			plain.send(t, placementCreatedEvent())
			with := newLayoutRig(t, format, l, 200)
			with.send(t, placementCreatedEvent())

			require.Len(t, with.sent(), 1)
			require.Empty(t, with.src.placeAsked)
			require.NotContains(t, with.sent()[0], "IT Support")
		})
	}
}

// A redelivery is rebuilt from the ticket as it is now and laid out by the
// hook's layout at the moment the replay is sent.
func TestRedeliver_AppliesLayoutAtReplaySend(t *testing.T) {
	r := newRebuildRig(t, "slack", layoutAssigned())
	r.src.placement = itSupport
	r.setTicket(TicketFacts{Subject: "Now", TrackingNumber: "GHD-2026-000003",
		State: &notification.TicketState{CategoryID: uuid.New(), Priority: "critical"}})

	first := r.bodies()[0]
	require.NotContains(t, first, "Priority")

	r.setHook(r.hook.ID, func(h *authstore.WebhookConfig) {
		h.MessageLayouts = notification.MessageLayouts{notification.EventTicketAssigned: layoutOf(false, notification.FieldPriority, notification.FieldClassification)}
	})
	msg := r.redeliver(t)

	require.Contains(t, msg, "Priority: Critical", "the ticket's priority now")
	require.Contains(t, msg, "Hardware")
	require.NotContains(t, msg, "Now", "the new layout has no subject")
}
