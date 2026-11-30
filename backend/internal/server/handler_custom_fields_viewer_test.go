package server_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/customfield"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	mcpserver "github.com/publiciallc/go-help-desk/backend/internal/mcp"
)

// The viewer rules of custom fields over HTTP (1.3.0, H3; DESIGN, "Custom
// fields: the UI is the rule"): a requester sees what the page shows, read-only,
// and never writes a value after creation; staff see and edit all of it, and
// every change of a value is audited.

type cfViewFixture struct {
	tree                                 choiceTree
	shown, offForm, gone, onType, onItem customfield.FieldDef
	tk                                   ticket.Ticket // the requester's, under the type and item
}

func newCFViewFixture(t *testing.T, h *harness) cfViewFixture {
	t.Helper()
	ctx := context.Background()
	f := cfViewFixture{tree: buildChoiceTree(t, h)}
	attach := func(name string, scope customfield.ScopeType, id uuid.UUID, onForm bool) customfield.FieldDef {
		d := h.mkField(t, name, customfield.FieldTypeText, nil, 1)
		_, err := h.customFieldSvc.Attach(ctx, customfield.Assignment{FieldDefID: d.ID, ScopeType: scope, ScopeID: id, VisibleOnNew: onForm}, nil)
		require.NoError(t, err)
		return d
	}
	f.shown = attach("A shown", customfield.CategoryScope, f.tree.cat, true)
	f.offForm = attach("B kept off the form", customfield.CategoryScope, f.tree.cat, false)
	f.gone = attach("C gone", customfield.CategoryScope, f.tree.cat, true)
	f.onType = attach("D on the type", customfield.TypeScope, f.tree.typ, true)
	f.onItem = attach("E on the item", customfield.ItemScope, f.tree.item, true)
	f.gone.Active = false
	require.NoError(t, h.customFieldSvc.UpdateFieldDef(ctx, f.gone, nil))
	f.tk = reporterTicketWithItem(t, h, f.tree)
	return f
}

func (f cfViewFixture) path(suffix string) string {
	return "/api/v1/tickets/" + f.tk.ID.String() + suffix
}

func cfKeysOf(t *testing.T, raw json.RawMessage) []string {
	t.Helper()
	var m map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(raw, &m))
	var out []string
	for k := range m {
		out = append(out, k)
	}
	return out
}

func cfList(t *testing.T, res *http.Response) []map[string]any {
	t.Helper()
	b := readAll(t, res)
	require.Equal(t, http.StatusOK, res.StatusCode, string(b))
	var out []map[string]any
	require.NoError(t, json.Unmarshal(b, &out), string(b))
	require.NotNil(t, out, "an empty answer is []: %s", b)
	return out
}

func cfNames(rows []map[string]any, nested bool) []string {
	var out []string
	for _, r := range rows {
		if nested {
			out = append(out, r["field_def"].(map[string]any)["name"].(string))
		} else {
			out = append(out, r["field_name"].(string))
		}
	}
	return out
}

