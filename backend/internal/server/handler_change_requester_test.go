package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/outboxstore"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/notification"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/server/notify"
)

// #857, PR2: PUT /api/v1/tickets/{id}/requester changes who a ticket is for.
// Staff and administrators may, by session, API key or OAuth client with
// tickets:write. Nobody is mailed. A typed address spends one of the actor's
// on-behalf units, as it does at create.

func requesterPath(id any) string { return fmt.Sprintf("/api/v1/tickets/%v/requester", id) }

// bearerPut sends a request with an OAuth access token.
func bearerPut(t *testing.T, h *harness, token, method, path string, body any) *http.Response {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		require.NoError(t, json.NewEncoder(&buf).Encode(body))
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Authorization", "Bearer "+token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	rr := httptest.NewRecorder()
	h.srv.ServeHTTP(rr, req)
	return rr.Result()
}

// changeAccount makes an account in the given state: "active", "disabled",
// "deleted", or "service" (a service account, which no picker offers).
func changeAccount(t *testing.T, h *harness, state string) uuid.UUID {
	t.Helper()
	ctx := context.Background()
	email := fmt.Sprintf("%s-%s@test.local", state, uuid.NewString()[:8])
	if state == "service" {
		id := uuid.New()
		_, err := h.tx.ExecContext(ctx, `INSERT INTO users (id, email, display_name, role, service_account)
			VALUES ($1, $2, 'Bot', 'user', TRUE)`, id, email)
		require.NoError(t, err)
		return id
	}
	u, err := h.userSvc.Create(ctx, user.CreateUserInput{Email: email, DisplayName: state, Role: user.RoleUser})
	require.NoError(t, err)
	switch state {
	case "active":
	case "disabled":
		require.NoError(t, h.userSvc.Disable(ctx, u.ID, nil))
	case "deleted":
		require.NoError(t, h.userSvc.SoftDelete(ctx, u.ID, nil))
	default:
		t.Fatalf("unknown account state %q", state)
	}
	return u.ID
}

// decodeChanged reads a 200 answer, which is the ticket.
func decodeChanged(t *testing.T, res *http.Response) ticket.Ticket {
	t.Helper()
	body := readBody(t, res)
	require.Equal(t, http.StatusOK, res.StatusCode, body)
	var got ticket.Ticket
	require.NoError(t, json.Unmarshal([]byte(body), &got))
	return got
}

// requesterAudit is the number of requester_changed entries on a ticket.
func requesterAudit(t *testing.T, h *harness, id uuid.UUID) int {
	t.Helper()
	entries, err := h.auditStore.ListByEntity(context.Background(), "ticket", id, 100, 0)
	require.NoError(t, err)
	n := 0
	for _, e := range entries {
		if e.Action == ticket.AuditActionRequesterChanged {
			n++
		}
	}
	return n
}

// outboxRows counts the notification outbox. A change must add none.
func outboxRows(t *testing.T, h *harness) int {
	t.Helper()
	var n int
	require.NoError(t, h.tx.QueryRow(`SELECT count(*) FROM notification_outbox`).Scan(&n))
	return n
}

// errorOf reads the error envelope of an answer.
func errorOf(t *testing.T, res *http.Response) (code, message string) {
	t.Helper()
	var e struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	require.NoError(t, json.NewDecoder(res.Body).Decode(&e))
	res.Body.Close()
	return e.Error.Code, e.Error.Message
}

func TestChangeRequester_Authorisation(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	writeKey := mintKey(t, h, []string{"tickets:write", "tickets:read"})
	readKey := mintKey(t, h, []string{"tickets:read"})
	resp := h.createCredential(t, "/api/v1/admin/oauth-clients", map[string]any{"name": "requester sync", "scopes": []string{"tickets:write"}})
	require.Equal(t, http.StatusCreated, resp.StatusCode)
	var client struct {
		ClientID     string `json:"client_id"`
		ClientSecret string `json:"client_secret"`
	}
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&client))
	bearer := h.oauthToken(t, client.ClientID, client.ClientSecret)
	reporter := h.session(t, asReporter)
	staff := h.session(t, asStaff)
	adm := h.session(t, asAdmin)

	cases := []struct {
		name string
		send func(method, path string, body any) *http.Response
		want int
	}{
		{"anonymous", func(m, p string, b any) *http.Response { return h.doUnauth(t, m, p, b) }, http.StatusUnauthorized},
		{"requester session", func(m, p string, b any) *http.Response { return h.doSession(t, reporter, m, p, b) }, http.StatusForbidden},
		{"staff session", func(m, p string, b any) *http.Response { return h.doSession(t, staff, m, p, b) }, http.StatusOK},
		{"admin session", func(m, p string, b any) *http.Response { return h.doSession(t, adm, m, p, b) }, http.StatusOK},
		{"staff API key", func(m, p string, b any) *http.Response { return h.do(t, m, p, b) }, http.StatusOK},
		{"admin API key", func(m, p string, b any) *http.Response { return h.doAsAdmin(t, m, p, b) }, http.StatusOK},
		{"API key with tickets:write", func(m, p string, b any) *http.Response { return withKey(t, h, writeKey, m, p, b) }, http.StatusOK},
		{"API key without tickets:write", func(m, p string, b any) *http.Response { return withKey(t, h, readKey, m, p, b) }, http.StatusForbidden},
		{"OAuth client with tickets:write", func(m, p string, b any) *http.Response { return bearerPut(t, h, bearer, m, p, b) }, http.StatusOK},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tk := newStaffTicket(t, h)
			target := changeAccount(t, h, "active")
			res := tc.send(http.MethodPut, requesterPath(tk.ID), map[string]any{"reporter_user_id": target.String()})
			if tc.want != http.StatusOK {
				require.Equal(t, tc.want, res.StatusCode, readBody(t, res))
				return
			}
			got := decodeChanged(t, res)
			require.NotNil(t, got.ReporterUserID)
			require.Equal(t, target, *got.ReporterUserID)
		})
	}
}

