package server_test

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"strconv"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// The refusals of a copy add, answered over HTTP (round 6, S2). The domain tests
// pin the sentinel each refusal returns; these pin what the wire gives: the
// status, the code, the field, the Retry-After of a 429, and for the four neutral
// refusals one body, byte for byte, whichever of the four reasons it is. A
// requester must not learn from the answer which reason it was.

// accountsFor makes an account for each address, so a requester may copy it.
func accountsFor(t *testing.T, h *harness, emails ...string) {
	t.Helper()
	for _, e := range emails {
		_, err := h.userSvc.Create(context.Background(), user.CreateUserInput{Email: e, DisplayName: e, Role: user.RoleUser})
		require.NoError(t, err)
	}
}

// ccRefusal is one refused add by a requester on a fresh ticket. before prepares
// the state the refusal needs and returns the addresses to add.
type ccRefusal struct {
	name    string
	before  func(t *testing.T, h *harness, tk ticketRef) []string
	status  int
	code    string
	field   string // the field the answer names; "" for none
	neutral bool   // one of the four neutral refusals: its body must match the others
	retry   bool   // a 429: the answer carries a Retry-After in whole seconds
}

// ticketRef is the ticket a row adds to, as the path names it.
type ticketRef = uuid.UUID

func ccFieldOf(v map[string]any) string {
	e, _ := v["error"].(map[string]any)
	f, _ := e["field"].(string)
	return f
}

func ccRefusalRows(t *testing.T) []ccRefusal {
	return []ccRefusal{
		{
			name: "opted out of this ticket",
			before: func(t *testing.T, h *harness, tk ticketRef) []string {
				require.NoError(t, h.ticketStore.AddCCOptOut(context.Background(), tk, "optedout@external.example"))
				return []string{"optedout@external.example"}
			},
			status: http.StatusUnprocessableEntity, code: "cc_address_unavailable", field: "emails[0]", neutral: true,
		},
		// "no account, requester side" and "a service account" are not rows any
		// more: in position Off a requester cannot copy at all (S6), and in the
		// copy-only position an address with no account is copied, by design.
		{
			name: "the address's day is used up",
			before: func(t *testing.T, h *harness, tk ticketRef) []string {
				// ticket_cc_new_per_address_per_day is 3 by default: three requester
				// copies of an account's address on three other tickets use the day.
				accountsFor(t, h, "busy@test.local")
				for i := 0; i < 3; i++ {
					other := ticketFor(t, h, "Other copy "+strconv.Itoa(i), h.userID)
					res := ccRead(t, h.doAsUser(t, http.MethodPost, ccsPathOf(other.ID), map[string]any{"emails": []string{"busy@test.local"}}))
					require.Equal(t, http.StatusOK, res.status, string(res.raw))
				}
				return []string{"busy@test.local"}
			},
			status: http.StatusUnprocessableEntity, code: "cc_address_unavailable", field: "emails[0]", neutral: true,
		},
		{
			name: "the requester's own address",
			before: func(t *testing.T, h *harness, tk ticketRef) []string {
				me, err := h.userSvc.GetByID(context.Background(), h.userID)
				require.NoError(t, err)
				return []string{me.Email}
			},
			status: http.StatusConflict, code: "cc_is_requester", field: "emails[0]",
		},
		{
			name: "a malformed address",
			before: func(t *testing.T, h *harness, tk ticketRef) []string {
				return []string{"not an address"}
			},
			status: http.StatusBadRequest, code: "bad_request", field: "emails[0]",
		},
		{
			name: "the ticket's copy cap",
			before: func(t *testing.T, h *harness, tk ticketRef) []string {
				status, body := patchSettings(t, h, map[string]any{"ticket_cc_max_per_ticket": 1})
				require.Less(t, status, 300, body)
				accountsFor(t, h, "first@test.local", "second@test.local")
				first := ccRead(t, h.doAsUser(t, http.MethodPost, ccsPathOf(tk), map[string]any{"emails": []string{"first@test.local"}}))
				require.Equal(t, http.StatusOK, first.status, string(first.raw))
				return []string{"second@test.local"}
			},
			status: http.StatusConflict, code: "cc_limit",
		},
		{
			name: "the requester's hourly budget",
			before: func(t *testing.T, h *harness, tk ticketRef) []string {
				status, body := patchSettings(t, h, map[string]any{"ticket_cc_adds_per_hour": 1})
				require.Less(t, status, 300, body)
				accountsFor(t, h, "first@test.local", "second@test.local")
				first := ccRead(t, h.doAsUser(t, http.MethodPost, ccsPathOf(tk), map[string]any{"emails": []string{"first@test.local"}}))
				require.Equal(t, http.StatusOK, first.status, string(first.raw))
				return []string{"second@test.local"}
			},
			status: http.StatusTooManyRequests, code: "rate_limited", retry: true,
		},
	}
}

