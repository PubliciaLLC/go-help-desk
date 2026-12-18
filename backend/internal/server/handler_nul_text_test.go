package server_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/customfield"
)

// nulFixtureTicket files an open ticket through the staff API and returns its id.
func nulFixtureTicket(t *testing.T, h *harness) string {
	t.Helper()
	res := h.do(t, http.MethodPost, "/api/v1/tickets", map[string]any{
		"subject": "nul fixture", "description": "x", "category_id": h.catID.String(),
	})
	var created struct {
		ID string `json:"id"`
	}
	decodeJSON(t, res, &created)
	require.NotEmpty(t, created.ID)
	return created.ID
}

// Caller text with a NUL in a staff write is a 400 with no ERROR line. Each
// route used to fault in Postgres (SQLSTATE 22021 or 25P02) and answer a 500.
// Each subtest is one request, since a fault aborts the harness transaction.
func TestStaffWrites_ANULIsRefusedNotFaulted(t *testing.T) {
	cases := map[string]struct {
		method, path string
		body         map[string]any
	}{
		"resolve notes": {http.MethodPost, "/resolve", map[string]any{"notes": "a\x00b"}},
		"tag name":      {http.MethodPost, "/tags", map[string]any{"name": "ha\x00"}},
		"link resolution_notes": {http.MethodPost, "/links", map[string]any{
			"target_id": "", "link_type": "duplicate_of", "resolve_as_duplicate": true, "resolution_notes": "a\x00b",
		}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			h, cleanup := newHarness(t)
			defer cleanup()
			logs := captureSignInLog(t)
			src := nulFixtureTicket(t, h)
			if tc.path == "/links" {
				tc.body["target_id"] = nulFixtureTicket(t, h)
			}

			res := h.do(t, tc.method, "/api/v1/tickets/"+src+tc.path, tc.body)
			body := readAll(t, res)
			require.Equal(t, http.StatusBadRequest, res.StatusCode, string(body))
			require.Contains(t, string(body), `"bad_request"`)
			require.NotContains(t, string(body), "SQLSTATE")
			require.NotContains(t, logs.String(), "level=ERROR")
		})
	}
}

// A custom field value with a NUL, on a ticket the staff already hold: PUT
// refuses it with a 400 and writes nothing.
func TestPutCustomFields_ANULValueIs400(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	logs := captureSignInLog(t)
	notes := h.mkField(t, "Notes", customfield.FieldTypeText, nil, 2)
	h.attach(t, notes, customfield.CategoryScope, h.catID, 2)
	tk := h.holds(t, notes, "kept")

	res := h.do(t, http.MethodPut, "/api/v1/tickets/"+tk.ID.String()+"/custom-fields", map[string]string{notes.ID.String(): "a\x00b"})
	body := readAll(t, res)
	require.Equal(t, http.StatusBadRequest, res.StatusCode, string(body))
	require.NotContains(t, logs.String(), "level=ERROR")
	require.Equal(t, "kept", h.storedValues(t, tk.ID.String())[notes.ID.String()])
}

// On create, a staff value with a NUL is a 400 like the guest form's: nothing is
// filed, and there is no not_saved warning for it (the value never reaches a
// write). No error is logged.
func TestCreateTicket_ANULCustomValueIs400(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	logs := captureSignInLog(t)
	notes := h.mkField(t, "Notes", customfield.FieldTypeText, nil, 2)
	h.attach(t, notes, customfield.CategoryScope, h.catID, 2)
	before := ticketCount(t, h)

	code, body := h.postTicket(t, "staff", map[string]string{notes.ID.String(): "a\x00b"})
	require.Equal(t, http.StatusBadRequest, code, string(body))
	require.NotContains(t, string(body), "not_saved")
	require.Equal(t, before, ticketCount(t, h))
	require.NotContains(t, logs.String(), "level=ERROR")
}

// A guest form value with a NUL is a 400 (the form is ours, so a partial save is
// refused, as for any other bad value), files nothing, and logs no error.
func TestGuestCreate_ANULCustomValueIs400(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	logs := captureSignInLog(t)
	f := newGuestFixture(t, h)
	before := ticketCount(t, h)

	code, body := h.guestCreate(t, map[string]string{f.serial.ID.String(): "S\x00N"})
	require.Equal(t, http.StatusBadRequest, code, string(body))
	require.Equal(t, before, ticketCount(t, h))
	require.NotContains(t, logs.String(), "level=ERROR")
}