// A ticket out of reach is a 404 for staff, whatever they send: the answer does
// not say the ticket exists. An administrator is not narrowed by scope.
func TestChangeRequester_StaffOutOfScopeIsNotFound(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	own, foreign := scopedStaffWithOwn(t, h)
	staff := h.session(t, asStaff)
	target := changeAccount(t, h, "active")
	body := map[string]any{"reporter_user_id": target.String()}

	res := h.doSession(t, staff, http.MethodPut, requesterPath(foreign.ID), body)
	require.Equal(t, http.StatusNotFound, res.StatusCode, readBody(t, res))
	require.Equal(t, http.StatusNotFound, h.doSession(t, staff, http.MethodPut, requesterPath(uuid.New()), body).StatusCode)
	require.Equal(t, 0, requesterAudit(t, h, foreign.ID), "nothing was written")

	decodeChanged(t, h.doSession(t, staff, http.MethodPut, requesterPath(own.ID), body))
	decodeChanged(t, h.doSession(t, h.session(t, asAdmin), http.MethodPut, requesterPath(foreign.ID), body))
}

// Refusals a caller gets for the ticket itself: the requester, a copy
// recipient, and the body's shape. Each leaves the ticket as it was.
func TestChangeRequester_Refusals(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	target := changeAccount(t, h, "active")
	reporter := h.session(t, asReporter)
	staff := h.session(t, asStaff)

	t.Run("the requester is refused and nothing changes", func(t *testing.T) {
		tk := newStaffTicket(t, h)
		res := h.doSession(t, reporter, http.MethodPut, requesterPath(tk.ID), map[string]any{"reporter_user_id": target.String()})
		require.Equal(t, http.StatusForbidden, res.StatusCode, readBody(t, res))
		got, err := h.ticketSvc.GetByID(context.Background(), tk.ID)
		require.NoError(t, err)
		require.Equal(t, h.userID, *got.ReporterUserID)
	})

	t.Run("a copy recipient is refused and nothing changes", func(t *testing.T) {
		tk, acct, _ := convertedCCLink(t, h, "refused-copy@test.local")
		copySess := verifiedSession(t, h, acct.ID, user.RoleUser)
		res, _ := copySess.send(t, http.MethodPut, requesterPath(tk), map[string]any{"reporter_user_id": target.String()})
		require.Equal(t, http.StatusForbidden, res.StatusCode)
		require.Equal(t, 0, requesterAudit(t, h, tk))
	})

	bad := []struct {
		name    string
		body    map[string]any
		code    string
		message string
	}{
		{"neither field", map[string]any{}, "bad_request", "one of reporter_user_id and reporter_email is required"},
		{"both fields", map[string]any{"reporter_user_id": target.String(), "reporter_email": "a@b.example", "guest_name": "Ann"},
			"bad_request", "only one of reporter_user_id and reporter_email may be given"},
		{"a field that is not one", map[string]any{"reporter_user_id": target.String(), "bogus": 1}, "unknown_field", ""},
		{"a malformed id", map[string]any{"reporter_user_id": "not-a-uuid"}, "bad_request", ""},
		{"an address with no name", map[string]any{"reporter_email": "walk-in@example.test"}, "bad_request",
			"guest_name: name is required with reporter_email"},
		{"a NUL in the name", map[string]any{"reporter_email": "walk-in@example.test", "guest_name": "A\x00"}, "bad_request", ""},
		{"a bad address", map[string]any{"reporter_email": "not-an-address", "guest_name": "Ann"}, "bad_request", ""},
	}
	for _, tc := range bad {
		t.Run(tc.name, func(t *testing.T) {
			tk := newStaffTicket(t, h)
			res := h.doSession(t, staff, http.MethodPut, requesterPath(tk.ID), tc.body)
			code, msg := errorOf(t, res)
			require.Equal(t, http.StatusBadRequest, res.StatusCode, msg)
			require.Equal(t, tc.code, code)
			if tc.message != "" {
				require.Equal(t, tc.message, msg)
			}
			require.Equal(t, 0, requesterAudit(t, h, tk.ID), "a refused change writes nothing")
		})
	}
}

