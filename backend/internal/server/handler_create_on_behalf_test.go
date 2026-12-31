package server_test

import (
	"context"
	"encoding/json"
	"net/http"
	"sort"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/notification"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
)

// #444: staff and administrators file a ticket on behalf of a requester, by
// picking an existing user (reporter_user_id) or typing an address
// (reporter_email). A typed address is filed exactly like a guest ticket. The
// person who filed is the actor; the requester is the reporter.

func (h *harness) postOnBehalf(t *testing.T, as string, extra map[string]any) *http.Response {
	t.Helper()
	body := map[string]any{"subject": "Phone-in", "description": "x", "category_id": h.catID.String()}
	for k, v := range extra {
		body[k] = v
	}
	switch as {
	case "staff":
		return h.do(t, http.MethodPost, "/api/v1/tickets", body)
	case "admin":
		return h.doAsAdmin(t, http.MethodPost, "/api/v1/tickets", body)
	case "user":
		return h.doAsUser(t, http.MethodPost, "/api/v1/tickets", body)
	}
	t.Fatalf("unknown caller %q", as)
	return nil
}

// createdAuditActor is the actor of the ticket's one "created" audit entry.
func createdAuditActor(t *testing.T, h *harness, id uuid.UUID) *uuid.UUID {
	t.Helper()
	entries, err := h.auditStore.ListByEntity(context.Background(), "ticket", id, 50, 0)
	require.NoError(t, err)
	var actors []*uuid.UUID
	for _, e := range entries {
		if e.Action == "created" {
			actors = append(actors, e.ActorID)
		}
	}
	require.Len(t, actors, 1, "exactly one created entry")
	return actors[0]
}

// ticketCount is how many tickets THIS test has written. It counts rows written
// by the harness transaction (xmin is the writing transaction's id), not what
// the API can see: the database is shared, and a test in another package or one
// that commits (ticket_concurrency, reputation_concurrency) puts tickets in the
// list for a moment, which made a count by listing flaky.
func ticketCount(t *testing.T, h *harness) int {
	t.Helper()
	var n int
	require.NoError(t, h.tx.QueryRowContext(context.Background(),
		`SELECT count(*) FROM tickets WHERE xmin::text = (txid_current() % 4294967296)::text`).Scan(&n))
	return n
}

func TestCreateTicket_OnBehalf_PickedUser(t *testing.T) {
	for _, caller := range []string{"staff", "admin"} {
		t.Run(caller, func(t *testing.T) {
			h, cleanup := newHarness(t)
			defer cleanup()
			filer := map[string]uuid.UUID{"staff": h.staffID, "admin": h.adminID}[caller]
			h.dispatcher.record = true

			tk := decodeTicket(t, h.postOnBehalf(t, caller, map[string]any{"reporter_user_id": h.userID.String()}))

			require.NotNil(t, tk.ReporterUserID)
			require.Equal(t, h.userID, *tk.ReporterUserID, "the picked user is the reporter")
			require.Nil(t, tk.GuestEmail)
			actor := createdAuditActor(t, h, tk.ID)
			require.NotNil(t, actor)
			require.Equal(t, filer, *actor, "the audit entry names who filed it, not who it is for")

			var created *notification.Event
			for i := range h.dispatcher.queued {
				if h.dispatcher.queued[i].Type == notification.EventTicketCreated {
					created = &h.dispatcher.queued[i]
				}
			}
			require.NotNil(t, created)
			require.NotNil(t, created.ActorID)
			require.Equal(t, filer, *created.ActorID, "and so does the event")
			require.False(t, created.GuestLink, "an account holder is not sent a guest link")
		})
	}
}