// TestCCAdd_RefusalsOverHTTP is the wire half of the anti-oracle rule: the neutral
// refusals answer the same status, code, field and body, and the other
// refusals answer their own code and field, through the real add route.
func TestCCAdd_RefusalsOverHTTP(t *testing.T) {
	if os.Getenv("TEST_DATABASE_URL") == "" {
		t.Skip("TEST_DATABASE_URL not set — skipping integration test")
	}
	rows := ccRefusalRows(t)
	wantNeutral := 0
	for _, row := range rows {
		if row.neutral {
			wantNeutral++
		}
	}
	require.Equal(t, 2, wantNeutral, "the table holds the two neutral refusals a requester can reach in copy-only")

	var neutral [][]byte
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			h, cleanup := newHarness(t)
			defer cleanup()
			setTicketCC(t, h, true)
			setGuestPosition(t, h, posCopyOnly)
			tk := ticketFor(t, h, "Copy refusal", h.userID)
			emails := row.before(t, h, tk.ID)

			res := h.doAsUser(t, http.MethodPost, ccsPathOf(tk.ID), map[string]any{"emails": emails})
			got := ccRead(t, res)
			require.Equal(t, row.status, got.status, string(got.raw))
			require.Equal(t, row.code, ccErrCode(got.v), string(got.raw))
			require.Equal(t, row.field, ccFieldOf(got.v), string(got.raw))
			if row.retry {
				secs, err := strconv.Atoi(res.Header.Get("Retry-After"))
				require.NoError(t, err, "a 429 says how long to wait in whole seconds")
				require.Positive(t, secs)
			}
			if row.neutral {
				neutral = append(neutral, got.raw)
			}
		})
	}
	// A -run filter that selects fewer than the four neutral rows has nothing to
	// compare; a failed row has already failed the run above.
	if len(neutral) != wantNeutral {
		return
	}
	for i := 1; i < len(neutral); i++ {
		require.Equal(t, string(neutral[0]), string(neutral[i]), "neutral refusal %d has the same body as the first", i)
	}
}

// A copy on create is answered as the add is, under the field cc[0]: the same
// neutral code, and a 422 that names the copy. The message differs by the add's
// "adding copies: " prefix only; both say the same thing.
func TestCCCreate_NeutralRefusalIsTheAddsAnswer(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	setTicketCC(t, h, true)
	setGuestPosition(t, h, posCopyOnly)
	// The address's day is used up on three other tickets: the neutral refusal
	// a requester reaches in copy-only (see TestCCAdd_RefusalsOverHTTP).
	accountsFor(t, h, "busy@test.local")
	for i := 0; i < 3; i++ {
		other := ticketFor(t, h, "Other copy "+strconv.Itoa(i), h.userID)
		res := ccRead(t, h.doAsUser(t, http.MethodPost, ccsPathOf(other.ID), map[string]any{"emails": []string{"busy@test.local"}}))
		require.Equal(t, http.StatusOK, res.status, string(res.raw))
	}
	tk := ticketFor(t, h, "Copy refusal", h.userID)

	add := ccRead(t, h.doAsUser(t, http.MethodPost, ccsPathOf(tk.ID), map[string]any{"emails": []string{"busy@test.local"}}))
	require.Equal(t, http.StatusUnprocessableEntity, add.status, string(add.raw))
	require.Equal(t, "cc_address_unavailable", ccErrCode(add.v))

	body := map[string]any{
		"subject": "Printer jammed", "description": "again", "category_id": h.catID,
		"cc": []string{"busy@test.local"},
	}
	created := ccRead(t, h.doAsUser(t, http.MethodPost, "/api/v1/tickets", body))
	require.Equal(t, http.StatusUnprocessableEntity, created.status, string(created.raw))
	require.Equal(t, "cc_address_unavailable", ccErrCode(created.v))
	require.Equal(t, "cc[0]", ccFieldOf(created.v))
}

// Staff copied an address with no account are told so: 422 cc_needs_account, not
// the neutral answer (staff may see that the address has no account).
func TestCCAdd_StaffNoAccountIsCCNeedsAccount(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	setTicketCC(t, h, true)
	tk := ticketFor(t, h, "Staff copy", h.userID)
	staff := verifiedSession(t, h, h.staffID, user.RoleStaff)

	res, raw := staff.send(t, http.MethodPost, ccsPathOf(tk.ID), map[string]any{"emails": []string{"stranger@external.example"}})
	require.Equal(t, http.StatusUnprocessableEntity, res.StatusCode, string(raw))
	var v map[string]any
	require.NoError(t, json.Unmarshal(raw, &v))
	require.Equal(t, "cc_needs_account", ccErrCode(v))
	require.Equal(t, "emails[0]", ccFieldOf(v))
}