func TestPutCustomFields_RequesterIs403BeforeParsing(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	f := newCFViewFixture(t, h)
	notAField := uuid.NewString()

	t.Run("a requester is refused whatever the body says", func(t *testing.T) {
		for name, body := range map[string]any{
			"a field the ticket has":       map[string]string{f.shown.ID.String(): "x"},
			"an id that names no field":    map[string]string{notAField: "x"},
			"a key that is not an id":      map[string]string{"nope": "x"},
			"a field the ticket has not":   map[string]string{f.offForm.ID.String(): "x", notAField: "y"},
			"nothing at all":               map[string]string{},
			"a body that is not an object": []string{"x"},
		} {
			res := h.doAsUser(t, http.MethodPut, f.path("/custom-fields"), body)
			b := readAll(t, res)
			require.Equal(t, http.StatusForbidden, res.StatusCode, "%s: %s", name, b)
			require.Equal(t, "forbidden", errCode(t, b), name)
			require.Contains(t, string(b), "only staff can edit custom fields", name)
		}
		req := httptest.NewRequest(http.MethodPut, f.path("/custom-fields"), strings.NewReader("{not json"))
		req.Header.Set("Content-Type", "application/json")
		h.authorize(t, req, h.asRequester)
		rr := httptest.NewRecorder()
		h.srv.ServeHTTP(rr, req)
		require.Equal(t, http.StatusForbidden, rr.Code, "a body that cannot be parsed is not looked at either: %s", rr.Body.String())

		var n int
		require.NoError(t, h.tx.QueryRow(`SELECT count(*) FROM ticket_custom_field_values WHERE ticket_id = $1`, f.tk.ID).Scan(&n))
		require.Zero(t, n, "nothing was written")
	})

	t.Run("a closed ticket is no different: the refusal is the caller's, not the ticket's", func(t *testing.T) {
		closed := reporterClosedTicket(t, h)
		res := h.doAsUser(t, http.MethodPut, "/api/v1/tickets/"+closed.ID.String()+"/custom-fields", map[string]string{f.shown.ID.String(): "x"})
		require.Equal(t, http.StatusForbidden, res.StatusCode)
		res.Body.Close()
	})

	t.Run("staff keep their answers", func(t *testing.T) {
		res := h.do(t, http.MethodPut, f.path("/custom-fields"), map[string]string{notAField: "x"})
		require.Equal(t, http.StatusBadRequest, res.StatusCode, "a field that is not on the ticket is still a 400 for staff")
		res.Body.Close()
		res = h.do(t, http.MethodPut, f.path("/custom-fields"), map[string]string{"nope": "x"})
		require.Equal(t, http.StatusBadRequest, res.StatusCode)
		res.Body.Close()
		res = h.do(t, http.MethodPut, f.path("/custom-fields"), map[string]string{f.shown.ID.String(): "SN-1", f.offForm.ID.String(): "internal"})
		require.Equal(t, http.StatusNoContent, res.StatusCode)
		res.Body.Close()
		res = h.doAsAdmin(t, http.MethodPut, f.path("/custom-fields"), map[string]string{f.shown.ID.String(): "SN-2"})
		require.Equal(t, http.StatusNoContent, res.StatusCode, "administrators too")
		res.Body.Close()
	})
}

func TestTicketAuditFeed_ShowsCustomFieldChanged(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	f := newCFViewFixture(t, h)

	res := h.do(t, http.MethodPut, f.path("/custom-fields"), map[string]string{
		f.shown.ID.String(): "SN-4711 patient 9", f.offForm.ID.String(): "internal note",
	})
	require.Equal(t, http.StatusNoContent, res.StatusCode)
	res.Body.Close()
	// The same value again, and a clear of a field that holds nothing: no change.
	res = h.do(t, http.MethodPut, f.path("/custom-fields"), map[string]string{f.shown.ID.String(): "SN-4711 patient 9", f.onType.ID.String(): ""})
	require.Equal(t, http.StatusNoContent, res.StatusCode)
	res.Body.Close()

	res = h.doAsAdmin(t, http.MethodGet, f.path("/audit"), nil)
	b := readAll(t, res)
	require.Equal(t, http.StatusOK, res.StatusCode, string(b))
	var feed []struct {
		Action  string         `json:"action"`
		ActorID *uuid.UUID     `json:"actor_id"`
		Before  map[string]any `json:"before"`
		After   map[string]any `json:"after"`
	}
	require.NoError(t, json.Unmarshal(b, &feed))
	var changed []int
	for i, e := range feed {
		if e.Action == "custom_field_changed" {
			changed = append(changed, i)
		}
	}
	require.Len(t, changed, 2, "one entry per field that changed, once: %s", b)
	names := map[string]bool{}
	for _, i := range changed {
		e := feed[i]
		require.NotNil(t, e.ActorID)
		require.Equal(t, h.staffID, *e.ActorID)
		names[e.After["field_name"].(string)] = true
		require.Equal(t, false, e.Before["value_set"])
		require.Equal(t, true, e.After["value_set"])
		require.NotEmpty(t, e.After["field_def_id"])
	}
	require.Equal(t, map[string]bool{"A shown": true, "B kept off the form": true}, names)
	require.NotContains(t, string(b), "SN-4711", "the value is free text and is never in the feed")
	require.NotContains(t, string(b), "internal note")
}