// A typed address with no account behind it is a guest ticket in every way
// that matters: the person is sent the guest link at that address, and the
// link works.
func TestCreateTicket_OnBehalf_TypedAddressIsAGuestTicket(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	require.NoError(t, h.adminSvc.SetBool(ctx, admin.KeyGuestSubmissionEnabled, true))
	h.dispatcher.record = true

	// Case and surrounding space are the guest rules' to normalise.
	tk := decodeTicket(t, h.postOnBehalf(t, "staff", map[string]any{
		"reporter_email": "  New.Person@Example.test ", "guest_name": " Ada ",
	}))

	require.Nil(t, tk.ReporterUserID, "no account, so no reporter user")
	require.NotNil(t, tk.GuestEmail)
	require.Equal(t, "new.person@example.test", *tk.GuestEmail)
	require.Equal(t, "Ada", tk.GuestName, "the guest form's optional name is kept, as on a guest ticket")
	actor := createdAuditActor(t, h, tk.ID)
	require.NotNil(t, actor)
	require.Equal(t, h.staffID, *actor)

	var created *notification.Event
	for i := range h.dispatcher.queued {
		if h.dispatcher.queued[i].Type == notification.EventTicketCreated {
			created = &h.dispatcher.queued[i]
		}
	}
	require.NotNil(t, created)
	require.True(t, created.GuestLink, "the created mail carries a guest link")
	require.Equal(t, "new.person@example.test", created.Recipient, "to the typed address")
	require.NotNil(t, created.ActorID)
	require.Equal(t, h.staffID, *created.ActorID)

	sent, ok, err := h.srv.PrepareGuestLink(ctx, *created)
	require.NoError(t, err)
	require.True(t, ok)
	read := h.doGuest(t, http.MethodGet, "/api/v1/guest/ticket", sent.GuestToken, nil)
	defer read.Body.Close()
	require.Equal(t, http.StatusOK, read.StatusCode, "the link opens the ticket")
}

// An address that belongs to an account files for that account: the person
// signs in to see it, and a second, guest identity for them would split their
// tickets in two.
func TestCreateTicket_OnBehalf_TypedAddressOfAnAccountFilesForTheAccount(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	h.dispatcher.record = true

	tk := decodeTicket(t, h.postOnBehalf(t, "staff", map[string]any{"reporter_email": "User@Test.local", "guest_name": "Ada"}))

	require.NotNil(t, tk.ReporterUserID)
	require.Equal(t, h.userID, *tk.ReporterUserID)
	require.Nil(t, tk.GuestEmail, "not a guest ticket")
	for _, ev := range h.dispatcher.queued {
		require.False(t, ev.GuestLink, "and no guest link is sent")
	}
	actor := createdAuditActor(t, h, tk.ID)
	require.NotNil(t, actor)
	require.Equal(t, h.staffID, *actor)
}

// Guest links are suspended while guest submission is off (#424), so with email
// on a ticket for an address with no account would be filed and its person sent
// a link that answers 404. It is refused instead, and nothing is written. An
// address that belongs to an account needs no link and is unaffected. (#858: with
// email off no link is mailed, so this refusal does not apply; see the matrix.)
func TestCreateTicket_OnBehalf_EmailOn_TypedAddressNeedsGuestSubmission(t *testing.T) {
	h, cleanup := newHarnessCfg(t, 0, "", emailOn)
	defer cleanup()
	require.NoError(t, h.adminSvc.SetBool(context.Background(), admin.KeyGuestSubmissionEnabled, false))
	before := ticketCount(t, h)

	res := h.postOnBehalf(t, "staff", map[string]any{"reporter_email": "nobody@example.test", "guest_name": "Ada"})
	body := readBody(t, res)
	require.Equal(t, http.StatusBadRequest, res.StatusCode, body)
	require.Contains(t, body, "guest_submission_required")
	require.Contains(t, body, "guest_submission_enabled")
	require.Equal(t, before, ticketCount(t, h), "nothing was filed")

	tk := decodeTicket(t, h.postOnBehalf(t, "staff", map[string]any{"reporter_email": "user@test.local", "guest_name": "Ada"}))
	require.NotNil(t, tk.ReporterUserID, "an account's address still works")
}

// A requester cannot file for anyone else, and is told so rather than having
// the field ignored.
func TestCreateTicket_OnBehalf_RequesterIsRefused(t *testing.T) {
	cases := []struct {
		name  string
		extra map[string]any
	}{
		{"another user", map[string]any{"reporter_user_id": uuid.NewString()}},
		{"an existing user", map[string]any{"reporter_user_id": "STAFF"}},
		{"themselves", map[string]any{"reporter_user_id": "SELF"}},
		{"a typed address", map[string]any{"reporter_email": "someone@example.test"}},
		{"their own address", map[string]any{"reporter_email": "user@test.local"}},
		{"an empty address", map[string]any{"reporter_email": ""}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h, cleanup := newHarness(t)
			defer cleanup()
			require.NoError(t, h.adminSvc.SetBool(context.Background(), admin.KeyGuestSubmissionEnabled, true))
			for k, v := range tc.extra {
				switch v {
				case "STAFF":
					tc.extra[k] = h.staffID.String()
				case "SELF":
					tc.extra[k] = h.userID.String()
				}
			}
			before := ticketCount(t, h)
			h.dispatcher.record = true

			res := h.postOnBehalf(t, "user", tc.extra)
			body := readBody(t, res)
			require.Equal(t, http.StatusForbidden, res.StatusCode, body)
			require.Contains(t, body, `"forbidden"`)
			require.Equal(t, before, ticketCount(t, h), "nothing was filed")
			require.Empty(t, h.dispatcher.queued, "and nobody was told")
		})
	}
}

