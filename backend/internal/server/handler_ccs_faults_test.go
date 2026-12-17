package server_test

// The signed-in copy routes and the other places that decide on a copy switch
// (F2). A switch that cannot be read is a 500 internal_error, not "copy
// recipients are turned off" (403), not the reporter_email refusal (400), and not
// the anonymous 401. Read as "off" it would ask an administrator to turn on a
// switch that is on.

import (
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

func TestCCRoutes_AnUnreadableSwitchIs500NotTurnedOff(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	setTicketCC(t, h, true)
	setGuestPosition(t, h, posCopyOnly)
	tk := ticketFor(t, h, "Account ticket", h.userID)
	path := ccsPathOf(tk.ID)
	const words = "copy recipients are turned off"

	// Healthy first: the requester reads the list.
	require.Equal(t, http.StatusOK, h.doAsUser(t, http.MethodGet, path, nil).StatusCode)

	failGuestSwitches(h)
	for _, c := range []struct {
		method, path string
		body         any
	}{
		{http.MethodGet, path, nil},
		{http.MethodPost, path, map[string]any{"emails": []string{"copied@test.local"}}},
		{http.MethodDelete, path + "/" + uuid.NewString(), nil},
	} {
		res := h.doAsUser(t, c.method, c.path, c.body)
		b := readBody(t, res)
		requireInternal(t, res.StatusCode, b)
		require.NotContains(t, b, words, "%s %s", c.method, c.path)
	}

	res := h.doAsUser(t, http.MethodPost, "/api/v1/me/cc-link", map[string]any{"token": "not-a-link"})
	requireInternal(t, res.StatusCode, readBody(t, res))

	res = h.doAsUser(t, http.MethodPost, "/api/v1/tickets", map[string]any{
		"subject": "Copy me", "description": "x", "category_id": h.catID.String(),
		"cc": []string{"copied@test.local"},
	})
	b := readBody(t, res)
	requireInternal(t, res.StatusCode, b)
	require.NotContains(t, b, words)

	// Positive control: staff read the list, and a staff removal never reads the
	// switch, so neither is a fault.
	staff := verifiedSession(t, h, h.staffID, user.RoleStaff)
	sres, sb := staff.send(t, http.MethodGet, path, nil)
	require.Equal(t, http.StatusOK, sres.StatusCode, string(sb))
	sres, sb = staff.send(t, http.MethodDelete, path+"/"+uuid.NewString(), nil)
	require.NotEqual(t, http.StatusInternalServerError, sres.StatusCode, string(sb))
}

func TestOnBehalf_AnUnreadableGuestSwitchIs500(t *testing.T) {
	// Email on: with email off the switch is not read for a filing on someone's
	// behalf (#858), so a fault in it cannot be seen there.
	h, cleanup := newHarnessCfg(t, 0, "", emailOn)
	defer cleanup()
	setChoice(t, h, admin.KeyGuestSubmissionEnabled, true)
	staff := verifiedSession(t, h, h.staffID, user.RoleStaff)
	body := map[string]any{
		"subject": "Filed for someone", "description": "x", "category_id": h.catID.String(),
		"reporter_email": "nobody@external.example", "guest_name": "Visitor",
	}

	res, b := staff.send(t, http.MethodPost, "/api/v1/tickets", body)
	require.Equal(t, http.StatusCreated, res.StatusCode, string(b))

	failGuestSwitches(h)
	res, b = staff.send(t, http.MethodPost, "/api/v1/tickets", body)
	requireInternal(t, res.StatusCode, string(b))
}

// The anonymous catalogue is open while guest submission is, so the switch that
// opens it must be read: a fault is a 500, not the 401 a closed instance gives.
func TestCatalogue_AnonymousWithAnUnreadableSwitchIs500(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	setChoice(t, h, admin.KeyGuestSubmissionEnabled, true)
	// No credential at all: the anonymous catalogue.
	require.Equal(t, http.StatusOK, h.doGuest(t, http.MethodGet, "/api/v1/categories", "", nil).StatusCode)

	failSettings(h, admin.KeyGuestSubmissionEnabled)
	res := h.doGuest(t, http.MethodGet, "/api/v1/categories", "", nil)
	requireInternal(t, res.StatusCode, readBody(t, res))
}
