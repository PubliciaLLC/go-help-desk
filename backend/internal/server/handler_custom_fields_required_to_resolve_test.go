package server_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/customfield"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
)

// Required to resolve (#603, B3) over HTTP and MCP. A person cannot move a ticket
// from an open status into Resolved or Closed while an active field whose place
// says so holds no value: 400 bad_request naming the fields, and nothing changes.
// A requester never moves a ticket there, so the refusal never reaches one.

type resolveFixture struct {
	cfViewFixture
	cause customfield.FieldDef // required to resolve at the category
	fix   customfield.FieldDef // required to resolve at the type
}

func newResolveFixture(t *testing.T, h *harness) resolveFixture {
	t.Helper()
	f := resolveFixture{cfViewFixture: newCFViewFixture(t, h)}
	f.cause = h.mkField(t, "Root cause GATE-NAME-4c2", customfield.FieldTypeText, nil, 9)
	f.fix = h.mkField(t, "Fix GATE-NAME-9d0", customfield.FieldTypeText, nil, 10)
	catPath := "/api/v1/admin/categories/" + f.tree.cat.String() + "/fields"
	typePath := "/api/v1/admin/categories/" + f.tree.cat.String() + "/types/" + f.tree.typ.String() + "/fields"
	code, body := h.cfKey(t, http.MethodPost, catPath, map[string]any{"field_def_id": f.cause.ID, "required_to_resolve": true})
	require.Equal(t, http.StatusCreated, code, string(body))
	code, body = h.cfKey(t, http.MethodPost, typePath, map[string]any{"field_def_id": f.fix.ID, "required_to_resolve": true})
	require.Equal(t, http.StatusCreated, code, string(body))
	return f
}

func (f resolveFixture) fill(t *testing.T, h *harness, d customfield.FieldDef, v string) {
	t.Helper()
	require.NoError(t, h.customFieldSvc.WriteValues(context.Background(), f.tk.ID, map[uuid.UUID]string{d.ID: v}))
}

func TestRequiredToResolve_REST(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	f := newResolveFixture(t, h)
	resolved := statusIDNamed(t, h, ticket.StatusNameResolved).String()
	closed := statusIDNamed(t, h, ticket.StatusNameClosed).String()
	inProgress := statusIDNamed(t, h, "In Progress").String()
	tkPath := "/api/v1/tickets/" + f.tk.ID.String()
	statusNow := func() string { return statusOf(t, h, f.tk.ID) }

	t.Run("POST resolve is refused, naming every missing field, and nothing changes", func(t *testing.T) {
		res := h.do(t, http.MethodPost, tkPath+"/resolve", map[string]any{"notes": "done"})
		b := readAll(t, res)
		require.Equal(t, http.StatusBadRequest, res.StatusCode, string(b))
		require.Equal(t, "bad_request", errCode(t, b))
		require.Contains(t, string(b), "GATE-NAME-4c2")
		require.Contains(t, string(b), "GATE-NAME-9d0")
		require.Contains(t, string(b), "required to resolve")
		require.Equal(t, ticket.StatusNameNew, statusNow())
	})

	t.Run("PATCH into Resolved is refused as a whole, an assignment in the same request not applied", func(t *testing.T) {
		res := h.do(t, http.MethodPatch, tkPath, map[string]any{"status_id": resolved, "assignee_user_id": h.staffID})
		b := readAll(t, res)
		require.Equal(t, http.StatusBadRequest, res.StatusCode, string(b))
		require.Contains(t, string(b), "GATE-NAME-4c2")
		got, err := h.ticketSvc.GetByID(context.Background(), f.tk.ID)
		require.NoError(t, err)
		require.Nil(t, got.AssigneeUserID, "the assignment in the same request was not applied")
		require.Equal(t, ticket.StatusNameNew, statusNow())
	})

	t.Run("an administrator moving it to Closed is held to it too", func(t *testing.T) {
		res := h.doAsAdmin(t, http.MethodPatch, tkPath, map[string]any{"status_id": closed})
		b := readAll(t, res)
		require.Equal(t, http.StatusBadRequest, res.StatusCode, string(b))
		require.Contains(t, string(b), "GATE-NAME-4c2")
	})

	t.Run("POST close by an administrator is held to it too, and nothing changes", func(t *testing.T) {
		res := h.doAsAdmin(t, http.MethodPost, tkPath+"/close", nil)
		b := readAll(t, res)
		require.Equal(t, http.StatusBadRequest, res.StatusCode, string(b))
		require.Equal(t, "bad_request", errCode(t, b))
		require.Contains(t, string(b), "GATE-NAME-4c2")
		require.Contains(t, string(b), "GATE-NAME-9d0")
		require.Equal(t, ticket.StatusNameNew, statusNow())
	})

	t.Run("a move between open statuses is not held to it", func(t *testing.T) {
		res := h.do(t, http.MethodPatch, tkPath, map[string]any{"status_id": inProgress})
		require.Equal(t, http.StatusOK, res.StatusCode, string(readAll(t, res)))
		require.Equal(t, "In Progress", statusNow())
	})

	t.Run("one missing is named alone, spaces are no value", func(t *testing.T) {
		f.fill(t, h, f.cause, "   ")
		f.fill(t, h, f.fix, "Replaced the dock")
		res := h.do(t, http.MethodPost, tkPath+"/resolve", map[string]any{"notes": "done"})
		b := readAll(t, res)
		require.Equal(t, http.StatusBadRequest, res.StatusCode, string(b))
		require.Contains(t, string(b), "GATE-NAME-4c2")
		require.NotContains(t, string(b), "GATE-NAME-9d0")
	})

	t.Run("once every field holds a value it resolves", func(t *testing.T) {
		f.fill(t, h, f.cause, "Bad firmware")
		res := h.do(t, http.MethodPost, tkPath+"/resolve", map[string]any{"notes": "done"})
		require.Equal(t, http.StatusOK, res.StatusCode, string(readAll(t, res)))
		require.Equal(t, ticket.StatusNameResolved, statusNow())
	})

	t.Run("a resolved ticket goes on to Closed: it was resolved", func(t *testing.T) {
		require.NoError(t, h.customFieldSvc.WriteValues(context.Background(), f.tk.ID, map[uuid.UUID]string{f.cause.ID: ""}))
		res := h.doAsAdmin(t, http.MethodPatch, tkPath, map[string]any{"status_id": closed})
		require.Equal(t, http.StatusOK, res.StatusCode, string(readAll(t, res)))
	})
}