func TestCreateTicket_OnBehalf_Refusals(t *testing.T) {
	cases := []struct {
		name  string
		extra func(h *harness) map[string]any
		want  string // a fragment of the message
	}{
		{"both fields", func(h *harness) map[string]any {
			return map[string]any{"reporter_user_id": h.userID.String(), "reporter_email": "user@test.local"}
		}, "only one of"},
		{"not an address", func(*harness) map[string]any {
			return map[string]any{"reporter_email": "not an address"}
		}, "reporter_email"},
		{"an empty address", func(*harness) map[string]any {
			return map[string]any{"reporter_email": ""}
		}, "reporter_email"},
		{"a display name in the address", func(*harness) map[string]any {
			return map[string]any{"reporter_email": "Eve <eve@example.test>"}
		}, "reporter_email"},
		{"an address that needs quotation marks", func(*harness) map[string]any {
			return map[string]any{"reporter_email": `"john doe"@example.test`}
		}, "reporter_email"},
		{"an id that is not a user", func(*harness) map[string]any {
			return map[string]any{"reporter_user_id": uuid.NewString()}
		}, "reporter_user_id is not an account a ticket can be filed for"},
		{"the nil id", func(*harness) map[string]any {
			return map[string]any{"reporter_user_id": uuid.Nil.String()}
		}, "reporter_user_id"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h, cleanup := newHarness(t)
			defer cleanup()
			require.NoError(t, h.adminSvc.SetBool(context.Background(), admin.KeyGuestSubmissionEnabled, true))
			before := ticketCount(t, h)

			res := h.postOnBehalf(t, "staff", tc.extra(h))
			body := readBody(t, res)
			require.Equal(t, http.StatusBadRequest, res.StatusCode, body)
			require.Contains(t, body, tc.want)
			require.Equal(t, before, ticketCount(t, h), "nothing was filed")
		})
	}

	t.Run("an id that is not a uuid", func(t *testing.T) {
		h, cleanup := newHarness(t)
		defer cleanup()
		res := h.postOnBehalf(t, "staff", map[string]any{"reporter_user_id": "not-a-uuid"})
		require.Equal(t, http.StatusBadRequest, res.StatusCode)
		res.Body.Close()
	})
}

// Neither field: the caller is the requester and the actor, as before.
func TestCreateTicket_OnBehalf_DefaultIsTheCaller(t *testing.T) {
	for _, caller := range []string{"staff", "admin", "user"} {
		t.Run(caller, func(t *testing.T) {
			h, cleanup := newHarness(t)
			defer cleanup()
			self := map[string]uuid.UUID{"staff": h.staffID, "admin": h.adminID, "user": h.userID}[caller]

			tk := decodeTicket(t, h.postOnBehalf(t, caller, nil))

			stored, err := h.ticketSvc.GetByID(context.Background(), tk.ID)
			require.NoError(t, err)
			require.NotNil(t, stored.ReporterUserID)
			require.Equal(t, self, *stored.ReporterUserID)
			actor := createdAuditActor(t, h, tk.ID)
			require.NotNil(t, actor)
			require.Equal(t, self, *actor)
		})
	}
}

// Filing for someone is the same write as any other create: a credential
// without tickets:write cannot do it, whoever owns it.
func TestCreateTicket_OnBehalf_NeedsTheTicketsWriteScope(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	readOnly := mintKey(t, h, []string{"tickets:read"})

	res := withKey(t, h, readOnly, http.MethodPost, "/api/v1/tickets", map[string]any{
		"subject": "x", "description": "d", "category_id": h.catID.String(), "reporter_user_id": h.userID.String(),
	})
	defer res.Body.Close()
	require.Equal(t, http.StatusForbidden, res.StatusCode)
}

