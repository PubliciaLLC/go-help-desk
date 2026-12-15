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
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	mcpserver "github.com/publiciallc/go-help-desk/backend/internal/mcp"
)

// Locked once resolved (#603, B2) over HTTP and MCP. Staff edit a locked field
// until the ticket is first resolved; from then on, administrators only, audited.
// A requester never edits one (the 1.3.0 rule). Creation and follow-ups write it
// as any other field.

type lockedFixture struct {
	cfViewFixture
	serial customfield.FieldDef // on the form at the category, locked once resolved, holding "SN-1" on tk
}

func newLockedFixture(t *testing.T, h *harness) lockedFixture {
	t.Helper()
	f := lockedFixture{cfViewFixture: newCFViewFixture(t, h)}
	f.serial = h.mkField(t, "Serial LOCKED-NAME-7e1", customfield.FieldTypeText, nil, 9)
	_, err := h.customFieldSvc.Attach(context.Background(), customfield.Assignment{
		FieldDefID: f.serial.ID, ScopeType: customfield.CategoryScope, ScopeID: f.tree.cat, VisibleOnNew: true,
	}, nil)
	require.NoError(t, err)
	code, body := h.patchField(t, f.serial.ID, map[string]any{"locked_once_resolved": true})
	require.Equal(t, http.StatusOK, code, string(body))
	require.NoError(t, h.customFieldSvc.WriteValues(context.Background(), f.tk.ID, map[uuid.UUID]string{f.serial.ID: "SN-1"}))
	return f
}

func (f lockedFixture) put(t *testing.T, do func(*testing.T, string, string, any) *http.Response, values map[string]string) (int, []byte) {
	t.Helper()
	res := do(t, http.MethodPut, f.path("/custom-fields"), values)
	return res.StatusCode, readAll(t, res)
}

func (h *harness) resolveAsStaff(t *testing.T, id uuid.UUID) {
	t.Helper()
	_, err := h.ticketSvc.Resolve(context.Background(), id, "done", ticket.Actor{UserID: &h.staffID, Role: user.RoleStaff})
	require.NoError(t, err)
}

func (h *harness) reopenAsStaff(t *testing.T, id uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	inProgress, err := h.ticketStore.GetStatusByName(ctx, "In Progress")
	require.NoError(t, err)
	_, err = h.ticketSvc.UpdateStatus(ctx, id, inProgress.ID, ticket.Actor{UserID: &h.staffID, Role: user.RoleStaff})
	require.NoError(t, err)
}

func TestHandlerPutCustomFields_LockedOnceResolved(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	f := newLockedFixture(t, h)
	asStaff := func(t *testing.T, m, p string, b any) *http.Response { return h.do(t, m, p, b) }
	asAdmin := func(t *testing.T, m, p string, b any) *http.Response { return h.doAsAdmin(t, m, p, b) }
	asUser := func(t *testing.T, m, p string, b any) *http.Response { return h.doAsUser(t, m, p, b) }
	serial, shown := f.serial.ID.String(), f.shown.ID.String()
	stored := func() map[string]string { return h.storedValues(t, f.tk.ID.String()) }

	t.Run("staff change it while the ticket has never been resolved", func(t *testing.T) {
		code, body := f.put(t, asStaff, map[string]string{serial: "SN-2"})
		require.Equal(t, http.StatusNoContent, code, string(body))
		require.Equal(t, "SN-2", stored()[serial])
	})

	h.resolveAsStaff(t, f.tk.ID)

	t.Run("staff are refused once it is resolved, the whole request, naming the field", func(t *testing.T) {
		code, body := f.put(t, asStaff, map[string]string{serial: "SN-3", shown: "also changed"})
		require.Equal(t, http.StatusForbidden, code, string(body))
		require.Equal(t, "forbidden", errCode(t, body))
		require.Contains(t, string(body), "LOCKED-NAME-7e1")
		require.Contains(t, string(body), "administrator")
		require.Equal(t, "SN-2", stored()[serial])
		require.NotContains(t, stored(), shown, "all or nothing: the ordinary field was not written")
	})

	t.Run("staff still edit an ordinary field of the resolved ticket", func(t *testing.T) {
		code, body := f.put(t, asStaff, map[string]string{shown: "note"})
		require.Equal(t, http.StatusNoContent, code, string(body))
		require.Equal(t, "note", stored()[shown])
	})

	t.Run("an administrator changes it, and it is audited with who did", func(t *testing.T) {
		code, body := f.put(t, asAdmin, map[string]string{serial: "SN-4"})
		require.Equal(t, http.StatusNoContent, code, string(body))
		require.Equal(t, "SN-4", stored()[serial])

		res := h.doAsAdmin(t, http.MethodGet, f.path("/audit"), nil)
		b := readAll(t, res)
		require.Equal(t, http.StatusOK, res.StatusCode, string(b))
		var feed []struct {
			Action  string         `json:"action"`
			ActorID *uuid.UUID     `json:"actor_id"`
			After   map[string]any `json:"after"`
		}
		require.NoError(t, json.Unmarshal(b, &feed))
		var byAdmin int
		for _, e := range feed {
			if e.Action == "custom_field_changed" && e.After["field_def_id"] == serial && e.ActorID != nil && *e.ActorID == h.adminID {
				byAdmin++
			}
		}
		require.Equal(t, 1, byAdmin, "one entry, by the administrator: %s", b)
		require.NotContains(t, string(b), "SN-4", "the value is free text and is never in the feed")
	})

	t.Run("a reopen does not unlock it: the ticket has been resolved", func(t *testing.T) {
		h.reopenAsStaff(t, f.tk.ID)
		code, body := f.put(t, asStaff, map[string]string{serial: "SN-5"})
		require.Equal(t, http.StatusForbidden, code, string(body))
		require.Equal(t, "SN-4", stored()[serial])
		code, body = f.put(t, asAdmin, map[string]string{serial: "SN-5"})
		require.Equal(t, http.StatusNoContent, code, string(body))
	})

	t.Run("a requester never edits any field, before the body is read", func(t *testing.T) {
		res := asUser(t, http.MethodPut, f.path("/custom-fields"), map[string]string{"not-an-id": "x"})
		require.Equal(t, http.StatusForbidden, res.StatusCode)
		require.Contains(t, string(readAll(t, res)), "only staff can edit custom fields")
	})
}