func TestChangeRequester_Directions(t *testing.T) {
	cases := []struct {
		name  string
		start func(t *testing.T, h *harness) uuid.UUID
		body  map[string]any
		check func(t *testing.T, got ticket.Ticket, h *harness)
	}{
		{
			name:  "account to account",
			start: func(t *testing.T, h *harness) uuid.UUID { return newStaffTicket(t, h).ID },
			body:  map[string]any{"reporter_user_id": "TARGET"},
			check: func(t *testing.T, got ticket.Ticket, h *harness) {
				require.NotNil(t, got.ReporterUserID)
				require.Nil(t, got.GuestEmail)
			},
		},
		{
			name: "guest to account",
			start: func(t *testing.T, h *harness) uuid.UUID {
				tk, _ := seedGuestTicketFor(t, h, "from-guest@test.local")
				return tk.ID
			},
			body: map[string]any{"reporter_user_id": "TARGET"},
			check: func(t *testing.T, got ticket.Ticket, h *harness) {
				require.NotNil(t, got.ReporterUserID)
				require.Nil(t, got.GuestEmail)
				require.Empty(t, got.GuestName)
			},
		},
		{
			name:  "account to guest",
			start: func(t *testing.T, h *harness) uuid.UUID { return newStaffTicket(t, h).ID },
			body:  map[string]any{"reporter_email": "new-guest@example.test", "guest_name": "Ann Lee", "guest_phone": "+1 555 0100"},
			check: func(t *testing.T, got ticket.Ticket, h *harness) {
				require.Nil(t, got.ReporterUserID)
				require.NotNil(t, got.GuestEmail)
				require.Equal(t, "new-guest@example.test", *got.GuestEmail)
				require.Equal(t, "Ann Lee", got.GuestName)
				require.Equal(t, "+1 555 0100", got.GuestPhone)
			},
		},
		{
			name: "guest to guest",
			start: func(t *testing.T, h *harness) uuid.UUID {
				tk, _ := seedGuestTicketFor(t, h, "old-guest@test.local")
				return tk.ID
			},
			body: map[string]any{"reporter_email": "NEW-guest@example.test", "guest_name": "Bo"},
			check: func(t *testing.T, got ticket.Ticket, h *harness) {
				require.Nil(t, got.ReporterUserID)
				require.NotNil(t, got.GuestEmail)
				require.Equal(t, "new-guest@example.test", *got.GuestEmail, "the address is lower-cased")
				require.Equal(t, "Bo", got.GuestName)
				require.Empty(t, got.GuestPhone)
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h, cleanup := newHarness(t)
			defer cleanup()
			id := tc.start(t, h)
			target := changeAccount(t, h, "active")
			body := map[string]any{}
			for k, v := range tc.body {
				if v == "TARGET" {
					v = target.String()
				}
				body[k] = v
			}
			before := outboxRows(t, h)

			got := decodeChanged(t, h.doSession(t, h.session(t, asStaff), http.MethodPut, requesterPath(id), body))
			tc.check(t, got, h)

			require.Equal(t, before, outboxRows(t, h), "a change mails nobody: no outbox row")
			require.Equal(t, 1, requesterAudit(t, h, id))
		})
	}
}

// A guest who keeps their address and changes only the name keeps the link.
func TestChangeRequester_SameAddressNameChangeKeepsTheGuestLink(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	enableGuests(t, h)
	tk, token := seedGuestTicketFor(t, h, "keeps-link@test.local")

	decodeChanged(t, h.doSession(t, h.session(t, asStaff), http.MethodPut, requesterPath(tk.ID),
		map[string]any{"reporter_email": "keeps-link@test.local", "guest_name": "Renamed"}))
	res := h.doGuest(t, http.MethodGet, "/api/v1/guest/ticket", token, nil)
	res.Body.Close()
	require.Equal(t, http.StatusOK, res.StatusCode, "the same address keeps its link")
}

// A typed address that belongs to an account is that account, as at create.
func TestChangeRequester_AddressWithAccountBecomesAccount(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	u, err := h.userSvc.Create(ctx, user.CreateUserInput{Email: "picked-by-address@test.local", DisplayName: "Pick", Role: user.RoleUser})
	require.NoError(t, err)
	tk := newStaffTicket(t, h)

	got := decodeChanged(t, h.doSession(t, h.session(t, asStaff), http.MethodPut, requesterPath(tk.ID),
		map[string]any{"reporter_email": "PICKED-by-address@test.local", "guest_name": "Ignored"}))
	require.NotNil(t, got.ReporterUserID)
	require.Equal(t, u.ID, *got.ReporterUserID)
	require.Nil(t, got.GuestEmail, "the name and address are not used for an account")
}

// Every target the picker refuses is refused with the create text, and the
// ticket keeps its requester.
func TestChangeRequester_IneligibleIdsAnswerAsCreateDoes(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	staff := h.session(t, asStaff)
	for _, state := range []string{"service", "disabled", "deleted", "unknown"} {
		t.Run(state, func(t *testing.T) {
			id := uuid.New()
			if state != "unknown" {
				id = changeAccount(t, h, state)
			}
			createRes := h.postOnBehalf(t, "staff", map[string]any{"reporter_user_id": id.String()})
			_, createMsg := errorOf(t, createRes)
			require.Equal(t, http.StatusBadRequest, createRes.StatusCode)
			require.Equal(t, "reporter_user_id is not an account a ticket can be filed for", createMsg)

			tk := newStaffTicket(t, h)
			res := h.doSession(t, staff, http.MethodPut, requesterPath(tk.ID), map[string]any{"reporter_user_id": id.String()})
			code, msg := errorOf(t, res)
			require.Equal(t, http.StatusBadRequest, res.StatusCode)
			require.Equal(t, "bad_request", code)
			require.Equal(t, createMsg, msg)
			require.Equal(t, 0, requesterAudit(t, h, tk.ID))
		})
	}
}

// Closed and Resolved tickets change requester, and keep their status.
func TestChangeRequester_ClosedAndResolvedTicketsAllowed(t *testing.T) {
	ctx := context.Background()
	adminActor := ticket.Actor{UserID: nil, Role: user.RoleAdmin}
	staffActor := ticket.Actor{Role: user.RoleStaff}

	t.Run("closed, by an administrator", func(t *testing.T) {
		h, cleanup := newHarness(t)
		defer cleanup()
		tk := newStaffTicket(t, h)
		adminActor.UserID = &h.adminID
		require.NoError(t, h.ticketSvc.Close(ctx, tk.ID, adminActor))
		before := statusOf(t, h, tk.ID)
		target := changeAccount(t, h, "active")

		got := decodeChanged(t, h.doAsAdmin(t, http.MethodPut, requesterPath(tk.ID), map[string]any{"reporter_user_id": target.String()}))
		require.Equal(t, target, *got.ReporterUserID)
		require.Equal(t, before, statusOf(t, h, tk.ID), "the status does not move")
	})

	t.Run("resolved, by staff", func(t *testing.T) {
		h, cleanup := newHarness(t)
		defer cleanup()
		tk := newStaffTicket(t, h)
		staffActor.UserID = &h.staffID
		_, err := h.ticketSvc.Resolve(ctx, tk.ID, "done", staffActor)
		require.NoError(t, err)
		before := statusOf(t, h, tk.ID)
		target := changeAccount(t, h, "active")

		got := decodeChanged(t, h.doSession(t, h.session(t, asStaff), http.MethodPut, requesterPath(tk.ID),
			map[string]any{"reporter_user_id": target.String()}))
		require.Equal(t, target, *got.ReporterUserID)
		require.Equal(t, before, statusOf(t, h, tk.ID))
	})
}