// createdMail is the "We have received your ticket" event a create queued.
func createdMail(t *testing.T, h *harness) notification.Event {
	t.Helper()
	var got []notification.Event
	for _, ev := range h.dispatcher.queued {
		if ev.Type == notification.EventTicketCreated {
			got = append(got, ev)
		}
	}
	require.Len(t, got, 1, "one created event")
	return got[0]
}

// An existing user who is filed for hears of it with the ordinary mail, whether
// they were picked or their address was typed; a member of staff filing their
// own ticket is not mailed about it, as before.
func TestCreateTicket_OnBehalf_NotifiesTheAccountFiledFor(t *testing.T) {
	cases := []struct {
		name          string
		caller        string
		extra         func(h *harness) map[string]any
		wantRecipient string
	}{
		{"picked from the list", "staff", func(h *harness) map[string]any {
			return map[string]any{"reporter_user_id": h.userID.String()}
		}, "user@test.local"},
		{"picked from the list, by an administrator", "admin", func(h *harness) map[string]any {
			return map[string]any{"reporter_user_id": h.userID.String()}
		}, "user@test.local"},
		{"a typed address that matches an account", "staff", func(*harness) map[string]any {
			return map[string]any{"reporter_email": " User@Test.local ", "guest_name": "Ada"}
		}, "user@test.local"},
		{"staff file their own ticket", "staff", func(*harness) map[string]any { return nil }, ""},
		{"staff pick themselves", "staff", func(h *harness) map[string]any {
			return map[string]any{"reporter_user_id": h.staffID.String()}
		}, ""},
		{"a requester files their own ticket", "user", func(*harness) map[string]any { return nil }, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h, cleanup := newHarness(t)
			defer cleanup()
			h.dispatcher.record = true

			res := h.postOnBehalf(t, tc.caller, tc.extra(h))
			require.Equal(t, http.StatusCreated, res.StatusCode, readBody(t, res))

			ev := createdMail(t, h)
			require.Equal(t, tc.wantRecipient, ev.Recipient)
			require.False(t, ev.GuestLink, "an account holder signs in; no guest link")
		})
	}
}

// Exactly like the guest form: an address with no account behind it needs a
// name, a phone number is optional. An address that belongs to an account
// needs no name, because the account has one.
func TestCreateTicket_OnBehalf_TypedAddressNeedsAName(t *testing.T) {
	cases := []struct {
		name    string
		extra   map[string]any
		want    int
		wantMsg string
	}{
		{"no name", map[string]any{"reporter_email": "new@example.test"}, http.StatusBadRequest, "name is required"},
		{"a blank name", map[string]any{"reporter_email": "new@example.test", "guest_name": "  \t"}, http.StatusBadRequest, "name is required"},
		{"a name, no phone", map[string]any{"reporter_email": "new@example.test", "guest_name": "Ada"}, http.StatusCreated, ""},
		{"a name and a phone", map[string]any{"reporter_email": "new@example.test", "guest_name": "Ada", "guest_phone": "555-0100"}, http.StatusCreated, ""},
		// Required for every typed address (#290), so its absence says nothing
		// about whether the address has an account.
		{"an account's address, no name", map[string]any{"reporter_email": "user@test.local"}, http.StatusBadRequest, "name is required"},
		{"an account's address, with a name", map[string]any{"reporter_email": "user@test.local", "guest_name": "Ada"}, http.StatusCreated, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h, cleanup := newHarness(t)
			defer cleanup()
			require.NoError(t, h.adminSvc.SetBool(context.Background(), admin.KeyGuestSubmissionEnabled, true))
			before := ticketCount(t, h)

			res := h.postOnBehalf(t, "staff", tc.extra)
			body := readBody(t, res)
			require.Equal(t, tc.want, res.StatusCode, body)
			if tc.want == http.StatusBadRequest {
				require.Contains(t, body, tc.wantMsg)
				require.Equal(t, before, ticketCount(t, h), "nothing was filed")
			}
		})
	}
}