func TestHandlerPutCustomFields_NotLockedIsUnchanged(t *testing.T) {
	// Pins "no breaking change": a field nobody locked is edited by staff on a
	// resolved ticket exactly as before.
	h, cleanup := newHarness(t)
	defer cleanup()
	f := newCFViewFixture(t, h)
	h.resolveAsStaff(t, f.tk.ID)
	res := h.do(t, http.MethodPut, f.path("/custom-fields"), map[string]string{f.shown.ID.String(): "SN-9"})
	require.Equal(t, http.StatusNoContent, res.StatusCode)
	res.Body.Close()
}

func TestLocked_RuleIsNeverSentToARequester(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	f := newLockedFixture(t, h)
	fields := "/api/v1/tickets/fields?category_id=" + f.tree.cat.String()
	key := "locked_once_resolved"

	t.Run("REST: the form's fields and the ticket's values", func(t *testing.T) {
		b := readAll(t, h.doAsUser(t, http.MethodGet, fields, nil))
		require.Contains(t, string(b), "LOCKED-NAME-7e1", "the field is shown: the lock does not hide it")
		require.NotContains(t, string(b), key)
		res := h.doAsUser(t, http.MethodGet, f.path("/custom-fields"), nil)
		b = readAll(t, res)
		require.Equal(t, http.StatusOK, res.StatusCode, string(b))
		require.Contains(t, string(b), "SN-1")
		require.NotContains(t, string(b), key)
	})

	t.Run("MCP: list_ticket_fields and get_ticket", func(t *testing.T) {
		m := openMCPOn(t, h, h.asRequester, mcpserver.New(h.ticketSvc, h.srv, h.categorySvc).WithCustomFields(h.customFieldSvc))
		defer m.closeBody()
		list := mcpText(t, m.call(t, "list_ticket_fields", map[string]any{"category_id": f.tree.cat.String()}))
		require.Contains(t, list, "LOCKED-NAME-7e1")
		require.NotContains(t, list, key)
		got := mcpText(t, m.call(t, "get_ticket", map[string]any{"id": f.tk.ID.String()}))
		require.NotContains(t, got, key)
	})

	t.Run("staff and administrators are told it is locked", func(t *testing.T) {
		for _, do := range []func(*testing.T, string, string, any) *http.Response{
			func(t *testing.T, m, p string, b any) *http.Response { return h.do(t, m, p, b) },
			func(t *testing.T, m, p string, b any) *http.Response { return h.doAsAdmin(t, m, p, b) },
		} {
			var found bool
			for _, r := range cfList(t, do(t, http.MethodGet, fields, nil)) {
				def := r["field_def"].(map[string]any)
				if def["id"] == f.serial.ID.String() {
					found = true
					require.Equal(t, true, def[key])
				}
			}
			require.True(t, found)
			found = false
			for _, r := range cfList(t, do(t, http.MethodGet, f.path("/custom-fields"), nil)) {
				if r["field_def_id"] == f.serial.ID.String() {
					found = true
					require.Equal(t, true, r[key])
				} else {
					require.NotContains(t, r, key, "left out when false")
				}
			}
			require.True(t, found)
		}
	})
}