// Naming the current requester writes nothing and audits nothing.
func TestChangeRequester_RepeatIsANoOp(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	staff := h.session(t, asStaff)
	tk := newStaffTicket(t, h)
	target := changeAccount(t, h, "active")
	body := map[string]any{"reporter_user_id": target.String()}

	decodeChanged(t, h.doSession(t, staff, http.MethodPut, requesterPath(tk.ID), body))
	require.Equal(t, 1, requesterAudit(t, h, tk.ID))
	decodeChanged(t, h.doSession(t, staff, http.MethodPut, requesterPath(tk.ID), body))
	got := decodeChanged(t, h.doSession(t, staff, http.MethodPut, requesterPath(tk.ID), body))
	require.Equal(t, target, *got.ReporterUserID)
	require.Equal(t, 1, requesterAudit(t, h, tk.ID), "two repeats add no entry")
}

// A typed address spends one of the actor's on-behalf units, whether or not it
// has an account, on the same budget as create: one create by address and 39
// changes make 40, and the next is a 429 that says when to come back. A repeat
// of the current requester's address changes nothing and still spends. A picked
// user spends none.
func TestChangeRequester_TypedAddressSpendsOnBehalfUnit(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	staff := h.session(t, asStaff)
	tk := newStaffTicket(t, h)
	target := changeAccount(t, h, "active")
	picked := map[string]any{"reporter_user_id": target.String()}

	for i := 0; i < 10; i++ {
		decodeChanged(t, h.doSession(t, staff, http.MethodPut, requesterPath(tk.ID), picked))
	}

	created := decodeTicket(t, h.postOnBehalf(t, "staff", map[string]any{"reporter_email": "bucket-create@example.test", "guest_name": "Ada"}))
	require.Nil(t, created.ReporterUserID, "unit 1: a create by address")

	const accountAddr = "bucket-account@test.local"
	_, err := h.userSvc.Create(ctx, user.CreateUserInput{Email: accountAddr, DisplayName: "Bucket", Role: user.RoleUser})
	require.NoError(t, err)
	for i := 0; i < onBehalfMailBudget-1; i++ {
		body := map[string]any{"reporter_email": fmt.Sprintf("walk-in-%d@example.test", i), "guest_name": "Ada"}
		if i < 2 {
			// unit 2: an address with an account; unit 3: the same address again, a no-op that still spends
			body = map[string]any{"reporter_email": accountAddr, "guest_name": "Ignored"}
		}
		res := h.doSession(t, staff, http.MethodPut, requesterPath(tk.ID), body)
		require.Equal(t, http.StatusOK, res.StatusCode, "unit %d: %s", i+2, readBody(t, res))
		res.Body.Close()
	}
	before := requesterAudit(t, h, tk.ID)
	res := h.doSession(t, staff, http.MethodPut, requesterPath(tk.ID),
		map[string]any{"reporter_email": "walk-in-over@example.test", "guest_name": "Ada"})
	body := readBody(t, res)
	require.Equal(t, http.StatusTooManyRequests, res.StatusCode, body)
	require.Contains(t, body, "rate_limited")
	wait, err := strconv.Atoi(res.Header.Get("Retry-After"))
	require.NoError(t, err, "a 429 says when to come back")
	require.GreaterOrEqual(t, wait, 1)
	require.LessOrEqual(t, wait, 3600)
	require.Equal(t, before, requesterAudit(t, h, tk.ID), "the refused change wrote nothing")

	decodeChanged(t, h.doSession(t, staff, http.MethodPut, requesterPath(tk.ID), picked))
}

// The old guest link stops working once the requester is an account, and once
// it is another address, open or Closed ticket alike.
func TestChangeRequester_OldGuestLinkIsDead(t *testing.T) {
	for _, closed := range []bool{false, true} {
		t.Run(fmt.Sprintf("closed=%v", closed), func(t *testing.T) {
			h, cleanup := newHarness(t)
			defer cleanup()
			enableGuests(t, h)
			tk, token := seedGuestTicketFor(t, h, "old-link@test.local")
			if closed {
				closeGuestTicket(t, h, tk)
			}
			res := h.doGuest(t, http.MethodGet, "/api/v1/guest/ticket", token, nil)
			res.Body.Close()
			require.Equal(t, http.StatusOK, res.StatusCode, "precondition: the link opens the ticket")

			target := changeAccount(t, h, "active")
			decodeChanged(t, h.doSession(t, h.session(t, asStaff), http.MethodPut, requesterPath(tk.ID),
				map[string]any{"reporter_user_id": target.String()}))

			res = h.doGuest(t, http.MethodGet, "/api/v1/guest/ticket", token, nil)
			res.Body.Close()
			require.Equal(t, http.StatusNotFound, res.StatusCode, "the old link is dead")
		})
	}
}