func TestRequiredToResolve_CloseOfAResolvedTicketIsNotHeldToIt(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	g := newResolveFixture(t, h)
	g.fill(t, h, g.cause, "Bad firmware")
	g.fill(t, h, g.fix, "Replaced the dock")
	res := h.do(t, http.MethodPost, "/api/v1/tickets/"+g.tk.ID.String()+"/resolve", map[string]any{"notes": "done"})
	require.Equal(t, http.StatusOK, res.StatusCode, string(readAll(t, res)))
	g.fill(t, h, g.cause, "")
	res = h.doAsAdmin(t, http.MethodPost, "/api/v1/tickets/"+g.tk.ID.String()+"/close", nil)
	require.Equal(t, http.StatusOK, res.StatusCode, string(readAll(t, res)))
	require.Equal(t, ticket.StatusNameClosed, statusOf(t, h, g.tk.ID))
}

func TestRequiredToResolve_AsADuplicateIsNotHeldToIt(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	f := newResolveFixture(t, h)
	other := reporterTicketWithItem(t, h, f.tree)

	res := h.do(t, http.MethodPost, "/api/v1/tickets/"+f.tk.ID.String()+"/links", map[string]any{
		"target_id": other.ID, "link_type": "duplicate_of", "resolve_as_duplicate": true,
	})
	require.Equal(t, http.StatusOK, res.StatusCode, string(readAll(t, res)))
	require.Equal(t, ticket.StatusNameResolved, statusOf(t, h, f.tk.ID))
}

func TestRequiredToResolve_MCP(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	f := newResolveFixture(t, h)
	resolved := statusIDNamed(t, h, ticket.StatusNameResolved).String()
	staff := openMCP(t, h, h.apiKey)
	defer staff.closeBody()

	got := staff.call(t, "update_ticket_status", map[string]any{"ticket_id": f.tk.ID.String(), "status_id": resolved})
	require.Contains(t, got, `"isError":true`, got)
	require.Contains(t, got, "GATE-NAME-4c2", got)
	require.Contains(t, got, "required to resolve", got)
	require.Equal(t, ticket.StatusNameNew, statusOf(t, h, f.tk.ID))

	f.fill(t, h, f.cause, "x")
	f.fill(t, h, f.fix, "y")
	got = staff.call(t, "update_ticket_status", map[string]any{"ticket_id": f.tk.ID.String(), "status_id": resolved})
	require.NotContains(t, got, `"isError":true`, got)
	require.Equal(t, ticket.StatusNameResolved, statusOf(t, h, f.tk.ID))
}

