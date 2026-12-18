package notification

import (
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// The catalogue is the ceiling (#697): what a chat message may carry, per event.
func TestOfferedFields_Matrix(t *testing.T) {
	statusKinds := []EventType{EventTicketStatusChanged, EventTicketResolved, EventTicketClosed, EventTicketReopened}
	// A reply's text can ride on any change that sorts before ticket.replied in
	// KindOrder (a reply that also reassigned goes out under ticket.assigned to a
	// hook subscribed to both), except ticket.created.
	replyKinds := []EventType{
		EventTicketReopened, EventTicketResolved, EventTicketClosed, EventTicketStatusChanged,
		EventTicketAssigned, EventTicketPriorityChanged, EventTicketClassified, EventTicketReplied,
	}
	always := []MessageField{FieldClassification, FieldHolder, FieldPriority, FieldChanges}

	for _, e := range WebhookEvents {
		t.Run(string(e), func(t *testing.T) {
			got := OfferedFields(e)
			for _, f := range always {
				require.Contains(t, got, f)
			}
			require.Equal(t, slices.Contains(statusKinds, e), slices.Contains(got, FieldStatus), "status")
			require.Equal(t, slices.Contains(replyKinds, e), slices.Contains(got, FieldReply), "reply")
			// Catalogue order, no repeats.
			require.Equal(t, slices.Compact(slices.Clone(got)), got)
			require.True(t, slices.IsSortedFunc(got, func(a, b MessageField) int {
				return slices.Index(catalogueOrder, a) - slices.Index(catalogueOrder, b)
			}), "offered fields are in catalogue order: %v", got)
		})
	}
}

// Every field offered anywhere is one of the six, and an event that is not a
// webhook event (a mail-only name, an unknown string) offers nothing.
func TestOfferedFields_OnlyTheCatalogueAndOnlyWebhookEvents(t *testing.T) {
	seen := map[MessageField]bool{}
	for _, e := range WebhookEvents {
		for _, f := range OfferedFields(e) {
			seen[f] = true
		}
	}
	require.Len(t, seen, 6, "every catalogue field is offered somewhere")
	for _, e := range []EventType{EventGuestLinkResent, EventStaffAssigned, EventTicketCCAdded, EventPasswordResetRequested, "nonsense", ""} {
		require.Empty(t, OfferedFields(e), string(e))
	}
}

// What a message must never carry has no field, now or by accident of a later
// edit: each forbidden word is absent from every key, and the keys are the
// whole of the catalogue.
func TestOfferedFields_NeverOffersForbidden(t *testing.T) {
	forbidden := []string{
		"email", "address", "recipient", "note", "description", "attachment",
		"custom_field", "requester", "actor", "follower", "guest", "link", "url", "token", "body",
	}
	for _, e := range WebhookEvents {
		for _, f := range OfferedFields(e) {
			for _, w := range forbidden {
				require.False(t, strings.Contains(string(f), w), "%s offers %q, which names %q", e, f, w)
			}
		}
	}
	require.Equal(t, []MessageField{
		FieldClassification, FieldHolder, FieldPriority, FieldStatus, FieldChanges, FieldReply,
	}, catalogueOrder)
}