// Guest submission off does not stop a change: it mails nothing, so there is
// no dead link to prevent (design 857, section 2). Email is on here, which is
// the case where the switch decides a create: the create is refused, the change
// is not.
func TestChangeRequester_GuestSubmissionOffStillAllowed(t *testing.T) {
	h, cleanup := newHarnessCfg(t, 0, "", emailOn)
	defer cleanup()
	require.NoError(t, h.adminSvc.SetBool(context.Background(), admin.KeyGuestSubmissionEnabled, false))
	tk := newStaffTicket(t, h)

	createRes := h.postOnBehalf(t, "staff", map[string]any{"reporter_email": "walk-in-off@example.test", "guest_name": "Ada"})
	createBody := readBody(t, createRes)
	require.Equal(t, http.StatusBadRequest, createRes.StatusCode, createBody)
	require.Contains(t, createBody, "guest_submission_required", "the create is refused by the switch")

	got := decodeChanged(t, h.doSession(t, h.session(t, asStaff), http.MethodPut, requesterPath(tk.ID),
		map[string]any{"reporter_email": "walk-in-off@example.test", "guest_name": "Ada"}))
	require.Nil(t, got.ReporterUserID)
	require.NotNil(t, got.GuestEmail)
	require.Equal(t, "walk-in-off@example.test", *got.GuestEmail)
	require.Equal(t, "Ada", got.GuestName)
}

// A copy recipient who becomes the requester is removed from the copies in the
// same change, whether the change names the account or types its address (which
// belongs to that account, so it is that account).
func TestChangeRequester_CopyOfNewRequesterIsRemoved(t *testing.T) {
	cases := map[string]func(acct user.User, addr string) map[string]any{
		"picked id": func(acct user.User, _ string) map[string]any {
			return map[string]any{"reporter_user_id": acct.ID.String()}
		},
		"typed address": func(_ user.User, addr string) map[string]any {
			return map[string]any{"reporter_email": addr, "guest_name": "Copy"}
		},
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			h, cleanup := newHarness(t)
			defer cleanup()
			ctx := context.Background()
			const addr = "copy-new-requester@test.local"
			tk, acct, _ := convertedCCLink(t, h, addr)
			require.Len(t, mustListCCs(t, h, tk), 1, "precondition: the copy is on the ticket")

			got := decodeChanged(t, h.doSession(t, h.session(t, asAdmin), http.MethodPut, requesterPath(tk),
				body(acct, addr)))
			require.NotNil(t, got.ReporterUserID)
			require.Equal(t, acct.ID, *got.ReporterUserID)

			require.Empty(t, mustListCCs(t, h, tk), "the new requester is no longer a copy")
			require.Equal(t, 1, requesterAudit(t, h, tk))
			entries, err := h.auditStore.ListByEntity(ctx, "ticket", tk, 100, 0)
			require.NoError(t, err)
			found := false
			for _, e := range entries {
				if e.Action == "cc_removed" {
					found = true
				}
			}
			require.True(t, found, "the copy's removal is audited")
		})
	}
}

func mustListCCs(t *testing.T, h *harness, id uuid.UUID) []ticket.CCRecord {
	t.Helper()
	rows, err := h.ticketStore.ListCCs(context.Background(), id)
	require.NoError(t, err)
	return rows
}

// The change is in the ticket's audit feed. An administrator sees the diff, which
// carries ids and kinds only, never an address or a name; staff in reach see the
// entry, and by default no diff.
func TestChangeRequester_AuditFeedShowsTheEntry(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	tk := newStaffTicket(t, h)
	target := changeAccount(t, h, "active")
	decodeChanged(t, h.doSession(t, h.session(t, asAdmin), http.MethodPut, requesterPath(tk.ID),
		map[string]any{"reporter_email": "audit-guest@example.test", "guest_name": "Ada"}))
	decodeChanged(t, h.doSession(t, h.session(t, asAdmin), http.MethodPut, requesterPath(tk.ID),
		map[string]any{"reporter_user_id": target.String()}))

	var adminEntries []auditEntryView
	require.NoError(t, json.NewDecoder(h.doSession(t, h.session(t, asAdmin), http.MethodGet,
		fmt.Sprintf("/api/v1/tickets/%s/audit", tk.ID), nil).Body).Decode(&adminEntries))
	changes := requesterChanges(adminEntries)
	require.Len(t, changes, 2)
	require.Equal(t, "Admin", changes[1].ActorName)
	require.Equal(t, []string{"notified", "reporter_user_id", "requester_kind"}, sortedKeys(changes[1].After))
	require.Equal(t, "account", changes[1].After["requester_kind"])
	require.Equal(t, "guest", changes[1].Before["requester_kind"], "the second change is from the guest")
	require.Equal(t, []string{"reporter_user_id", "requester_kind"}, sortedKeys(changes[0].Before))
	require.Equal(t, h.userID.String(), changes[0].Before["reporter_user_id"], "the requester is an id in the diff, so the default mask has no name to show")
	require.NotContains(t, fmt.Sprint(changes), "audit-guest@example.test", "no address in the feed")
	require.NotContains(t, fmt.Sprint(changes), "Ada", "no name in the feed")

	var staffEntries []auditEntryView
	require.NoError(t, json.NewDecoder(h.doSession(t, h.session(t, asStaff), http.MethodGet,
		fmt.Sprintf("/api/v1/tickets/%s/audit", tk.ID), nil).Body).Decode(&staffEntries))
	staffChanges := requesterChanges(staffEntries)
	require.Len(t, staffChanges, 2, "staff in reach see the entries")
	require.Nil(t, staffChanges[1].After, "by default staff see no diff")
}

