package server_test

// The guest and copy-link door (F1, F2). A token, ticket or switch that cannot
// be read is a fault, answered 500 internal_error and logged. It is not the
// generic 404 a refused token gets: a fault does not depend on whether the token
// is real, so it is no oracle, and a 404 would send a guest to ask for a new
// link, which rotates the one they hold.

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/adminstore"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
)

// requireInternal is the answer of a fault: 500 with the internal_error code,
// and none of the codes a refusal carries.
func requireInternal(t *testing.T, code int, body string) {
	t.Helper()
	require.Equal(t, http.StatusInternalServerError, code, body)
	require.Contains(t, body, "internal_error")
	require.NotContains(t, body, "not_found")
	require.NotContains(t, body, "forbidden")
	require.NotContains(t, body, "unauthorized")
}

func TestGuestDoor_ATokenLookupFaultIs500(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	setChoice(t, h, admin.KeyGuestSubmissionEnabled, true)
	_, token := guestOwnedTicket(t, h)

	res := h.doGuest(t, http.MethodGet, "/api/v1/guest/ticket", token, nil)
	require.Equal(t, http.StatusOK, res.StatusCode, "healthy first")
	res.Body.Close()

	f := failStatement(h, "name: GetTicketByGuestToken :one")
	log := captureLogs(t)
	for _, c := range []struct {
		method, path string
		body         any
	}{
		{http.MethodGet, "/api/v1/guest/ticket", nil},
		{http.MethodPost, "/api/v1/guest/replies", map[string]any{"body": "any news?"}},
	} {
		res = h.doGuest(t, c.method, c.path, token, c.body)
		requireInternal(t, res.StatusCode, readBody(t, res))
	}
	require.Positive(t, f.hits)
	require.Contains(t, log.String(), "looking up a guest token failed")
	require.NotContains(t, log.String(), token, "a log line never carries the raw token")
}

func TestGuestDoor_ATicketReadFaultIs500(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	setChoice(t, h, admin.KeyGuestSubmissionEnabled, true)
	_, token := guestOwnedTicket(t, h)

	f := failStatement(h, "name: GetTicketByID :one")
	res := h.doGuest(t, http.MethodGet, "/api/v1/guest/ticket", token, nil)
	requireInternal(t, res.StatusCode, readBody(t, res))
	require.Positive(t, f.hits)
}

// Every route behind the token reads the switches once it admits the ticket, so
// a switch that cannot be read is a 500 on each of them, for the guest's own link
// and for a copy's.
func TestGuestDoor_AnUnreadableSwitchIs500(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	setChoice(t, h, admin.KeyGuestSubmissionEnabled, true)
	setChoice(t, h, admin.KeyTicketCCEnabled, true)
	_, guestToken := guestOwnedTicket(t, h)
	accountTk := ticketFor(t, h, "Account ticket", h.userID)
	_, ccToken := ccLinkOn(t, h, accountTk.ID, "copied@test.local")

	routes := []struct {
		method string
		path   string
		body   any
	}{
		{http.MethodGet, "/api/v1/guest/ticket", nil},
		{http.MethodPost, "/api/v1/guest/replies", map[string]any{"body": "any news?"}},
		{http.MethodGet, "/api/v1/guest/ccs", nil},
		{http.MethodPost, "/api/v1/guest/ccs", map[string]any{"email": "another@test.local"}},
		{http.MethodDelete, "/api/v1/guest/ccs/" + uuid.NewString(), nil},
	}
	failGuestSwitches(h)
	for _, token := range []string{guestToken, ccToken} {
		for _, r := range routes {
			res := h.doGuest(t, r.method, r.path, token, r.body)
			requireInternal(t, res.StatusCode, readBody(t, res))
		}
	}
	// The upload is multipart and has its own handler.
	require.Equal(t, http.StatusInternalServerError, guestUpload(t, h, guestToken).StatusCode)
	require.Equal(t, http.StatusInternalServerError, guestUpload(t, h, ccToken).StatusCode)
}

// The three guest routes that take no token: the switch that opens them cannot
// be read, so the answer is the fault and not "off".
func TestGuestPublicRoutes_AnUnreadableSwitchIs500(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	tree := buildChoiceTree(t, h)
	setChoice(t, h, admin.KeyGuestSubmissionEnabled, true)

	failSettings(h, admin.KeyGuestSubmissionEnabled)
	code, body := guestPost(t, h, map[string]any{"category_id": tree.cat.String()})
	requireInternal(t, code, string(body))
	res := h.doGuest(t, http.MethodGet, "/api/v1/guest/fields?category_id="+tree.cat.String(), "", nil)
	requireInternal(t, res.StatusCode, readBody(t, res))

	failGuestSwitches(h)
	res = h.doGuest(t, http.MethodPost, "/api/v1/guest/resend", "", map[string]any{"tracking_number": "X", "email": "a@test.local"})
	requireInternal(t, res.StatusCode, readBody(t, res))
}

// The guest levels a create reads are one read of the settings. A fault in it
// files nothing and is a 500: read as "no type" it would file the ticket without
// the type the guest chose.
func TestGuestCreate_UnreadableLevelsIs500AndFilesNothing(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	tree := buildChoiceTree(t, h)
	setChoice(t, h, admin.KeyGuestSubmissionEnabled, true)
	setChoice(t, h, guestsTypeItemKey, true)

	code, body := guestPost(t, h, map[string]any{"category_id": tree.cat.String(), "type_id": tree.typ.String()})
	require.Equal(t, http.StatusCreated, code, string(body))

	h.srv.SetAdminServiceForTest(admin.NewService(failManyStore{
		Store: adminstore.New(h.q), key: admin.KeyGuestsShowTypes,
	}))
	code, body = guestPost(t, h, map[string]any{"category_id": tree.cat.String(), "type_id": tree.typ.String()})
	requireInternal(t, code, string(body))
	require.False(t, strings.Contains(string(body), "tracking_number"), "nothing is filed")
}

// A follow-up keeps the type the original was filed with while guests are shown
// types. One setting that fails to read on its own is not "no type": the
// follow-up's levels come from the viewer, which reads them in one statement.
func TestGuestFollowUp_KeepsTheTypeWhenASingleSettingReadFails(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	tree := buildChoiceTree(t, h)
	setChoice(t, h, admin.KeyGuestSubmissionEnabled, true)
	setChoice(t, h, guestsTypeItemKey, true)
	ctx := context.Background()
	email := "guest@test.local"
	tk, err := h.ticketSvc.Create(ctx, ticket.CreateInput{DescriptionFormat: ticket.TextFormatPlain, SourceChannel: ticket.ChannelWeb,
		Subject: "Dock dead", Description: "again", CategoryID: tree.cat, TypeID: &tree.typ,
		GuestEmail: &email, GuestName: "Ada"})
	require.NoError(t, err)
	token, err := h.ticketSvc.IssueGuestToken(ctx, tk.ID)
	require.NoError(t, err)
	closeGuestTicket(t, h, tk)

	failSettings(h, admin.KeyGuestsShowTypes)
	res := h.doGuest(t, http.MethodPost, "/api/v1/guest/follow-up", token, nil)
	body := readAll(t, res)
	require.Equal(t, http.StatusCreated, res.StatusCode, string(body))
	typ, _ := guestTicketByTracking(t, h, body)
	require.Equal(t, idp(tree.typ), typ)
}
