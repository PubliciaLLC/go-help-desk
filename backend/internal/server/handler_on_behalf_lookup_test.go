package server_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/notification"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
)

// H3.12, WP-D3: filing a ticket for somebody uses the requester picker's rule.
// An account the picker will not offer (deleted, disabled, a service account,
// one that is not there) is not an account a ticket can be filed for.

const notFileableWords = "reporter_user_id is not an account a ticket can be filed for"

// unfileable makes one account of each kind the picker leaves out.
func unfileable(t *testing.T, h *harness) map[string]uuid.UUID {
	t.Helper()
	ctx := context.Background()
	off, err := h.userSvc.Create(ctx, userInput("off-"+uuid.NewString()[:8]+"@test.local", "Off"))
	require.NoError(t, err)
	require.NoError(t, h.userSvc.Disable(ctx, off.ID, nil))
	svc := h.newServiceClient(t, "behalf-"+uuid.NewString()[:8], "tickets:read")
	return map[string]uuid.UUID{
		"disabled": off.ID, "deleted": deletedStaff(t, h), "service account": svc.UserID, "nonexistent": uuid.New(),
	}
}

// By id the picker's answer is the only answer: every account the lookup will
// not return is refused in one sentence, before anything is written, and the
// picker agrees. It used to be accepted with no lookup at all.
func TestOnBehalf_ByIDRefusesWhatThePickerRefuses(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	before := ticketCount(t, h)

	for name, id := range unfileable(t, h) {
		for _, caller := range []string{"staff", "admin"} {
			t.Run(name+"/"+caller, func(t *testing.T) {
				res := h.postOnBehalf(t, caller, map[string]any{"reporter_user_id": id.String()})
				body := readBody(t, res)
				require.Equal(t, http.StatusBadRequest, res.StatusCode, body)
				require.Equal(t, "bad_request", errCode(t, []byte(body)))
				require.Equal(t, notFileableWords, messageOf(t, []byte(body)))

				// The picker says the same of the same account.
				picked := staffLookup(t, h, lookupByIDPath(id.String()))
				picked.Body.Close()
				require.Equal(t, http.StatusNotFound, picked.StatusCode, "the picker does not offer it either")
			})
		}
	}
	require.Equal(t, before, ticketCount(t, h), "nothing was filed")

	t.Run("an account the picker offers is still filed for", func(t *testing.T) {
		tk := decodeTicket(t, h.postOnBehalf(t, "staff", map[string]any{"reporter_user_id": h.userID.String()}))
		require.NotNil(t, tk.ReporterUserID)
		require.Equal(t, h.userID, *tk.ReporterUserID)
	})
}

