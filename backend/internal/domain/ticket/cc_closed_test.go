package ticket_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
)

// A closed ticket takes no copies. The refusal is a whole-add check: it comes
// before any holder lookup, any unit, and any row.
func TestAddCCs_ClosedTicketTakesNoCopiesAndSpendsNothing(t *testing.T) {
	env := newCCEnv(t)
	tk := env.h.store.tickets[env.tk.ID]
	tk.StatusID = env.h.closedStatus.ID
	env.h.store.tickets[env.tk.ID] = tk
	_, err := env.add(env.requester(), false, "late@external.example")
	require.ErrorIs(t, err, ticket.ErrClosed)
	require.Equal(t, 0, env.lookups, "no lookup on a closed ticket")
	require.Empty(t, env.rows(t))
}
