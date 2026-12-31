package server_test

import (
	"context"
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
	h, cleanup := newBareHarness(t)
	defer cleanup()

	res := h.doUnauth(t, http.MethodPost, "/api/v1/setup", map[string]any{
		"email": "admin@example.com", "display_name": "Admin", "password": "correct-horse-battery",
	})
	defer res.Body.Close()
	require.Equal(t, http.StatusCreated, res.StatusCode)
	var answered user.User
	require.NoError(t, json.NewDecoder(res.Body).Decode(&answered))

	stored, err := h.userSvc.GetByID(context.Background(), answered.ID)
	require.NoError(t, err)

	switches := func(u user.User) map[string]bool {
		return map[string]bool{
			"assigned": u.EmailNotifyAssigned, "activity": u.EmailNotifyActivity,
			"group": u.EmailNotifyGroup, "sla": u.EmailNotifySLA,
		}
	}
	require.Equal(t, switches(stored), switches(answered))
}
