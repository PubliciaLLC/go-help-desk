package server_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
)

// FiledBy says a member of staff filed this on somebody else's behalf. Staff
// naming themselves (by id, or by their own address) have filed for no one, as
// MCP create_ticket always recorded it, so it stays unset; naming another does
// set it.
func TestResolveOnBehalf_FiledByIsSetOnlyForSomeoneElse(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := t.Context()
	in := func() *ticket.CreateInput {
		return &ticket.CreateInput{
			Subject: "s", Description: "d", DescriptionFormat: ticket.TextFormatPlain,
			SourceChannel: ticket.ChannelWeb, CategoryID: h.catID, Priority: ticket.PriorityMedium,
		}
	}

	addr := func(s string) *string { return &s }
	for name, c := range map[string]struct {
		id        *uuid.UUID
		email     *string
		wantFiler bool
	}{
		"naming themselves by id":      {id: &h.staffID},
		"naming themselves by address": {email: addr("staff@test.local")},
		"naming another by id":         {id: &h.userID, wantFiler: true},
		"naming another by address":    {email: addr("user@test.local"), wantFiler: true},
	} {
		t.Run(name, func(t *testing.T) {
			ci := in()
			require.NoError(t, h.srv.ResolveOnBehalf(ctx, h.staffID, ci, c.id, c.email, "Name", ""))
			require.NotNil(t, ci.ReporterUserID)
			if c.wantFiler {
				require.NotNil(t, ci.FiledBy)
				require.Equal(t, h.staffID, *ci.FiledBy)
			} else {
				require.Nil(t, ci.FiledBy)
				require.Equal(t, h.staffID, *ci.ReporterUserID)
			}
		})
	}
}

// A service account is no account the picker offers, so its own address finds
// no one: naming it must still be naming yourself, not a guest ticket filed on
// somebody's behalf (which, with guest submission off, as it is here, was
// refused outright).
func TestResolveOnBehalf_AServiceAccountNamingItsOwnAddressFilesForItself(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := t.Context()
	svc := h.newServiceClient(t, "Nagios", "tickets:read", "tickets:write")
	self, err := h.userSvc.GetByID(ctx, svc.UserID)
	require.NoError(t, err)
	require.NotEmpty(t, self.Email)

	for name, email := range map[string]string{"as stored": self.Email, "in capitals, with spaces": "  " + strings.ToUpper(self.Email) + " "} {
		t.Run(name, func(t *testing.T) {
			ci := &ticket.CreateInput{
				Subject: "s", Description: "d", DescriptionFormat: ticket.TextFormatPlain,
				SourceChannel: ticket.ChannelAPI, CategoryID: h.catID, Priority: ticket.PriorityMedium,
			}
			require.NoError(t, h.srv.ResolveOnBehalf(ctx, svc.UserID, ci, nil, &email, "Nagios", ""))
			require.NotNil(t, ci.ReporterUserID, "the ticket is its own")
			require.Equal(t, svc.UserID, *ci.ReporterUserID)
			require.Nil(t, ci.FiledBy, "and nobody filed it on anybody's behalf")
			require.Nil(t, ci.GuestEmail, "it is not a guest ticket")
		})
	}

	t.Run("another address is still somebody else", func(t *testing.T) {
		require.NoError(t, h.adminSvc.SetBool(ctx, admin.KeyGuestSubmissionEnabled, true))
		other := "somebody-else@example.test"
		ci := &ticket.CreateInput{
			Subject: "s", Description: "d", DescriptionFormat: ticket.TextFormatPlain,
			SourceChannel: ticket.ChannelAPI, CategoryID: h.catID, Priority: ticket.PriorityMedium,
		}
		require.NoError(t, h.srv.ResolveOnBehalf(ctx, svc.UserID, ci, nil, &other, "Somebody", ""))
		require.NotNil(t, ci.FiledBy)
		require.Equal(t, svc.UserID, *ci.FiledBy)
	})
}

// The one place the difference shows over REST: "phone" means staff took a call
// and filed for the caller, so staff naming themselves are refused it.
func TestCreate_PhoneNeedsSomeoneElseToHaveBeenFiledFor(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	post := func(reporter string) *http.Response {
		return h.doSession(t, h.session(t, asStaff), http.MethodPost, "/api/v1/tickets", h.createBody(map[string]any{
			"reporter_user_id": reporter, "source_channel": "phone"}))
	}

	res := post(h.userID.String())
	require.Equal(t, http.StatusCreated, res.StatusCode, string(readAll(t, res)))

	res = post(h.staffID.String())
	body := string(readAll(t, res))
	require.Equal(t, http.StatusBadRequest, res.StatusCode, body)
	require.Contains(t, body, "phone is for staff filing on someone's behalf")
}