func TestGetCustomFields_RequesterHeldOnlyAndKeys(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	f := newCFViewFixture(t, h)
	ctx := context.Background()
	require.NoError(t, h.customFieldSvc.WriteValues(ctx, f.tk.ID, map[uuid.UUID]string{
		f.shown.ID: "SN-1", f.offForm.ID: "P1-visible", f.onType.ID: "T-1", f.onItem.ID: "VIP-1",
	}))

	t.Run("the values that hold something, the field kept off the form among them, in display order, four keys", func(t *testing.T) {
		setChoice(t, h, usersItemKey, true)
		rows := cfList(t, h.doAsUser(t, http.MethodGet, f.path("/custom-fields"), nil))
		require.Equal(t, []string{"A shown", "B kept off the form", "D on the type", "E on the item"}, cfNames(rows, false),
			"DE-1b is declined by the owner: 'not on the form' has never meant 'internal'")
		for _, r := range rows {
			require.Len(t, r, 4)
			for _, k := range []string{"field_def_id", "field_name", "field_type", "value"} {
				require.Contains(t, r, k)
			}
		}
	})

	t.Run("without items a field only the item supplies is not theirs to read", func(t *testing.T) {
		setChoice(t, h, usersItemKey, false)
		rows := cfList(t, h.doAsUser(t, http.MethodGet, f.path("/custom-fields"), nil))
		require.Equal(t, []string{"A shown", "B kept off the form", "D on the type"}, cfNames(rows, false))
	})

	t.Run("staff get the rows as built", func(t *testing.T) {
		rows := cfList(t, h.do(t, http.MethodGet, f.path("/custom-fields"), nil))
		require.Len(t, rows, 4)
		for _, k := range []string{"ticket_id", "field_def_id", "field_name", "field_type", "value", "updated_at", "effective_max_length"} {
			require.Contains(t, rows[0], k)
		}
	})
}

// What a requester's read of their ticket's fields costs, with the ticket
// classified under an item they cannot see (the default). The route's gate has
// already read the ticket, so the handler reads it no more; the attachments of
// the three levels are read once, not once for what the viewer sees and again
// for everything; and the field values are one statement. The count is every
// statement of the request but the session's own (signing in and looking the
// cookie up are the harness's and the router's, not this route's).
func TestGetCustomFields_RequesterCostsFewStatements(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	f := newCFViewFixture(t, h)
	require.NoError(t, h.customFieldSvc.WriteValues(context.Background(), f.tk.ID, map[uuid.UUID]string{
		f.shown.ID: "SN-1", f.onType.ID: "T-1", f.onItem.ID: "VIP-1",
	}))
	setChoice(t, h, usersItemKey, false)

	cookie := h.session(t, asReporter)
	h.rec.reset()
	rows := cfList(t, h.doSession(t, cookie, http.MethodGet, f.path("/custom-fields"), nil))
	require.Equal(t, []string{"A shown", "D on the type"}, cfNames(rows, false), "the item's field is not theirs")
	h.rec.mu.Lock()
	var stmts []string
	for _, q := range h.rec.sql {
		if !strings.Contains(q, "Session") {
			stmts = append(stmts, q)
		}
	}
	h.rec.mu.Unlock()
	require.LessOrEqual(t, len(stmts), 6, "statements for one requester read: %s", strings.Join(stmts, "\n---\n"))
}

func TestTicketFields_RequesterOnlyFormRows(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	f := newCFViewFixture(t, h)
	setChoice(t, h, usersItemKey, true)
	q := "/api/v1/tickets/fields?category_id=" + f.tree.cat.String() + "&type_id=" + f.tree.typ.String() + "&item_id=" + f.tree.item.String()

	rows := cfList(t, h.doAsUser(t, http.MethodGet, q, nil))
	require.Equal(t, []string{"A shown", "D on the type", "E on the item"}, cfNames(rows, true),
		"shown on the form and active: not the one kept off it, not the deactivated one")
	for _, r := range rows {
		require.NotContains(t, r, "visible_to_guests")
		require.NotContains(t, r, "sort_order")
		require.Contains(t, r, "field_def")
	}
	rows = cfList(t, h.do(t, http.MethodGet, q, nil))
	require.Equal(t, []string{"A shown", "B kept off the form", "C gone", "D on the type", "E on the item"}, cfNames(rows, true), "staff: every assignment")
	require.Contains(t, rows[0], "visible_to_guests")
	require.Contains(t, rows[0], "sort_order")

	t.Run("nothing under an archived category, type or item", func(t *testing.T) {
		ctx := context.Background()
		retiredTyp, err := h.categorySvc.GetType(ctx, f.tree.archTyp)
		require.NoError(t, err)
		require.False(t, retiredTyp.Active)
		archived := "/api/v1/tickets/fields?category_id=" + f.tree.cat.String() + "&type_id=" + f.tree.archTyp.String()
		require.Empty(t, cfList(t, h.doAsUser(t, http.MethodGet, archived, nil)))
		require.NotEmpty(t, cfList(t, h.do(t, http.MethodGet, archived, nil)), "staff edit tickets that sit in an archived node, and read its fields")

		cat, err := h.categorySvc.GetCategory(ctx, f.tree.cat)
		require.NoError(t, err)
		cat.Active = false
		require.NoError(t, h.categorySvc.UpdateCategory(ctx, cat))
		require.Empty(t, cfList(t, h.doAsUser(t, http.MethodGet, q, nil)))
		require.NotEmpty(t, cfList(t, h.do(t, http.MethodGet, q, nil)))
	})

	t.Run("the ids are still parsed before anything is answered", func(t *testing.T) {
		res := h.doAsUser(t, http.MethodGet, "/api/v1/tickets/fields?category_id=nope", nil)
		require.Equal(t, http.StatusBadRequest, res.StatusCode)
		res.Body.Close()
	})
}