type auditEntryView struct {
	Action    string         `json:"action"`
	ActorName string         `json:"actor_name"`
	Before    map[string]any `json:"before"`
	After     map[string]any `json:"after"`
}

func requesterChanges(es []auditEntryView) []auditEntryView {
	var out []auditEntryView
	for _, e := range es {
		if e.Action == ticket.AuditActionRequesterChanged {
			out = append(out, e)
		}
	}
	return out
}

func sortedKeys(m map[string]any) []string {
	var ks []string
	for k := range m {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return ks
}

// Old requester loses the ticket on the next request; the new one gains it.
func TestChangeRequester_OldRequesterLosesNewGains(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	tk := newStaffTicket(t, h)
	newOwner := changeAccount(t, h, "active")
	oldSess := h.session(t, asReporter)
	path := "/api/v1/tickets/" + tk.ID.String()
	require.Equal(t, http.StatusOK, status(t, h.doSession(t, oldSess, http.MethodGet, path, nil)), "precondition")

	decodeChanged(t, h.doSession(t, h.session(t, asStaff), http.MethodPut, requesterPath(tk.ID),
		map[string]any{"reporter_user_id": newOwner.String()}))

	require.Equal(t, http.StatusNotFound, status(t, h.doSession(t, oldSess, http.MethodGet, path, nil)), "the old requester loses it")
	newSess := h.sessionCookieFor(t, auth.SessionData{UserID: newOwner, Role: user.RoleUser, MFAPassed: true})
	require.Equal(t, http.StatusOK, status(t, h.doSession(t, newSess, http.MethodGet, path, nil)), "the new requester gains it")
}

// A scoped staff member who moves a ticket they hold only as its requester off
// themselves is answered 200 for that change, and 404 on the next request.
func TestChangeRequester_ScopedStaffMovingItOffThemselvesLosesIt(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	enableScope(t, h)
	tk := ticketFor(t, h, "Reported by me", h.staffID)
	staff := h.session(t, asStaff)
	path := "/api/v1/tickets/" + tk.ID.String()
	require.Equal(t, http.StatusOK, status(t, h.doSession(t, staff, http.MethodGet, path, nil)), "precondition: in reach as requester")
	target := changeAccount(t, h, "active")

	decodeChanged(t, h.doSession(t, staff, http.MethodPut, requesterPath(tk.ID),
		map[string]any{"reporter_user_id": target.String()}))
	require.Equal(t, http.StatusNotFound, status(t, h.doSession(t, staff, http.MethodGet, path, nil)))
}

// No self-exemption on a change: an OAuth client that names its own service user
// is refused as an ineligible account, and the service user's own address, typed,
// is a guest like any other address.
func TestChangeRequester_NoSelfExemption(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	resp := h.createCredential(t, "/api/v1/admin/oauth-clients", map[string]any{"name": "self-naming", "scopes": []string{"tickets:write"}})
	require.Equal(t, http.StatusCreated, resp.StatusCode)
	var client struct {
		ClientID     string    `json:"client_id"`
		ClientSecret string    `json:"client_secret"`
		UserID       uuid.UUID `json:"user_id"`
	}
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&client))
	bearer := h.oauthToken(t, client.ClientID, client.ClientSecret)
	tk := newStaffTicket(t, h)
	path := requesterPath(tk.ID)

	res := bearerPut(t, h, bearer, http.MethodPut, path, map[string]any{"reporter_user_id": client.UserID.String()})
	code, msg := errorOf(t, res)
	require.Equal(t, http.StatusBadRequest, res.StatusCode)
	require.Equal(t, "bad_request", code)
	require.Equal(t, "reporter_user_id is not an account a ticket can be filed for", msg)

	var email string
	require.NoError(t, h.tx.QueryRow(`SELECT email FROM users WHERE id = $1`, client.UserID).Scan(&email))
	got := decodeChanged(t, bearerPut(t, h, bearer, http.MethodPut, path,
		map[string]any{"reporter_email": email, "guest_name": "Bot"}))
	require.Nil(t, got.ReporterUserID, "the service user's own address is no account the picker offers")
	require.NotNil(t, got.GuestEmail)
	require.Equal(t, strings.ToLower(email), *got.GuestEmail)
}

// emailRows counts the email rows queued on the outbox.
func emailRows(t *testing.T, h *harness) int {
	t.Helper()
	var n int
	require.NoError(t, h.tx.QueryRow(`SELECT count(*) FROM notification_outbox WHERE channel = 'email'`).Scan(&n))
	return n
}

// useOutbox routes the email channel through the real outbox, as the server does.
func useOutbox(h *harness) {
	h.dispatcher.outbox = notify.NewOutboxDispatcher(outboxstore.New(h.q), []string{"email"}, nil)
}

// #1124: with notify_new_requester the new requester's mail is queued as one
// email row, in the change's own transaction. Unticked, nothing is queued.
func TestChangeRequester_NotifyQueuesOneEmailRow(t *testing.T) {
	h, cleanup := newHarnessCfg(t, 0, "", emailOn)
	defer cleanup()
	useOutbox(h)
	tk := newStaffTicket(t, h)
	target, other := changeAccount(t, h, "active"), changeAccount(t, h, "active")

	before := emailRows(t, h)
	res := h.doSession(t, h.session(t, asStaff), http.MethodPut, requesterPath(tk.ID),
		map[string]any{"reporter_user_id": target.String(), "notify_new_requester": true})
	body := readBody(t, res)
	require.Equal(t, http.StatusOK, res.StatusCode, body)
	require.NotContains(t, body, "warnings", "the mail is on its way: nothing to warn of")
	require.Equal(t, before+1, emailRows(t, h), "one mail, queued with the change")

	before = emailRows(t, h)
	decodeChanged(t, h.doSession(t, h.session(t, asStaff), http.MethodPut, requesterPath(tk.ID),
		map[string]any{"reporter_user_id": other.String()}))
	require.Equal(t, before, emailRows(t, h), "an unticked change queues nothing")
}

