package server_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
)

// With no credential a wrong method on the ticket collection is 401: the 405
// and its Allow list are for callers who are signed in.
func TestDeleteTickets_WithNoCredentialIs401(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	res := h.doUnauth(t, http.MethodDelete, "/api/v1/tickets", nil)
	defer res.Body.Close()

	require.Equal(t, http.StatusUnauthorized, res.StatusCode)
}

func TestListUsers_AnEmptyPageIs400(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	res := h.doAsAdmin(t, http.MethodGet, "/api/v1/admin/users?page=", nil)
	defer res.Body.Close()

	require.Equal(t, http.StatusBadRequest, res.StatusCode)
	code, _ := envelopeOf(t, res)
	require.Equal(t, "bad_request", code)
}

// answeredField gets one member of a 200 answer.
func answeredField(t *testing.T, res *http.Response, field string) any {
	t.Helper()
	defer res.Body.Close()
	require.Equal(t, http.StatusOK, res.StatusCode, field)
	var out map[string]any
	require.NoError(t, json.NewDecoder(res.Body).Decode(&out))
	return out[field]
}

// GET /site and GET /me answer with less, not with a 500, while the settings
// cannot be read. failStatement's match covers both the single read and the
// batch read of settings.
func TestSite_AFailedSettingsReadShowsLess(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	require.NoError(t, h.adminSvc.SetBool(context.Background(), admin.KeyGuestSubmissionEnabled, true))
	setChoice(t, h, guestsTypeItemKey, true)
	site := func() any {
		return answeredField(t, h.doUnauth(t, http.MethodGet, "/api/v1/site", nil), "guests_show_types")
	}
	require.Equal(t, true, site(), "positive control")

	f := failStatement(h, "name: GetSetting")

	require.Equal(t, false, site())
	require.NotZero(t, f.hits, "the fault was reached")
}

func TestMe_AFailedSettingsReadShowsLess(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	setChoice(t, h, usersItemKey, true)
	me := func() any {
		return answeredField(t, h.doAsUser(t, http.MethodGet, "/api/v1/me", nil), "can_choose_item")
	}
	require.Equal(t, true, me(), "positive control")

	f := failStatement(h, "name: GetSetting")

	require.Equal(t, false, me())
	require.NotZero(t, f.hits, "the fault was reached")
}