// A ticket staff file for someone, which routing then assigns, is ONE event
// whose created half names the member of staff who filed it and whose assigned
// half is marked as routing's. The webhook sender names nobody as the actor of
// ticket.assigned for such an event (ruling 17 of #506; pinned where the sender
// is, notify's TestOneDelivery_ARoutedCreateNamesNoActor...), so what this pins
// is that the real on-behalf create, through the handler and routing, hands it
// exactly that event and does not name the filer as the one who assigned.
func TestCreateTicket_OnBehalf_RoutedAssignmentIsMarkedAsRoutings(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	g, err := h.groupSvc.Create(ctx, "Routing target", "")
	require.NoError(t, err)
	require.NoError(t, h.adminSvc.SetString(ctx, admin.KeyAutoAssignGroupID, g.ID.String()))
	h.dispatcher.record = true

	tk := decodeTicket(t, h.postOnBehalf(t, "staff", map[string]any{"reporter_user_id": h.userID.String()}))
	require.NotNil(t, tk.AssigneeGroupID, "routing assigned it")

	ev := createdMail(t, h)
	require.Equal(t, []notification.EventType{notification.EventTicketCreated, notification.EventTicketAssigned}, ev.Kinds,
		"one event, told as created and as assigned")
	require.True(t, ev.RoutedAssignment, "the assignment is routing's, not the filer's")
	require.NotNil(t, ev.ActorID)
	require.Equal(t, h.staffID, *ev.ActorID, "the created half names who filed it")
}

// onBehalfHarness is the harness for a typed address: email configured or not.
// The default harness has no SMTP, so email is off unless the test turns it on.
func onBehalfHarness(t *testing.T, on bool) (*harness, func()) {
	t.Helper()
	if on {
		return newHarnessCfg(t, 0, "", emailOn)
	}
	return newHarness(t)
}

// onBehalfAnswer is the part of a created ticket's body the on-behalf rules
// are about.
type onBehalfAnswer struct {
	ReporterUserID *uuid.UUID       `json:"reporter_user_id"`
	GuestEmail     *string          `json:"guest_email"`
	Warnings       []ticket.Warning `json:"warnings"`
}

// #858: while email is off no link is mailed whatever guest_submission_enabled
// says, so the switch decides nothing and staff may file for an address with no
// account. While email is on the switch still decides: a link is mailed, and a
// link to a switch that is off would answer 404 (#424).
func TestCreateTicket_OnBehalf_GuestSwitchMatrix(t *testing.T) {
	cases := []struct {
		name     string
		emailOn  bool
		switchOn bool
	}{
		{"email off, switch off", false, false},
		{"email off, switch on", false, true},
		{"email on, switch off", true, false},
		{"email on, switch on", true, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h, cleanup := onBehalfHarness(t, tc.emailOn)
			defer cleanup()
			require.NoError(t, h.adminSvc.SetBool(context.Background(), admin.KeyGuestSubmissionEnabled, tc.switchOn))
			before := ticketCount(t, h)

			res := h.postOnBehalf(t, "staff", map[string]any{"reporter_email": "nobody@example.test", "guest_name": "Ada"})
			body := readBody(t, res)
			switch {
			case tc.emailOn && !tc.switchOn:
				require.Equal(t, http.StatusBadRequest, res.StatusCode, body)
				var e struct {
					Error struct {
						Code    string `json:"code"`
						Message string `json:"message"`
					} `json:"error"`
				}
				require.NoError(t, json.Unmarshal([]byte(body), &e), body)
				require.Equal(t, "guest_submission_required", e.Error.Code)
				require.Equal(t, "reporter_email has no account, and guest_submission_enabled is off, so the link mailed to it would not open the ticket: turn guest submission on, or file the ticket for an account", e.Error.Message)
				require.Equal(t, before, ticketCount(t, h), "nothing was filed")
			case !tc.emailOn:
				require.Equal(t, http.StatusCreated, res.StatusCode, body)
				var got onBehalfAnswer
				require.NoError(t, json.Unmarshal([]byte(body), &got), body)
				require.NotNil(t, got.GuestEmail, "a guest ticket")
				require.Equal(t, "nobody@example.test", *got.GuestEmail)
				require.Nil(t, got.ReporterUserID)
				require.Equal(t, []ticket.Warning{{Field: "reporter_email", Reason: "no_link_sent"}}, got.Warnings)
				require.Equal(t, before+1, ticketCount(t, h))
			default:
				require.Equal(t, http.StatusCreated, res.StatusCode, body)
				_, has := keysOfBody(t, []byte(body))["warnings"]
				require.False(t, has, "no warning when a link is mailed: %s", body)
			}
		})
	}
}