// By address, the same rule decides whether the address has an account to file
// for. One whose account the picker will not offer is filed as a guest's: the
// ticket carries the address and no account, and the address gets the guest
// link. While guest submission is off that link would answer 404, so it is
// refused in the words a stranger's address gets, which is also what makes the
// two indistinguishable.
func TestOnBehalf_ByEmailDisabledFilesAsGuest(t *testing.T) {
	ctx := context.Background()
	disabled := func(t *testing.T, h *harness) string {
		t.Helper()
		email := "off-" + uuid.NewString()[:8] + "@test.local"
		u, err := h.userSvc.Create(ctx, userInput(email, "Off Account"))
		require.NoError(t, err)
		require.NoError(t, h.userSvc.Disable(ctx, u.ID, nil))
		return email
	}

	t.Run("guests on: a guest ticket for the address, with the link", func(t *testing.T) {
		h, cleanup := newHarness(t)
		defer cleanup()
		require.NoError(t, h.adminSvc.SetBool(ctx, admin.KeyGuestSubmissionEnabled, true))
		h.dispatcher.record = true
		email := disabled(t, h)

		tk := decodeTicket(t, h.postOnBehalf(t, "staff", map[string]any{"reporter_email": email, "guest_name": "Ada"}))

		require.Nil(t, tk.ReporterUserID, "no link to the account")
		require.NotNil(t, tk.GuestEmail)
		require.Equal(t, email, *tk.GuestEmail)
		var created *notification.Event
		for i := range h.dispatcher.queued {
			if h.dispatcher.queued[i].Type == notification.EventTicketCreated {
				created = &h.dispatcher.queued[i]
			}
		}
		require.NotNil(t, created)
		require.True(t, created.GuestLink, "the address is sent the guest link")
		require.Equal(t, email, created.Recipient)
		sent, ok, err := h.srv.PrepareGuestLink(ctx, *created)
		require.NoError(t, err)
		require.True(t, ok)
		read := h.doGuest(t, http.MethodGet, "/api/v1/guest/ticket", sent.GuestToken, nil)
		defer read.Body.Close()
		require.Equal(t, http.StatusOK, read.StatusCode, "the link opens the ticket")
	})

	t.Run("email on, guests off: 400, the stranger's words, nothing filed", func(t *testing.T) {
		h, cleanup := newHarnessCfg(t, 0, "", emailOn)
		defer cleanup()
		require.NoError(t, h.adminSvc.SetBool(ctx, admin.KeyGuestSubmissionEnabled, false))
		email := disabled(t, h)
		before := ticketCount(t, h)

		res := h.postOnBehalf(t, "staff", map[string]any{"reporter_email": email, "guest_name": "Ada"})
		body := readBody(t, res)
		require.Equal(t, http.StatusBadRequest, res.StatusCode, body)
		stranger := h.postOnBehalf(t, "staff", map[string]any{"reporter_email": "stranger@example.test", "guest_name": "Ada"})
		require.Equal(t, body, readBody(t, stranger), "a disabled account's address answers as an address with no account")
		require.Equal(t, before, ticketCount(t, h))
	})

	t.Run("email off, guests off: filed as a guest, shaped as a stranger's (#858)", func(t *testing.T) {
		h, cleanup := newHarness(t)
		defer cleanup()
		require.NoError(t, h.adminSvc.SetBool(ctx, admin.KeyGuestSubmissionEnabled, false))
		email := disabled(t, h)

		res := h.postOnBehalf(t, "staff", map[string]any{"reporter_email": email, "guest_name": "Ada"})
		body := readBody(t, res)
		require.Equal(t, http.StatusCreated, res.StatusCode, body)
		stranger := h.postOnBehalf(t, "staff", map[string]any{"reporter_email": "stranger@example.test", "guest_name": "Ada"})
		sBody := readBody(t, stranger)
		require.Equal(t, http.StatusCreated, stranger.StatusCode, sBody)

		var got onBehalfAnswer
		require.NoError(t, json.Unmarshal([]byte(body), &got), body)
		require.Nil(t, got.ReporterUserID, "no link to the disabled account")
		require.NotNil(t, got.GuestEmail)
		require.Equal(t, email, *got.GuestEmail)
		require.Equal(t, []ticket.Warning{{Field: "reporter_email", Reason: "no_link_sent"}}, got.Warnings)
		var sGot onBehalfAnswer
		require.NoError(t, json.Unmarshal([]byte(sBody), &sGot), sBody)
		require.Equal(t, []ticket.Warning{{Field: "reporter_email", Reason: "no_link_sent"}}, sGot.Warnings)
		sKeys, gKeys := keysOfBody(t, []byte(sBody)), keysOfBody(t, []byte(body))
		require.Len(t, gKeys, len(sKeys), "the same shape as a stranger's")
		for k := range sKeys {
			_, ok := gKeys[k]
			require.True(t, ok, "key %s", k)
		}
	})

	t.Run("a live account's address still files for the account", func(t *testing.T) {
		h, cleanup := newHarness(t)
		defer cleanup()
		tk := decodeTicket(t, h.postOnBehalf(t, "staff", map[string]any{"reporter_email": "user@test.local", "guest_name": "Ada"}))
		require.NotNil(t, tk.ReporterUserID)
		require.Equal(t, h.userID, *tk.ReporterUserID)
	})

	t.Run("a disabled account's address costs what a stranger's does", func(t *testing.T) {
		h, cleanup := newHarness(t)
		defer cleanup()
		require.NoError(t, h.adminSvc.SetBool(ctx, admin.KeyGuestSubmissionEnabled, true))
		email := disabled(t, h)

		// The disabled account's address is the last unit: it files (as a guest).
		for i := 0; i < onBehalfMailBudget-1; i++ {
			res := typedNew(t, h, "staff", i)
			res.Body.Close()
			require.Equal(t, http.StatusCreated, res.StatusCode)
		}
		res := h.postOnBehalf(t, "staff", map[string]any{"reporter_email": email, "guest_name": "Ada"})
		require.Equal(t, http.StatusCreated, res.StatusCode, readBody(t, res))
		res.Body.Close()

		// The budget is gone, and the answer is the same for it and for a stranger.
		a := h.postOnBehalf(t, "staff", map[string]any{"reporter_email": email, "guest_name": "Ada"})
		aBody := readBody(t, a)
		b := typedNew(t, h, "staff", 1000)
		require.Equal(t, http.StatusTooManyRequests, a.StatusCode, aBody)
		require.Equal(t, http.StatusTooManyRequests, b.StatusCode)
		require.Equal(t, aBody, readBody(t, b))
	})
}

// Naming yourself is not filing for somebody else. A service account (an OAuth
// client's service user) is no account the picker offers, so the lookup would
// refuse it, but a credential that names its own id as the reporter is asking
// for what it gets with no field at all, and that works. Naming another service
// account is still refused.
func TestOnBehalf_ServiceAccountNamingItself(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	me := h.newServiceClient(t, "Names itself", "tickets:read", "tickets:write")
	other := h.newServiceClient(t, "Named by another", "tickets:read")
	post := func(reporter uuid.UUID) *http.Response {
		return h.doBearer(t, me.Token, http.MethodPost, "/api/v1/tickets", map[string]any{
			"subject": "From a script", "description": "x", "category_id": h.catID.String(),
			"reporter_user_id": reporter.String(),
		})
	}

	t.Run("its own id files, with itself as the reporter", func(t *testing.T) {
		tk := decodeTicket(t, post(me.UserID))
		require.NotNil(t, tk.ReporterUserID)
		require.Equal(t, me.UserID, *tk.ReporterUserID)
	})

	t.Run("another service account is still refused", func(t *testing.T) {
		before := ticketCount(t, h)
		res := post(other.UserID)
		body := readBody(t, res)
		require.Equal(t, http.StatusBadRequest, res.StatusCode, body)
		require.Equal(t, notFileableWords, messageOf(t, []byte(body)))
		require.Equal(t, before, ticketCount(t, h), "nothing was filed")
	})
}