func TestCreate_RequesterHiddenFieldIsNotOffered(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	f := newCFViewFixture(t, h)
	ctx := context.Background()
	body := func() map[string]any {
		return map[string]any{
			"subject": "Dock dead", "description": "x", "category_id": f.tree.cat.String(),
			"custom_fields": map[string]string{f.shown.ID.String(): "SN-1", f.offForm.ID.String(): "P1-secret"},
		}
	}
	created := func(res *http.Response) (ticket.Ticket, []map[string]any) {
		b := readAll(t, res)
		require.Equal(t, http.StatusCreated, res.StatusCode, string(b))
		var out struct {
			ticket.Ticket
			Warnings []map[string]any `json:"warnings"`
		}
		require.NoError(t, json.Unmarshal(b, &out))
		return out.Ticket, out.Warnings
	}
	held := func(tk ticket.Ticket) map[uuid.UUID]string {
		vals, err := h.customFieldSvc.ListValuesForTicket(ctx, tk.ID)
		require.NoError(t, err)
		out := map[uuid.UUID]string{}
		for _, v := range vals {
			out[v.FieldDefID] = v.Value
		}
		return out
	}

	tk, warnings := created(h.doAsUser(t, http.MethodPost, "/api/v1/tickets", body()))
	require.Equal(t, []map[string]any{{"field": customFieldsMember, "field_id": f.offForm.ID.String(), "reason": "not_offered"}}, warnings)
	require.Equal(t, map[uuid.UUID]string{f.shown.ID: "SN-1"}, held(tk), "the field the form offers is written, the other is not")

	tk, warnings = created(h.do(t, http.MethodPost, "/api/v1/tickets", body()))
	require.Empty(t, warnings)
	require.Equal(t, map[uuid.UUID]string{f.shown.ID: "SN-1", f.offForm.ID: "P1-secret"}, held(tk), "staff file every field")

	// The MCP half (F1): create_ticket is the same door, so a requester's hidden
	// field is not offered there either, and the warning is the same entry.
	t.Run("over MCP", func(t *testing.T) {
		mcpCreate := func(cred string) ticket.Ticket {
			c := mcpTransports[0].open(t, h, cred)
			args := body()
			args["custom_fields"] = map[string]any{f.shown.ID.String(): "SN-1", f.offForm.ID.String(): "P1-secret"}
			text, isErr := mcpToolText(t, c.call(t, "create_ticket", args))
			require.False(t, isErr, text)
			var out struct {
				ticket.Ticket
				Warnings []map[string]any `json:"warnings"`
			}
			require.NoError(t, json.Unmarshal([]byte(text), &out))
			if cred == h.asRequester {
				require.Equal(t, []map[string]any{{"field": customFieldsMember, "field_id": f.offForm.ID.String(), "reason": "not_offered"}}, out.Warnings)
			} else {
				require.Empty(t, out.Warnings)
			}
			return out.Ticket
		}
		require.Equal(t, map[uuid.UUID]string{f.shown.ID: "SN-1"}, held(mcpCreate(h.asRequester)))
		require.Equal(t, map[uuid.UUID]string{f.shown.ID: "SN-1", f.offForm.ID: "P1-secret"}, held(mcpCreate(h.apiKey)))
	})
}