func TestRequiredToResolve_IsOffForAPlaceThatDoesNotSayIt(t *testing.T) {
	// Pins "no breaking change": a field required on the form and nothing else
	// does not gate a resolve, and a place created without the member says false.
	h, cleanup := newHarness(t)
	defer cleanup()
	f := newCFViewFixture(t, h)
	req := h.mkField(t, "Required on new only", customfield.FieldTypeText, nil, 11)
	code, body := h.cfKey(t, http.MethodPost, "/api/v1/admin/categories/"+f.tree.cat.String()+"/fields",
		map[string]any{"field_def_id": req.ID, "visible_on_new": true, "required_on_new": true})
	require.Equal(t, http.StatusCreated, code, string(body))
	var a map[string]any
	require.NoError(t, json.Unmarshal(body, &a))
	require.Equal(t, false, a["required_to_resolve"], "the admin routes send it, false by default")

	res := h.do(t, http.MethodPost, "/api/v1/tickets/"+f.tk.ID.String()+"/resolve", map[string]any{"notes": "done"})
	require.Equal(t, http.StatusOK, res.StatusCode, string(readAll(t, res)))
}

func TestRequiredToResolve_AdminAssignmentRoutes(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	f := newCFViewFixture(t, h)
	def := h.mkField(t, "Gate audit", customfield.FieldTypeText, nil, 12)
	hs := &historian{t: t, h: h, id: def.ID}
	hs.since()
	base := "/api/v1/admin/categories/" + f.tree.cat.String() + "/fields"

	code, body := h.cfKey(t, http.MethodPost, base, map[string]any{"field_def_id": def.ID, "required_to_resolve": true})
	require.Equal(t, http.StatusCreated, code, string(body))
	var asg customfield.Assignment
	require.NoError(t, json.Unmarshal(body, &asg))
	require.True(t, asg.RequiredToResolve)
	e := only(t, hs.since(), "custom_field_attached")
	_, after := shown(e)
	require.Equal(t, true, after["required_to_resolve"], "the audit view shows it")

	code, body = h.cfKey(t, http.MethodPatch, base+"/"+asg.ID.String(), map[string]any{"sort_order": 4})
	require.Equal(t, http.StatusOK, code, string(body))
	stored, err := h.customFieldSvc.GetAssignment(context.Background(), asg.ID)
	require.NoError(t, err)
	require.True(t, stored.RequiredToResolve, "a PATCH that does not mention it leaves it")
	hs.since()

	code, body = h.cfKey(t, http.MethodPatch, base+"/"+asg.ID.String(), map[string]any{"required_to_resolve": false})
	require.Equal(t, http.StatusOK, code, string(body))
	e = only(t, hs.since(), "custom_field_attachment_changed")
	before, after := shown(e)
	require.Equal(t, true, before["required_to_resolve"])
	require.Equal(t, false, after["required_to_resolve"])
	require.Equal(t, h.adminID, *e.ActorID)

	code, body = h.cfKey(t, http.MethodPatch, base+"/"+asg.ID.String(), map[string]any{"required_to_resolve": "yes"})
	require.Equal(t, http.StatusBadRequest, code, string(body))
}

func TestRequiredToResolve_RuleIsNeverSentToARequester(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	f := newResolveFixture(t, h)
	fields := "/api/v1/tickets/fields?category_id=" + f.tree.cat.String()
	key := "required_to_resolve"

	t.Run("REST: the form's fields", func(t *testing.T) {
		b := readAll(t, h.doAsUser(t, http.MethodGet, fields, nil))
		require.NotContains(t, string(b), key)
	})
	t.Run("staff and administrators are told", func(t *testing.T) {
		for _, do := range []func(*testing.T, string, string, any) *http.Response{
			func(t *testing.T, m, p string, b any) *http.Response { return h.do(t, m, p, b) },
			func(t *testing.T, m, p string, b any) *http.Response { return h.doAsAdmin(t, m, p, b) },
		} {
			var found bool
			for _, r := range cfList(t, do(t, http.MethodGet, fields, nil)) {
				def := r["field_def"].(map[string]any)
				require.Contains(t, r, key)
				if def["id"] == f.cause.ID.String() {
					found = true
					require.Equal(t, true, r[key])
				}
			}
			require.True(t, found)
		}
	})
}
