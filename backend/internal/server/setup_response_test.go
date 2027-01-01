package server_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// The 201 describes the account as it was stored. The email switches are not
// named by the insert: the columns default to on, so an answer built from the
// request alone reported all four as off.
func TestSetup_AnswersWithTheStoredEmailSwitches(t *testing.T) {
	h, db, cleanup := newCommittedBareHarness(t)
	defer cleanup()

	res := h.doUnauth(t, http.MethodPost, "/api/v1/setup", map[string]any{
		"email": "admin@example.com", "display_name": "Admin", "password": "correct-horse-battery",
	})
	defer res.Body.Close()
	require.Equal(t, http.StatusCreated, res.StatusCode)
	var answered user.User
	require.NoError(t, json.NewDecoder(res.Body).Decode(&answered))

	var stored [4]bool
	require.NoError(t, db.QueryRow(`SELECT email_notify_assigned, email_notify_activity,
		email_notify_group, email_notify_sla FROM users WHERE id = $1`, answered.ID).
		Scan(&stored[0], &stored[1], &stored[2], &stored[3]))

	require.Equal(t, stored, [4]bool{answered.EmailNotifyAssigned, answered.EmailNotifyActivity,
		answered.EmailNotifyGroup, answered.EmailNotifySLA})
}
