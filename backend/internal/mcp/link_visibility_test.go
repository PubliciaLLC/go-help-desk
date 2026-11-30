package mcp

import (
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
)

// The question LinksFor asks about each other end of a link. REST answers a
// fault in it with the fault; MCP read it as "cannot see it" and told the staff
// member their ticket had fewer links during an outage.
func TestLinkEndVisible(t *testing.T) {
	self, other := uuid.New(), uuid.New()
	boom := errors.New("database is down")
	cases := []struct {
		name    string
		id      uuid.UUID
		load    func(uuid.UUID) (ticket.Ticket, error)
		can     func(ticket.Ticket) (bool, error)
		want    bool
		wantErr error
	}{
		{"the ticket itself is not asked about", self, nil, nil, true, nil},
		{"another end the caller may open", other,
			func(id uuid.UUID) (ticket.Ticket, error) { return ticket.Ticket{ID: id}, nil },
			func(ticket.Ticket) (bool, error) { return true, nil }, true, nil},
		{"another end the caller may not open", other,
			func(id uuid.UUID) (ticket.Ticket, error) { return ticket.Ticket{ID: id}, nil },
			func(ticket.Ticket) (bool, error) { return false, nil }, false, nil},
		{"an end that is not there is not one they can open", other,
			func(uuid.UUID) (ticket.Ticket, error) { return ticket.Ticket{}, ticket.ErrNotFound },
			nil, false, nil},
		{"a fault reading the end is returned", other,
			func(uuid.UUID) (ticket.Ticket, error) { return ticket.Ticket{}, boom },
			nil, false, boom},
		{"a fault in the visibility check is returned, not read as invisible", other,
			func(id uuid.UUID) (ticket.Ticket, error) { return ticket.Ticket{ID: id}, nil },
			func(ticket.Ticket) (bool, error) { return false, boom }, false, boom},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := linkEndVisible(self, tc.load, tc.can)(tc.id)
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
			} else {
				require.NoError(t, err)
			}
			require.Equal(t, tc.want, got)
		})
	}
}