// With email off the change happens, nothing is queued, and the answer says the
// mail was not sent.
func TestChangeRequester_NotifyWithEmailOffWarns(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	useOutbox(h)
	tk := newStaffTicket(t, h)
	target := changeAccount(t, h, "active")

	before := emailRows(t, h)
	res := h.doSession(t, h.session(t, asStaff), http.MethodPut, requesterPath(tk.ID),
		map[string]any{"reporter_user_id": target.String(), "notify_new_requester": true})
	body := readBody(t, res)
	require.Equal(t, http.StatusOK, res.StatusCode, body)
	require.Contains(t, body, target.String(), "the change happened")
	require.Contains(t, body, `"field":"notify_new_requester"`)
	require.Contains(t, body, `"reason":"notify_not_sent"`)
	require.Equal(t, before, emailRows(t, h), "nothing is queued with email off")
	require.Equal(t, 1, requesterAudit(t, h, tk.ID))
	require.Equal(t, false, lastRequesterChange(t, h, tk.ID).After["notified"], "the audit entry says no mail was queued")
}

// A guest's link answers 404 while guest submission is off, so a guest is not
// mailed then, and the answer warns. An account is still mailed.
func TestChangeRequester_NotifyGuestWithSubmissionOffWarns(t *testing.T) {
	h, cleanup := newHarnessCfg(t, 0, "", emailOn)
	defer cleanup()
	useOutbox(h)
	require.NoError(t, h.adminSvc.SetBool(context.Background(), admin.KeyGuestSubmissionEnabled, false))
	tk := newStaffTicket(t, h)

	before := emailRows(t, h)
	res := h.doSession(t, h.session(t, asStaff), http.MethodPut, requesterPath(tk.ID),
		map[string]any{"reporter_email": "walk-in-notify@example.test", "guest_name": "Ada", "notify_new_requester": true})
	body := readBody(t, res)
	require.Equal(t, http.StatusOK, res.StatusCode, body)
	require.Contains(t, body, `"reason":"notify_not_sent"`)
	require.Equal(t, before, emailRows(t, h), "no guest link is mailed while guest submission is off")
	require.Equal(t, false, lastRequesterChange(t, h, tk.ID).After["notified"], "the audit entry says no mail was queued")

	target := changeAccount(t, h, "active")
	before = emailRows(t, h)
	res = h.doSession(t, h.session(t, asStaff), http.MethodPut, requesterPath(tk.ID),
		map[string]any{"reporter_user_id": target.String(), "notify_new_requester": true})
	body = readBody(t, res)
	require.Equal(t, http.StatusOK, res.StatusCode, body)
	require.NotContains(t, body, "warnings")
	require.Equal(t, before+1, emailRows(t, h), "an account is mailed whatever the guest switch says")
}

// GET /api/v1/site says whether the instance can mail, so the dialog knows
// whether to offer the box. Public, like the other switches.
func TestSite_CarriesEmailEnabled(t *testing.T) {
	for _, tc := range []struct {
		name string
		on   bool
	}{{"email off", false}, {"email on", true}} {
		t.Run(tc.name, func(t *testing.T) {
			var h *harness
			var cleanup func()
			if tc.on {
				h, cleanup = newHarnessCfg(t, 0, "", emailOn)
			} else {
				h, cleanup = newHarness(t)
			}
			defer cleanup()
			var site map[string]any
			decodeJSON(t, h.doUnauth(t, http.MethodGet, "/api/v1/site", nil), &site)
			require.Equal(t, tc.on, site["email_enabled"])
		})
	}
}

// lastRequesterChange is the newest requester change in the ticket's audit feed,
// as an admin reads it.
func lastRequesterChange(t *testing.T, h *harness, id uuid.UUID) auditEntryView {
	t.Helper()
	var entries []auditEntryView
	require.NoError(t, json.NewDecoder(h.doSession(t, h.session(t, asAdmin), http.MethodGet,
		fmt.Sprintf("/api/v1/tickets/%s/audit", id), nil).Body).Decode(&entries))
	changes := requesterChanges(entries)
	require.NotEmpty(t, changes)
	return changes[len(changes)-1]
}

// requesterChangedEvents are the ticket.requester_changed events the dispatcher
// was handed, in record mode.
func requesterChangedEvents(h *harness) []notification.Event {
	var out []notification.Event
	for _, ev := range h.dispatcher.queued {
		if ev.Type == notification.EventTicketRequesterChanged {
			out = append(out, ev)
		}
	}
	return out
}

