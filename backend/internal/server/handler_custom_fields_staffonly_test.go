package server_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/customfield"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	mcpserver "github.com/publiciallc/go-help-desk/backend/internal/mcp"
)

// Staff-only custom fields (#603, B1) over HTTP and MCP. The parity matrix plants
// a canary on a staff-only field and walks every route and tool as every caller
// (TestParityMatrix_NoCanaryInForbiddenBody); these are the targeted tests of the
// same rule, and of the admin routes that set it.

const staffOnlyValue = "STAFFONLY-VALUE-6c1"

type staffOnlyFixture struct {
	cfViewFixture
	secret customfield.FieldDef // on the form at the category, holding staffOnlyValue on tk
}

func newStaffOnlyFixture(t *testing.T, h *harness) staffOnlyFixture {
	t.Helper()
	f := staffOnlyFixture{cfViewFixture: newCFViewFixture(t, h)}
	f.secret = h.mkField(t, "Root cause STAFFONLY-NAME-2b8", customfield.FieldTypeText, nil, 9)
	_, err := h.customFieldSvc.Attach(context.Background(), customfield.Assignment{
		FieldDefID: f.secret.ID, ScopeType: customfield.CategoryScope, ScopeID: f.tree.cat, VisibleOnNew: true,
	}, nil)
	require.NoError(t, err)
	code, body := h.patchField(t, f.secret.ID, map[string]any{"staff_only": true})
	require.Equal(t, http.StatusOK, code, string(body))
	require.NoError(t, h.customFieldSvc.WriteValues(context.Background(), f.tk.ID, map[uuid.UUID]string{f.secret.ID: staffOnlyValue, f.shown.ID: "SN-9"}))
	return f
}

func requireNoSecret(t *testing.T, f staffOnlyFixture, what string, body []byte) {
	t.Helper()
	for _, s := range []string{staffOnlyValue, "STAFFONLY-NAME-2b8", f.secret.ID.String(), "staff_only"} {
		require.NotContains(t, string(body), s, "%s must not carry %q", what, s)
	}
}