func TestLocked_CreationAndFollowUpWriteIt(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	f := newLockedFixture(t, h)

	res := h.doAsUser(t, http.MethodPost, "/api/v1/tickets", map[string]any{
		"subject": "Dock dead", "description": "x", "category_id": f.tree.cat.String(),
		"custom_fields": map[string]string{f.serial.ID.String(): "SN-77"},
	})
	b := readAll(t, res)
	require.Equal(t, http.StatusCreated, res.StatusCode, string(b))
	var out struct {
		ticket.Ticket
		Warnings []map[string]any `json:"warnings"`
	}
	require.NoError(t, json.Unmarshal(b, &out))
	require.Empty(t, out.Warnings)
	require.Equal(t, "SN-77", h.storedValues(t, out.ID.String())[f.serial.ID.String()], "a locked field is written when the ticket is filed")
}

func TestAdminFieldDefs_LockedOnceResolved(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	t.Run("a new field is not locked unless the request says so, and adds no key", func(t *testing.T) {
		code, body := h.createField(t, map[string]any{"name": "Plain", "field_type": "text"})
		require.Equal(t, http.StatusCreated, code, string(body))
		var got map[string]any
		require.NoError(t, json.Unmarshal(body, &got))
		require.NotContains(t, got, "locked_once_resolved")

		code, body = h.createField(t, map[string]any{"name": "Serial", "field_type": "text", "locked_once_resolved": true})
		require.Equal(t, http.StatusCreated, code, string(body))
		got = nil
		require.NoError(t, json.Unmarshal(body, &got))
		require.Equal(t, true, got["locked_once_resolved"])
		require.True(t, h.storedDef(t, uuid.MustParse(got["id"].(string))).LockedOnceResolved)

		code, body = h.createField(t, map[string]any{"name": "Bad", "field_type": "text", "locked_once_resolved": "yes"})
		require.Equal(t, http.StatusBadRequest, code, string(body))
	})

	t.Run("patch sets and clears it, and not mentioning it leaves it", func(t *testing.T) {
		def := h.mkField(t, "Root cause", customfield.FieldTypeText, nil, 1)
		code, body := h.patchField(t, def.ID, map[string]any{"locked_once_resolved": true})
		require.Equal(t, http.StatusOK, code, string(body))
		require.True(t, h.storedDef(t, def.ID).LockedOnceResolved)
		code, body = h.patchField(t, def.ID, map[string]any{"name": "Renamed"})
		require.Equal(t, http.StatusOK, code, string(body))
		require.True(t, h.storedDef(t, def.ID).LockedOnceResolved)
		code, body = h.patchField(t, def.ID, map[string]any{"locked_once_resolved": false})
		require.Equal(t, http.StatusOK, code, string(body))
		require.False(t, h.storedDef(t, def.ID).LockedOnceResolved)
		code, body = h.patchField(t, def.ID, map[string]any{"locked_once_resolved": "no"})
		require.Equal(t, http.StatusBadRequest, code, string(body))
	})

	t.Run("a change is audited, on both sides, with the field's name", func(t *testing.T) {
		def := h.mkField(t, "Audited lock", customfield.FieldTypeText, nil, 2)
		hs := &historian{t: t, h: h, id: def.ID}
		hs.since()
		code, body := h.patchField(t, def.ID, map[string]any{"locked_once_resolved": true})
		require.Equal(t, http.StatusOK, code, string(body))
		e := only(t, hs.since(), "custom_field_lock_changed")
		before, after := shown(e)
		require.Equal(t, map[string]any{"field_name": "Audited lock", "locked_once_resolved": false}, before)
		require.Equal(t, map[string]any{"field_name": "Audited lock", "locked_once_resolved": true}, after)
		require.NotNil(t, e.ActorID)
	})

	t.Run("a field may be both staff only and locked", func(t *testing.T) {
		def := h.mkField(t, "Both", customfield.FieldTypeText, nil, 3)
		code, body := h.patchField(t, def.ID, map[string]any{"staff_only": true, "locked_once_resolved": true})
		require.Equal(t, http.StatusOK, code, string(body))
		d := h.storedDef(t, def.ID)
		require.True(t, d.StaffOnly)
		require.True(t, d.LockedOnceResolved)
	})
}