// A ticked change queues the event, and the worker's send step mints the guest
// its link: the new link opens the ticket and the old one is dead. Unticked, no
// link is minted at all (#1124).
func TestChangeRequester_NotifyMintsAGuestLinkOnlyWhenTicked(t *testing.T) {
	h, cleanup := newHarnessCfg(t, 0, "", emailOn)
	defer cleanup()
	enableGuests(t, h)
	ctx := context.Background()
	tk, oldToken := seedGuestTicketFor(t, h, "old-link-1124@test.local")
	h.dispatcher.record = true
	staff := h.session(t, asStaff)

	// Unticked: nothing is queued, and no link exists for the new guest.
	decodeChanged(t, h.doSession(t, staff, http.MethodPut, requesterPath(tk.ID),
		map[string]any{"reporter_email": "mid-1124@example.test", "guest_name": "Mid"}))
	require.Empty(t, h.dispatcher.queued, "an unticked change queues nothing at all")
	var links int
	require.NoError(t, h.tx.QueryRow(`SELECT count(*) FROM guest_access_tokens WHERE ticket_id = $1`, tk.ID).Scan(&links))
	require.Equal(t, 0, links, "no link is minted by an unticked change")

	// Ticked: one event, no raw token in it, and no link minted in the change.
	decodeChanged(t, h.doSession(t, staff, http.MethodPut, requesterPath(tk.ID),
		map[string]any{"reporter_email": "new-1124@example.test", "guest_name": "New", "notify_new_requester": true}))
	require.Len(t, h.dispatcher.queued, 1, "one event and no other")
	evs := requesterChangedEvents(h)
	require.Len(t, evs, 1)
	ev := evs[0]
	require.True(t, ev.GuestLink)
	require.Empty(t, ev.GuestToken, "no raw token is queued")
	require.Equal(t, "new-1124@example.test", ev.Recipient)
	require.NoError(t, h.tx.QueryRow(`SELECT count(*) FROM guest_access_tokens WHERE ticket_id = $1`, tk.ID).Scan(&links))
	require.Equal(t, 0, links, "the link is not minted in the change")

	// The send step, as the worker runs it, mints the link.
	sent, ok, err := h.srv.PrepareGuestLink(ctx, ev)
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, "new-1124@example.test", sent.Recipient)
	res := h.doGuest(t, http.MethodGet, "/api/v1/guest/ticket", sent.GuestToken, nil)
	res.Body.Close()
	require.Equal(t, http.StatusOK, res.StatusCode, "the new link opens the ticket")
	res = h.doGuest(t, http.MethodGet, "/api/v1/guest/ticket", oldToken, nil)
	res.Body.Close()
	require.Equal(t, http.StatusNotFound, res.StatusCode, "the old link is dead")
}

// A ticked typed change costs one on-behalf unit, as an unticked one does, and
// the send charges no budget of its own (#1124). The design's no-second-unit rule.
func TestChangeRequester_NotifySpendsNoSecondUnit(t *testing.T) {
	h, cleanup := newHarnessCfg(t, 0, "", emailOn)
	defer cleanup()
	enableGuests(t, h)
	ctx := context.Background()
	h.dispatcher.record = true
	staff := h.session(t, asStaff)
	tk := newStaffTicket(t, h)

	for i := 0; i < onBehalfMailBudget; i++ {
		res := h.doSession(t, staff, http.MethodPut, requesterPath(tk.ID),
			map[string]any{"reporter_email": fmt.Sprintf("unit-%d@example.test", i), "guest_name": "Ada", "notify_new_requester": true})
		body := readBody(t, res)
		require.Equal(t, http.StatusOK, res.StatusCode, "unit %d: %s", i+1, body)
	}
	require.Len(t, requesterChangedEvents(h), onBehalfMailBudget)
	res := h.doSession(t, staff, http.MethodPut, requesterPath(tk.ID),
		map[string]any{"reporter_email": "unit-over@example.test", "guest_name": "Ada", "notify_new_requester": true})
	body := readBody(t, res)
	require.Equal(t, http.StatusTooManyRequests, res.StatusCode, body)

	// The send charges nothing per recipient: the same mail can be prepared more
	// often than the per-address budget would allow.
	last := requesterChangedEvents(h)[onBehalfMailBudget-1]
	for i := 0; i < 12; i++ {
		_, ok, err := h.srv.PrepareGuestLink(ctx, last)
		require.NoError(t, err)
		require.True(t, ok, "send %d", i+1)
	}
}

// The actor moving a ticket to themselves, ticked, mails nobody and has no
// warning (#1124): the rule is about the person, not the box.
func TestChangeRequester_ActorIsNotMailed(t *testing.T) {
	h, cleanup := newHarnessCfg(t, 0, "", emailOn)
	defer cleanup()
	h.dispatcher.record = true
	tk := newStaffTicket(t, h)
	target := changeAccount(t, h, "active")
	decodeChanged(t, h.doSession(t, h.session(t, asStaff), http.MethodPut, requesterPath(tk.ID),
		map[string]any{"reporter_user_id": target.String()}))
	h.dispatcher.queued = nil

	res := h.doSession(t, h.session(t, asStaff), http.MethodPut, requesterPath(tk.ID),
		map[string]any{"reporter_user_id": h.staffID.String(), "notify_new_requester": true})
	body := readBody(t, res)
	require.Equal(t, http.StatusOK, res.StatusCode, body)
	require.Empty(t, requesterChangedEvents(h), "the actor is not mailed about their own action")
	require.NotContains(t, body, "warnings")
}

// A ticked repeat of the same change mails nobody and writes nothing (#1124).
func TestChangeRequester_TickedRepeatMailsNobody(t *testing.T) {
	h, cleanup := newHarnessCfg(t, 0, "", emailOn)
	defer cleanup()
	h.dispatcher.record = true
	staff := h.session(t, asStaff)
	tk := newStaffTicket(t, h)
	target := changeAccount(t, h, "active")
	body := map[string]any{"reporter_user_id": target.String(), "notify_new_requester": true}
	decodeChanged(t, h.doSession(t, staff, http.MethodPut, requesterPath(tk.ID), body))
	require.Len(t, requesterChangedEvents(h), 1)
	audits := requesterAudit(t, h, tk.ID)

	for i := 0; i < 3; i++ {
		decodeChanged(t, h.doSession(t, staff, http.MethodPut, requesterPath(tk.ID), body))
	}
	require.Len(t, requesterChangedEvents(h), 1, "a repeat mails nobody")
	require.Equal(t, audits, requesterAudit(t, h, tk.ID), "a repeat is not audited")
}