func TestStaffOnly_RequesterNeverSeesIt(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	f := newStaffOnlyFixture(t, h)
	fields := "/api/v1/tickets/fields?category_id=" + f.tree.cat.String()

	t.Run("REST: the form's fields and the ticket's values", func(t *testing.T) {
		res := h.doAsUser(t, http.MethodGet, fields, nil)
		requireNoSecret(t, f, "GET /tickets/fields", readAll(t, res))
		res = h.doAsUser(t, http.MethodGet, f.path("/custom-fields"), nil)
		b := readAll(t, res)
		require.Equal(t, http.StatusOK, res.StatusCode, string(b))
		requireNoSecret(t, f, "GET /tickets/{id}/custom-fields", b)
	})

	t.Run("staff and administrators read it, and are told it is staff only", func(t *testing.T) {
		for _, do := range []func(*testing.T, string, string, any) *http.Response{
			func(t *testing.T, m, p string, b any) *http.Response { return h.do(t, m, p, b) },
			func(t *testing.T, m, p string, b any) *http.Response { return h.doAsAdmin(t, m, p, b) },
		} {
			rows := cfList(t, do(t, http.MethodGet, fields, nil))
			var found bool
			for _, r := range rows {
				def := r["field_def"].(map[string]any)
				if def["id"] == f.secret.ID.String() {
					found = true
					require.Equal(t, true, def["staff_only"])
				}
			}
			require.True(t, found, "the form row")
			vals := cfList(t, do(t, http.MethodGet, f.path("/custom-fields"), nil))
			found = false
			for _, r := range vals {
				if r["field_def_id"] == f.secret.ID.String() {
					found = true
					require.Equal(t, staffOnlyValue, r["value"])
					require.Equal(t, true, r["staff_only"])
				}
			}
			require.True(t, found, "the value row")
		}
	})

	t.Run("MCP: list_ticket_fields and get_ticket", func(t *testing.T) {
		m := openMCPOn(t, h, h.asRequester, mcpserver.New(h.ticketSvc, h.srv, h.categorySvc).WithCustomFields(h.customFieldSvc))
		defer m.closeBody()
		list := mcpText(t, m.call(t, "list_ticket_fields", map[string]any{"category_id": f.tree.cat.String()}))
		requireNoSecret(t, f, "list_ticket_fields", []byte(list))
		require.Contains(t, list, "A shown", "the tool still answers: only the field is missing")
		got := mcpText(t, m.call(t, "get_ticket", map[string]any{"id": f.tk.ID.String()}))
		requireNoSecret(t, f, "get_ticket", []byte(got))
		require.Contains(t, got, "SN-9", "the tool still answers, and the requester still reads the other value")
	})

	t.Run("a requester's value for it is dropped as if the field were not there", func(t *testing.T) {
		stranger := uuid.NewString()
		res := h.doAsUser(t, http.MethodPost, "/api/v1/tickets", map[string]any{
			"subject": "Dock dead", "description": "x", "category_id": f.tree.cat.String(),
			"custom_fields": map[string]string{f.secret.ID.String(): "mine", f.shown.ID.String(): "SN-1", stranger: "x"},
		})
		b := readAll(t, res)
		require.Equal(t, http.StatusCreated, res.StatusCode, string(b))
		var out struct {
			ticket.Ticket
			Warnings []map[string]any `json:"warnings"`
		}
		require.NoError(t, json.Unmarshal(b, &out))
		reasons := map[any]any{}
		for _, w := range out.Warnings {
			reasons[w["field_id"]] = w["reason"]
		}
		require.Equal(t, "not_on_ticket", reasons[f.secret.ID.String()])
		require.Equal(t, reasons[stranger], reasons[f.secret.ID.String()], "the answer for a staff-only field is the one for a field that does not exist")
		require.NotContains(t, h.storedValues(t, out.ID.String()), f.secret.ID.String())
		require.Equal(t, "SN-1", h.storedValues(t, out.ID.String())[f.shown.ID.String()])
	})

	t.Run("a requester's own edit is still refused before the body is read", func(t *testing.T) {
		res := h.doAsUser(t, http.MethodPut, f.path("/custom-fields"), map[string]string{f.secret.ID.String(): "x"})
		require.Equal(t, http.StatusForbidden, res.StatusCode)
		res.Body.Close()
	})
}

func TestStaffOnly_StaffEditIt(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	f := newStaffOnlyFixture(t, h)
	res := h.do(t, http.MethodPut, f.path("/custom-fields"), map[string]string{f.secret.ID.String(): "new cause"})
	require.Equal(t, http.StatusNoContent, res.StatusCode)
	res.Body.Close()
	require.Equal(t, "new cause", h.storedValues(t, f.tk.ID.String())[f.secret.ID.String()])
}

