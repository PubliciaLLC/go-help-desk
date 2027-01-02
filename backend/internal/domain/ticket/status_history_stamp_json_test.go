package ticket_test

import (
	"encoding/json"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
)

// The changer's role stamp is never part of the status history a client sees.
func TestStatusHistory_ChangedByRoleIsNeverSerialised(t *testing.T) {
	const marker = "ZZ-ROLE-STAMP"
	changer := uuid.New()
	b, err := json.Marshal(ticket.StatusHistoryEntry{ID: uuid.New(), ChangedByUserID: &changer, ChangedByRole: marker})
	require.NoError(t, err)
	require.NotContains(t, string(b), marker)
	require.NotContains(t, string(b), "changed_by_role")
}
