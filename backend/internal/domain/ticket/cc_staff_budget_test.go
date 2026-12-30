package ticket_test

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
)

// A staff member adds 60 copies an hour and is then refused, with the time to
// wait. The budget is theirs alone: a colleague and the requester still add.
func TestAddCCs_StaffBudgetIsSixtyAnHourEach(t *testing.T) {
	env := newCCEnv(t)
	env.limits.MaxPerTicket = 1000 // out of the way: this is about the person
	first, second := env.staff(), env.staff()

	for i := range 60 {
		_, err := env.add(first, false, fmt.Sprintf("copy-%d@customer.example", i))
		require.NoError(t, err, "add %d of 60", i+1)
	}
	_, err := env.add(first, false, "one-too-many@customer.example")
	var limited *ticket.CCRateLimited
	require.ErrorAs(t, err, &limited)
	require.Positive(t, limited.RetryAfter)
	require.Len(t, env.rows(t), 60, "the refused add wrote a row")

	_, err = env.add(second, false, "from-a-colleague@customer.example")
	require.NoError(t, err)
	_, err = env.add(env.requester(), false, "from-the-requester@customer.example")
	require.NoError(t, err)
}
