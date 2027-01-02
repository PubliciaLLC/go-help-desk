package ticket_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
)

// A ticket has been resolved when it is resolved or closed now, or was and has
// been reopened since (#603: a field locked once resolved stays locked to staff
// after a reopen). Every door that moves a ticket out of Resolved or Closed
// counts the reopen (ReopenCount, never reset), so the three facts the row
// already holds are the whole answer and nothing new is stored.
func TestTicket_EverResolved(t *testing.T) {
	now := time.Now()
	for _, tc := range []struct {
		name string
		t    ticket.Ticket
		want bool
	}{
		{"a ticket never resolved", ticket.Ticket{}, false},
		{"resolved now", ticket.Ticket{ResolvedAt: &now}, true},
		{"closed from an open status", ticket.Ticket{ClosedAt: &now}, true},
		{"resolved, then closed", ticket.Ticket{ResolvedAt: &now, ClosedAt: &now}, true},
		{"reopened: both stamps are cleared, the count is not", ticket.Ticket{ReopenCount: 1}, true},
		{"reopened twice", ticket.Ticket{ReopenCount: 2}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, tc.t.EverResolved())
		})
	}
}