func TestGuestFields_AnswersTheGuestFormEvenToASignedInCaller(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	newGuestFixture(t, h)

	names := func(res *http.Response) []string {
		var rows []struct {
			Name string `json:"name"`
		}
		b := readAll(t, res)
		require.Equal(t, http.StatusOK, res.StatusCode, string(b))
		require.NoError(t, json.Unmarshal(b, &rows))
		var out []string
		for _, r := range rows {
			out = append(out, r.Name)
		}
		return out
	}
	path := "/api/v1/guest/fields?category_id=" + h.catID.String()
	anon := names(h.doGuest(t, http.MethodGet, path, "", nil))
	require.ElementsMatch(t, []string{"Serial", "Colour"}, anon)
	require.ElementsMatch(t, anon, names(h.do(t, http.MethodGet, path, nil)),
		"a staff key on the public form's request still gets the guest's list: it is the guest form's answer, not the caller's")
	require.ElementsMatch(t, anon, names(h.doAsUser(t, http.MethodGet, path, nil)))
}

// The new-ticket form is the same fields for a requester over REST and MCP.
func TestFieldsParity_RESTAndMCPSameRowsForRequester(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	f := newCFViewFixture(t, h)
	setChoice(t, h, usersItemKey, true)
	m := openMCPOn(t, h, h.asRequester, mcpserver.New(h.ticketSvc, nil, h.srv, h.categorySvc, h.srv, h.srv).WithCustomFields(h.customFieldSvc))
	defer m.closeBody()

	rest := func(q string) []string {
		var ids []string
		for _, r := range cfList(t, h.doAsUser(t, http.MethodGet, "/api/v1/tickets/fields?"+q, nil)) {
			ids = append(ids, r["field_def_id"].(string))
		}
		return ids
	}
	viaMCP := func(args map[string]any) []string {
		var rows []struct {
			ID string `json:"id"`
		}
		require.NoError(t, json.Unmarshal([]byte(mcpText(t, m.call(t, "list_ticket_fields", args))), &rows))
		var ids []string
		for _, r := range rows {
			ids = append(ids, r.ID)
		}
		return ids
	}
	cat, typ, item := f.tree.cat.String(), f.tree.typ.String(), f.tree.item.String()
	for name, tc := range map[string]struct {
		q    string
		args map[string]any
	}{
		"the category":             {"category_id=" + cat, map[string]any{"category_id": cat}},
		"the category and type":    {"category_id=" + cat + "&type_id=" + typ, map[string]any{"category_id": cat, "type_id": typ}},
		"the whole classification": {"category_id=" + cat + "&type_id=" + typ + "&item_id=" + item, map[string]any{"category_id": cat, "type_id": typ, "item_id": item}},
		"an archived type":         {"category_id=" + cat + "&type_id=" + f.tree.archTyp.String(), map[string]any{"category_id": cat, "type_id": f.tree.archTyp.String()}},
	} {
		t.Run(name, func(t *testing.T) {
			require.ElementsMatch(t, rest(tc.q), viaMCP(tc.args))
		})
	}
	require.NotEmpty(t, rest("category_id="+cat))
}

func TestArchivedLevel(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	tree := buildChoiceTree(t, h)

	for name, tc := range map[string]struct {
		typ, item *uuid.UUID
		want      string
	}{
		"nothing archived":                {idp(tree.typ), idp(tree.item), ""},
		"the category alone":              {nil, nil, ""},
		"an archived type":                {idp(tree.archTyp), nil, "type"},
		"an archived item under a type":   {idp(tree.typ), idp(tree.archItem), "item"},
		"the highest level is the answer": {idp(tree.archTyp), idp(tree.archItem), "type"},
	} {
		got, err := h.ticketSvc.ArchivedLevel(ctx, tree.cat, tc.typ, tc.item)
		require.NoError(t, err, name)
		require.Equal(t, tc.want, got, name)
	}
	cat, err := h.categorySvc.GetCategory(ctx, tree.cat)
	require.NoError(t, err)
	cat.Active = false
	require.NoError(t, h.categorySvc.UpdateCategory(ctx, cat))
	got, err := h.ticketSvc.ArchivedLevel(ctx, tree.cat, idp(tree.archTyp), nil)
	require.NoError(t, err)
	require.Equal(t, "category", got)
}