func TestAdminFieldDefs_StaffOnly(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	t.Run("a new field is for the requester and staff unless the request says otherwise", func(t *testing.T) {
		code, body := h.createField(t, map[string]any{"name": "Plain", "field_type": "text"})
		require.Equal(t, http.StatusCreated, code, string(body))
		var got map[string]any
		require.NoError(t, json.Unmarshal(body, &got))
		require.NotContains(t, got, "staff_only", "the default adds no key: no API change")

		code, body = h.createField(t, map[string]any{"name": "Cause", "field_type": "text", "staff_only": true})
		require.Equal(t, http.StatusCreated, code, string(body))
		got = nil
		require.NoError(t, json.Unmarshal(body, &got))
		require.Equal(t, true, got["staff_only"])
		id := uuid.MustParse(got["id"].(string))
		require.True(t, h.storedDef(t, id).StaffOnly)

		code, body = h.createField(t, map[string]any{"name": "Bad", "field_type": "text", "staff_only": "yes"})
		require.Equal(t, http.StatusBadRequest, code, string(body))
	})

	t.Run("patch sets and clears it, and not mentioning it leaves it", func(t *testing.T) {
		def := h.mkField(t, "Root cause", customfield.FieldTypeText, nil, 1)
		code, body := h.patchField(t, def.ID, map[string]any{"staff_only": true})
		require.Equal(t, http.StatusOK, code, string(body))
		require.True(t, h.storedDef(t, def.ID).StaffOnly)
		code, body = h.patchField(t, def.ID, map[string]any{"name": "Renamed"})
		require.Equal(t, http.StatusOK, code, string(body))
		require.True(t, h.storedDef(t, def.ID).StaffOnly, "not mentioned, not changed")
		code, body = h.patchField(t, def.ID, map[string]any{"staff_only": false})
		require.Equal(t, http.StatusOK, code, string(body))
		require.False(t, h.storedDef(t, def.ID).StaffOnly)
		code, body = h.patchField(t, def.ID, map[string]any{"staff_only": "no"})
		require.Equal(t, http.StatusBadRequest, code, string(body))
	})

	t.Run("a change is audited, on both sides, with the field's name", func(t *testing.T) {
		def := h.mkField(t, "Audited", customfield.FieldTypeText, nil, 2)
		hs := &historian{t: t, h: h, id: def.ID}
		hs.since()
		code, body := h.patchField(t, def.ID, map[string]any{"staff_only": true})
		require.Equal(t, http.StatusOK, code, string(body))
		e := only(t, hs.since(), "custom_field_visibility_changed")
		before, after := shown(e)
		require.Equal(t, map[string]any{"field_name": "Audited", "staff_only": false}, before)
		require.Equal(t, map[string]any{"field_name": "Audited", "staff_only": true}, after)
		require.NotNil(t, e.ActorID)
	})

	t.Run("the list says which fields are staff only", func(t *testing.T) {
		code, body := h.cfKey(t, http.MethodGet, cfAdmin, nil)
		require.Equal(t, http.StatusOK, code)
		var defs []map[string]any
		require.NoError(t, json.Unmarshal(body, &defs))
		var staffOnly []any
		for _, d := range defs {
			if d["staff_only"] == true {
				staffOnly = append(staffOnly, d["name"])
			} else {
				require.NotContains(t, d, "staff_only", "left out when false")
			}
		}
		require.ElementsMatch(t, []any{"Cause", "Audited"}, staffOnly)
	})
}

func TestAdminFieldDefs_StaffOnlyAndGuests(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	offered := h.mkField(t, "Contact", customfield.FieldTypeText, nil, 1)
	asg := h.attach(t, offered, customfield.CategoryScope, h.catID, 1)
	code, body := h.cfKey(t, http.MethodPatch, "/api/v1/admin/categories/"+h.catID.String()+"/fields/"+asg.ID.String(), map[string]any{"visible_to_guests": true})
	require.Equal(t, http.StatusOK, code, string(body))

	t.Run("a field offered to guests cannot be made staff only, and the refusal names the place", func(t *testing.T) {
		code, body := h.patchField(t, offered.ID, map[string]any{"staff_only": true})
		require.Equal(t, http.StatusBadRequest, code, string(body))
		require.Equal(t, "bad_request", errCode(t, body))
		require.Contains(t, string(body), "guests")
		require.False(t, h.storedDef(t, offered.ID).StaffOnly)
	})

	t.Run("a staff-only field cannot be offered to guests", func(t *testing.T) {
		secret := h.mkField(t, "Cause", customfield.FieldTypeText, nil, 2)
		code, body := h.patchField(t, secret.ID, map[string]any{"staff_only": true})
		require.Equal(t, http.StatusOK, code, string(body))

		code, body = h.cfKey(t, http.MethodPost, "/api/v1/admin/categories/"+h.catID.String()+"/fields",
			map[string]any{"field_def_id": secret.ID.String(), "visible_on_new": true, "visible_to_guests": true})
		require.Equal(t, http.StatusBadRequest, code, string(body))
		require.True(t, strings.Contains(string(body), "staff only"), string(body))

		code, body = h.cfKey(t, http.MethodPost, "/api/v1/admin/categories/"+h.catID.String()+"/fields",
			map[string]any{"field_def_id": secret.ID.String(), "visible_on_new": true})
		require.Equal(t, http.StatusCreated, code, "attached without the guest switch: fine: %s", body)
		var a customfield.Assignment
		require.NoError(t, json.Unmarshal(body, &a))
		code, body = h.cfKey(t, http.MethodPatch, "/api/v1/admin/categories/"+h.catID.String()+"/fields/"+a.ID.String(), map[string]any{"visible_to_guests": true})
		require.Equal(t, http.StatusBadRequest, code, string(body))
	})
}