// With email off the switch is not read, so the answer does not depend on the
// order the settings were changed in: switch on and switch off give the same
// status, warnings and top-level keys.
func TestCreateTicket_OnBehalf_EmailOff_SwitchDoesNotChangeTheAnswer(t *testing.T) {
	answer := func(switchOn bool) (int, []ticket.Warning, []string) {
		h, cleanup := newHarness(t)
		defer cleanup()
		require.NoError(t, h.adminSvc.SetBool(context.Background(), admin.KeyGuestSubmissionEnabled, switchOn))
		res := h.postOnBehalf(t, "staff", map[string]any{"reporter_email": "nobody@example.test", "guest_name": "Ada"})
		body := readBody(t, res)
		var got onBehalfAnswer
		require.NoError(t, json.Unmarshal([]byte(body), &got), body)
		var keys []string
		for k := range keysOfBody(t, []byte(body)) {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		return res.StatusCode, got.Warnings, keys
	}
	offCode, offWarn, offKeys := answer(false)
	onCode, onWarn, onKeys := answer(true)
	require.Equal(t, http.StatusCreated, offCode)
	require.Equal(t, offCode, onCode)
	require.Equal(t, offWarn, onWarn)
	require.Equal(t, offKeys, onKeys)
}

// An address with an account needs no link, so with email off it files for the
// account with no warning, whatever the switch says.
func TestCreateTicket_OnBehalf_EmailOff_AccountAddressHasNoWarning(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	require.NoError(t, h.adminSvc.SetBool(context.Background(), admin.KeyGuestSubmissionEnabled, false))

	res := h.postOnBehalf(t, "staff", map[string]any{"reporter_email": "user@test.local", "guest_name": "Ada"})
	body := readBody(t, res)
	require.Equal(t, http.StatusCreated, res.StatusCode, body)
	var got onBehalfAnswer
	require.NoError(t, json.Unmarshal([]byte(body), &got), body)
	require.NotNil(t, got.ReporterUserID)
	require.Equal(t, h.userID, *got.ReporterUserID)
	_, has := keysOfBody(t, []byte(body))["warnings"]
	require.False(t, has, "no warning key: %s", body)
}

// Email off does not make filing free: the 40-an-hour budget is spent by every
// typed address, and the 41st is refused with Retry-After.
func TestCreateTicket_OnBehalf_EmailOff_StillSpendsTheBudget(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	require.NoError(t, h.adminSvc.SetBool(context.Background(), admin.KeyGuestSubmissionEnabled, false))

	for i := 0; i < onBehalfMailBudget; i++ {
		res := typedNew(t, h, "staff", i)
		require.Equal(t, http.StatusCreated, res.StatusCode, "filing %d: %s", i, readBody(t, res))
		res.Body.Close()
	}
	res := typedNew(t, h, "staff", onBehalfMailBudget)
	require.Equal(t, http.StatusTooManyRequests, res.StatusCode, readBody(t, res))
	require.NotEmpty(t, res.Header.Get("Retry-After"))
}

// #858: a replay answers the ticket the key made, and carries no warnings, the
// no_link_sent notice included, as every replay does.
func TestIdempotencyKey_ReplayOfANoLinkSentCreateHasNoWarnings(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	require.NoError(t, h.adminSvc.SetBool(context.Background(), admin.KeyGuestSubmissionEnabled, false))
	body := h.newTicketBody(map[string]any{"reporter_email": "nobody-keyed@example.test", "guest_name": "Ada"})

	first := h.keyed(t, h.asKey(h.apiKey), http.MethodPost, idemCreatePath, []string{"k"}, body)
	firstBody := readBody(t, first)
	require.Equal(t, http.StatusCreated, first.StatusCode, firstBody)
	_, has := keysOfBody(t, []byte(firstBody))["warnings"]
	require.True(t, has, "the filing warns: %s", firstBody)

	replay := h.keyed(t, h.asKey(h.apiKey), http.MethodPost, idemCreatePath, []string{"k"}, body)
	replayBody := readBody(t, replay)
	require.Equal(t, http.StatusCreated, replay.StatusCode, replayBody)
	require.Equal(t, "true", replay.Header.Get(idemReplayed))
	_, has = keysOfBody(t, []byte(replayBody))["warnings"]
	require.False(t, has, "a replay carries no warnings: %s", replayBody)
}
