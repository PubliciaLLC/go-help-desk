package customfield_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/capability"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/catalogue"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/customfield"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/viewer"
)

// The viewer rules of custom fields (DESIGN: "Custom fields: the UI is the
// rule"). A requester sees what the page shows and never edits; staff see and
// edit all of it.

var (
	all    = catalogue.Levels{Types: true, Items: true}
	staffV = viewer.Viewer{Kind: viewer.Staff, UserID: uuid.New(), Levels: all}
	adminV = viewer.Viewer{Kind: viewer.Admin, UserID: uuid.New(), Levels: all}
	// A requester sees Types always and Items while users_show_items is on.
	reqV      = viewer.Viewer{Kind: viewer.Requester, UserID: uuid.New(), Levels: catalogue.Levels{Types: true}}
	reqItemsV = viewer.Viewer{Kind: viewer.Requester, UserID: uuid.New(), Levels: all}
	guestV    = viewer.Viewer{Kind: viewer.Guest, Levels: catalogue.Levels{}}
	anonV     = viewer.Viewer{}
)

// viewFixture is a ticket in a category, type and item with one field of every
// shape the rules tell apart.
type viewFixture struct {
	*rulesFixture
	typ, item, ticket uuid.UUID
	// a_shown is on the form at the category; b_offform is not; c_gone is
	// deactivated; d_guest is offered to guests; e_type and f_item are on the form
	// at the type and the item; g_typeoff is attached to the type and not on the
	// form.
	shown, offForm, gone, guest, onType, onItem, typeOff customfield.FieldDef
}

func newViewFixture(t *testing.T) viewFixture {
	t.Helper()
	f := newRulesFixture(t)
	v := viewFixture{rulesFixture: f, typ: uuid.New(), item: uuid.New(), ticket: uuid.New()}
	cat, typ, item := customfield.CategoryScope, customfield.TypeScope, customfield.ItemScope
	v.shown = f.field("a_shown", customfield.FieldTypeText, nil, cat, f.cat, true, false, false)
	v.offForm = f.field("b_offform", customfield.FieldTypeText, nil, cat, f.cat, false, false, false)
	v.gone = f.field("c_gone", customfield.FieldTypeText, nil, cat, f.cat, true, false, false)
	v.guest = f.field("d_guest", customfield.FieldTypeText, nil, cat, f.cat, true, false, true)
	v.onType = f.field("e_type", customfield.FieldTypeText, nil, typ, v.typ, true, false, false)
	v.onItem = f.field("f_item", customfield.FieldTypeText, nil, item, v.item, true, false, false)
	v.typeOff = f.field("g_typeoff", customfield.FieldTypeText, nil, typ, v.typ, false, false, false)
	f.deactivate(v.gone)
	return v
}

func (v viewFixture) facts() customfield.Facts {
	return customfield.Facts{TicketID: v.ticket, CategoryID: v.cat, TypeID: &v.typ, ItemID: &v.item}
}

// held is one value the ticket holds.
type held struct {
	def   customfield.FieldDef
	value string
}

func (v viewFixture) hold(t *testing.T, values ...held) {
	t.Helper()
	m := map[uuid.UUID]string{}
	for _, h := range values {
		m[h.def.ID] = h.value
	}
	require.NoError(t, v.svc.WriteValues(context.Background(), v.ticket, m))
}

func formNames(rows []customfield.FormField) []string {
	var out []string
	for _, r := range rows {
		out = append(out, r.FieldDef.Name)
	}
	return out
}

func jsonKeys(t *testing.T, v any) map[string]bool {
	t.Helper()
	b, err := json.Marshal(v)
	require.NoError(t, err)
	var m map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(b, &m))
	out := map[string]bool{}
	for k := range m {
		out[k] = true
	}
	return out
}

func TestFormFieldsFor_RequesterOnlyFormRows(t *testing.T) {
	ctx := context.Background()
	f := newViewFixture(t)

	t.Run("staff get every resolved assignment", func(t *testing.T) {
		for _, v := range []viewer.Viewer{staffV, adminV} {
			rows, err := f.svc.FormFieldsFor(ctx, v, f.cat, &f.typ, &f.item, false)
			require.NoError(t, err)
			require.Equal(t, []string{"a_shown", "b_offform", "c_gone", "d_guest", "e_type", "g_typeoff", "f_item"}, formNames(rows),
				"the form, the hidden and the deactivated alike: the admin and the editor read them")
		}
	})

	t.Run("a requester gets the rows the form shows, at the levels they see", func(t *testing.T) {
		rows, err := f.svc.FormFieldsFor(ctx, reqItemsV, f.cat, &f.typ, &f.item, false)
		require.NoError(t, err)
		require.Equal(t, []string{"a_shown", "d_guest", "e_type", "f_item"}, formNames(rows),
			"visible_on_new and active; not the field kept off the form, not the deactivated one")

		rows, err = f.svc.FormFieldsFor(ctx, reqV, f.cat, &f.typ, &f.item, false)
		require.NoError(t, err)
		require.Equal(t, []string{"a_shown", "d_guest", "e_type"}, formNames(rows), "no items for this requester: no field only the item supplies")

		rows, err = f.svc.FormFieldsFor(ctx, viewer.Viewer{Kind: viewer.Requester}, f.cat, &f.typ, &f.item, false)
		require.NoError(t, err)
		require.Equal(t, []string{"a_shown", "d_guest"}, formNames(rows), "no types either: the category's own")
	})

	t.Run("a requester's row has no visible_to_guests and no sort_order, a staff row has both", func(t *testing.T) {
		rows, err := f.svc.FormFieldsFor(ctx, reqV, f.cat, nil, nil, false)
		require.NoError(t, err)
		require.NotEmpty(t, rows)
		for _, r := range rows {
			k := jsonKeys(t, r)
			require.NotContains(t, k, "visible_to_guests", "which fields guests are offered is not the requester's to read")
			require.NotContains(t, k, "sort_order")
			for _, want := range []string{"id", "field_def_id", "field_def", "scope_type", "scope_id", "visible_on_new", "required_on_new"} {
				require.Contains(t, k, want, "the shape staff get, less the two")
			}
		}
		rows, err = f.svc.FormFieldsFor(ctx, staffV, f.cat, nil, nil, false)
		require.NoError(t, err)
		for _, r := range rows {
			k := jsonKeys(t, r)
			require.Contains(t, k, "visible_to_guests")
			require.Contains(t, k, "sort_order")
		}
	})

	t.Run("a guest gets the fields offered to guests, the category's own", func(t *testing.T) {
		rows, err := f.svc.FormFieldsFor(ctx, guestV, f.cat, &f.typ, &f.item, false)
		require.NoError(t, err)
		require.Equal(t, []string{"d_guest"}, formNames(rows))
	})

	t.Run("anonymous gets an error and nothing", func(t *testing.T) {
		rows, err := f.svc.FormFieldsFor(ctx, anonV, f.cat, nil, nil, false)
		require.ErrorIs(t, err, customfield.ErrForbidden)
		require.Nil(t, rows)
	})
}

func TestFormFieldsFor_ArchivedNothingForRequester(t *testing.T) {
	ctx := context.Background()
	f := newViewFixture(t)

	rows, err := f.svc.FormFieldsFor(ctx, reqItemsV, f.cat, &f.typ, &f.item, true)
	require.NoError(t, err)
	require.NotNil(t, rows, "an empty list, which is an empty JSON array and not null")
	require.Empty(t, rows, "a form under an archived category, type or item offers nothing")

	rows, err = f.svc.FormFieldsFor(ctx, guestV, f.cat, nil, nil, true)
	require.NoError(t, err)
	require.Empty(t, rows)

	rows, err = f.svc.FormFieldsFor(ctx, staffV, f.cat, &f.typ, &f.item, true)
	require.NoError(t, err)
	require.NotEmpty(t, rows, "staff are shown the fields of an archived node: they edit tickets that sit in one")
}

func valueNames(rows []customfield.ValueView) []string {
	var out []string
	for _, r := range rows {
		out = append(out, r.FieldName)
	}
	return out
}

func TestValuesFor_RequesterHeldOnlyAndKeys(t *testing.T) {
	ctx := context.Background()
	f := newViewFixture(t)
	f.hold(t, held{f.shown, "SN-1"}, held{f.offForm, "P1-secret"}, held{f.onType, "T-1"})
	// A row holding nothing: not a value, and never shown.
	f.store.values[[2]uuid.UUID{f.ticket, f.guest.ID}] = ""

	t.Run("a requester reads the values held, including a field kept off the form (DE-1b is declined)", func(t *testing.T) {
		rows, err := f.svc.ValuesFor(ctx, reqItemsV, f.facts())
		require.NoError(t, err)
		require.Equal(t, []string{"a_shown", "b_offform", "e_type"}, valueNames(rows),
			"the values that hold something, the category's fields before the type's")
		require.Equal(t, "P1-secret", rows[1].Value, "not on the new-ticket form has never meant internal (owner, 1.3.0)")
	})

	t.Run("a requester's keys are exactly field_def_id, field_name, field_type and value", func(t *testing.T) {
		rows, err := f.svc.ValuesFor(ctx, reqItemsV, f.facts())
		require.NoError(t, err)
		for _, r := range rows {
			require.Equal(t, map[string]bool{"field_def_id": true, "field_name": true, "field_type": true, "value": true}, jsonKeys(t, r))
		}
	})

	t.Run("staff get the value rows as built", func(t *testing.T) {
		for _, v := range []viewer.Viewer{staffV, adminV} {
			rows, err := f.svc.ValuesFor(ctx, v, f.facts())
			require.NoError(t, err)
			require.GreaterOrEqual(t, len(rows), 3, "the rows as the store has them")
			for _, r := range rows {
				k := jsonKeys(t, r)
				for _, want := range []string{"ticket_id", "field_def_id", "field_name", "field_type", "value", "updated_at", "effective_max_length"} {
					require.Contains(t, k, want)
				}
			}
		}
	})

	t.Run("the guest and the anonymous see no custom fields", func(t *testing.T) {
		for _, v := range []viewer.Viewer{guestV, anonV} {
			rows, err := f.svc.ValuesFor(ctx, v, f.facts())
			require.ErrorIs(t, err, customfield.ErrForbidden)
			require.Nil(t, rows)
		}
	})

	t.Run("a value on a field no longer attached is still the requester's to read, after the item level", func(t *testing.T) {
		orphan := f.svc.WriteValues(ctx, f.ticket, map[uuid.UUID]string{f.onItem.ID: "I-1"})
		require.NoError(t, orphan)
		// The ticket is now classified without its item: the field is held and not attached.
		facts := customfield.Facts{TicketID: f.ticket, CategoryID: f.cat, TypeID: &f.typ}
		rows, err := f.svc.ValuesFor(ctx, reqItemsV, facts)
		require.NoError(t, err)
		require.Equal(t, []string{"a_shown", "b_offform", "e_type", "f_item"}, valueNames(rows))
	})
}

// #711: a value on a field only a level the caller may not see supplies is not
// theirs to read.
func TestValuesFor_ItemLevelHiddenWithoutItems(t *testing.T) {
	ctx := context.Background()
	f := newViewFixture(t)
	f.hold(t, held{f.shown, "SN-1"}, held{f.onType, "T-1"}, held{f.onItem, "VIP-1"})

	for _, tc := range []struct {
		name string
		v    viewer.Viewer
		want []string
	}{
		{"staff see every level", staffV, []string{"a_shown", "e_type", "f_item"}},
		{"a requester with items", reqItemsV, []string{"a_shown", "e_type", "f_item"}},
		{"a requester without items", reqV, []string{"a_shown", "e_type"}},
		{"a requester without types", viewer.Viewer{Kind: viewer.Requester}, []string{"a_shown"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rows, err := f.svc.ValuesFor(ctx, tc.v, f.facts())
			require.NoError(t, err)
			require.Equal(t, tc.want, valueNames(rows))
		})
	}

	t.Run("a field attached at the category and the item is shown at the category when items are hidden", func(t *testing.T) {
		both := f.field("h_both", customfield.FieldTypeText, nil, customfield.CategoryScope, f.cat, true, false, false)
		_, err := f.svc.Attach(ctx, customfield.Assignment{FieldDefID: both.ID, ScopeType: customfield.ItemScope, ScopeID: f.item, VisibleOnNew: true}, nil)
		require.NoError(t, err)
		f.hold(t, held{both, "x"})
		rows, err := f.svc.ValuesFor(ctx, reqV, f.facts())
		require.NoError(t, err)
		require.Contains(t, valueNames(rows), "h_both", "the category's attachment supplies it to this caller, whatever the item says")
	})
}

// #711, the rest of it: a value is held on the ticket, not on the classification,
// so it outlives a reclassification. A viewer who cannot see a level must not be
// told what a field attached at that level says, whether or not the ticket still
// carries the item that supplied it: the field's name and its value would say
// what the item was. A field attached nowhere has no level to hide behind, and
// keeps showing (the owner declined DE-1b: not being on a form is not "internal").
func TestValuesFor_HeldValueOnAFieldStillAttachedAtAHiddenLevel(t *testing.T) {
	ctx := context.Background()
	f := newViewFixture(t)
	otherItem, otherType := uuid.New(), uuid.New()
	f.hold(t, held{f.shown, "SN-1"}, held{f.onType, "T-1"}, held{f.onItem, "VIP-1"})

	reclassified := customfield.Facts{TicketID: f.ticket, CategoryID: f.cat, TypeID: &f.typ, ItemID: &otherItem}
	itemCleared := customfield.Facts{TicketID: f.ticket, CategoryID: f.cat, TypeID: &f.typ}
	typeChanged := customfield.Facts{TicketID: f.ticket, CategoryID: f.cat, TypeID: &otherType}
	noTypes := viewer.Viewer{Kind: viewer.Requester, UserID: uuid.New()}

	for _, tc := range []struct {
		name  string
		v     viewer.Viewer
		facts customfield.Facts
		want  []string
	}{
		{"reclassified to another item, items hidden: the old item's field is not shown", reqV, reclassified, []string{"a_shown", "e_type"}},
		{"item cleared, items hidden", reqV, itemCleared, []string{"a_shown", "e_type"}},
		{"reclassified to another type, types hidden: neither the old type's field nor the item's", noTypes, typeChanged, []string{"a_shown"}},
		{"items visible: the old item's field is a field the ticket holds, and shows", reqItemsV, reclassified, []string{"a_shown", "e_type", "f_item"}},
		{"staff see what the ticket holds", staffV, reclassified, []string{"a_shown", "e_type", "f_item"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rows, err := f.svc.ValuesFor(ctx, tc.v, tc.facts)
			require.NoError(t, err)
			require.Equal(t, tc.want, valueNames(rows))
		})
	}

	t.Run("a field attached nowhere keeps showing, items hidden or not", func(t *testing.T) {
		d, err := f.svc.CreateFieldDef(ctx, "z_orphan", customfield.FieldTypeText, nil, 1, nil)
		require.NoError(t, err)
		require.NoError(t, f.svc.WriteValues(ctx, f.ticket, map[uuid.UUID]string{d.ID: "kept"}))
		rows, err := f.svc.ValuesFor(ctx, reqV, reclassified)
		require.NoError(t, err)
		require.Contains(t, valueNames(rows), "z_orphan")
	})

	t.Run("a field detached from its item is attached nowhere, and shows", func(t *testing.T) {
		d := f.field("y_detached", customfield.FieldTypeText, nil, customfield.ItemScope, f.item, true, false, false)
		require.NoError(t, f.svc.WriteValues(ctx, f.ticket, map[uuid.UUID]string{d.ID: "was here"}))
		rows, err := f.svc.ValuesFor(ctx, reqV, reclassified)
		require.NoError(t, err)
		require.NotContains(t, valueNames(rows), "y_detached", "still attached at the item: hidden")
		for id, a := range f.store.assignments {
			if a.FieldDefID == d.ID {
				require.NoError(t, f.svc.DeleteAssignment(ctx, id, nil))
			}
		}
		rows, err = f.svc.ValuesFor(ctx, reqV, reclassified)
		require.NoError(t, err)
		require.Contains(t, valueNames(rows), "y_detached", "attached nowhere: nothing to hide it behind")
	})

	t.Run("a field also attached at a level the viewer sees is shown through it", func(t *testing.T) {
		both := f.field("x_both", customfield.FieldTypeText, nil, customfield.CategoryScope, f.cat, true, false, false)
		_, err := f.svc.Attach(ctx, customfield.Assignment{FieldDefID: both.ID, ScopeType: customfield.ItemScope, ScopeID: f.item, VisibleOnNew: true}, nil)
		require.NoError(t, err)
		require.NoError(t, f.svc.WriteValues(ctx, f.ticket, map[uuid.UUID]string{both.ID: "x"}))
		rows, err := f.svc.ValuesFor(ctx, reqV, reclassified)
		require.NoError(t, err)
		require.Contains(t, valueNames(rows), "x_both")
	})
}

func TestCanEditValue(t *testing.T) {
	active := customfield.FieldDef{ID: uuid.New(), Name: "Serial", FieldType: customfield.FieldTypeText, Active: true}
	inactive := active
	inactive.Active = false

	for _, tc := range []struct {
		name string
		v    viewer.Viewer
		def  customfield.FieldDef
		want error
	}{
		{"staff on an active field", staffV, active, nil},
		{"admin on an active field", adminV, active, nil},
		{"requester", reqV, active, customfield.ErrForbidden},
		{"requester items", reqItemsV, active, customfield.ErrForbidden},
		{"guest", guestV, active, customfield.ErrForbidden},
		{"anonymous", anonV, active, customfield.ErrForbidden},
		// A deactivated field takes no write from anybody, and is a 400 as it always was.
		{"staff on an inactive field", staffV, inactive, customfield.ErrValidation},
		{"admin on an inactive field", adminV, inactive, customfield.ErrValidation},
		{"a requester is refused before the field is looked at", reqV, inactive, customfield.ErrForbidden},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := customfield.CanEditValue(tc.v, tc.def, customfield.Facts{})
			if tc.want == nil {
				require.NoError(t, err)
				return
			}
			require.ErrorIs(t, err, tc.want)
		})
	}
	err := customfield.CanEditValue(reqV, active, customfield.Facts{})
	require.EqualError(t, err, "only staff can edit custom fields", "the words DESIGN gives the 403")
}

// The door's own refusal is the capability's, untouched: its words are the
// table cell's, and the handler maps it as it maps every capability refusal.
// customfield.ErrForbidden is for the three rules that are the field rules'.
func TestRequireWrite_IsTheCapabilityRefusalUntouched(t *testing.T) {
	for _, v := range []viewer.Viewer{reqV, reqItemsV} {
		err := customfield.RequireWrite(v)
		require.ErrorIs(t, err, capability.ErrForbidden)
		require.NotErrorIs(t, err, customfield.ErrForbidden)
		var ref capability.Refusal
		require.ErrorAs(t, err, &ref)
		require.Equal(t, "only staff can edit custom fields", ref.Msg)
	}
	require.NoError(t, customfield.RequireWrite(staffV))
	require.NoError(t, customfield.RequireWrite(adminV))
}

func TestSetValues_RefusesRequesterBeforeParsing(t *testing.T) {
	f := newViewFixture(t)
	f.store.audit = nil
	for _, v := range []viewer.Viewer{reqV, reqItemsV, guestV, anonV} {
		err := f.svc.SetValues(context.Background(), v, f.facts(), map[string]string{"not-an-id": "x"})
		require.ErrorIs(t, err, capability.ErrForbidden, "a refusal first: parsing would say what a field is")
		require.NotErrorIs(t, err, customfield.ErrValidation)
	}
	require.Zero(t, f.store.lockedWrites)
	require.Empty(t, f.store.audit)
}

func changed(es []audit.Entry) []audit.Entry { return entriesByAction(es, "custom_field_changed") }

func TestSetValues_AuditsEachChangedField(t *testing.T) {
	ctx := context.Background()
	f := newViewFixture(t)
	f.hold(t, held{f.offForm, "old"})
	f.store.audit = nil

	err := f.svc.SetValues(ctx, staffV, f.facts(), map[string]string{
		f.shown.ID.String():   "SN-1", // set
		f.offForm.ID.String(): "new",  // replaced
		f.onType.ID.String():  "",     // cleared where nothing was: not a change
	})
	require.NoError(t, err)
	require.Equal(t, "SN-1", f.store.values[[2]uuid.UUID{f.ticket, f.shown.ID}])

	es := changed(f.store.audit)
	require.Len(t, es, 2, "one entry per changed field, and none for the field that stayed empty")
	byField := map[string]audit.Entry{}
	for _, e := range es {
		require.Equal(t, "ticket", e.EntityType)
		require.Equal(t, f.ticket, e.EntityID)
		require.NotNil(t, e.ActorID)
		require.Equal(t, staffV.UserID, *e.ActorID)
		byField[e.After["field_name"].(string)] = e
	}
	set := byField["a_shown"]
	require.Equal(t, map[string]any{"field_def_id": f.shown.ID.String(), "field_name": "a_shown", "value_set": false}, set.Before)
	require.Equal(t, map[string]any{"field_def_id": f.shown.ID.String(), "field_name": "a_shown", "value_set": true}, set.After)
	repl := byField["b_offform"]
	require.Equal(t, true, repl.Before["value_set"])
	require.Equal(t, true, repl.After["value_set"], "replaced: held a value before and after")

	for _, e := range es {
		for _, side := range []map[string]any{e.Before, e.After} {
			for k, v := range side {
				require.NotContains(t, []any{"SN-1", "new", "old"}, v, "key %q: the value is free text and is never written", k)
			}
			require.Len(t, side, 3, "field_def_id, field_name, value_set and nothing else")
		}
	}

	t.Run("a clear says the value is no longer set", func(t *testing.T) {
		f.store.audit = nil
		require.NoError(t, f.svc.SetValues(ctx, adminV, f.facts(), map[string]string{f.shown.ID.String(): ""}))
		es := changed(f.store.audit)
		require.Len(t, es, 1)
		require.Equal(t, true, es[0].Before["value_set"])
		require.Equal(t, false, es[0].After["value_set"])
		require.NotContains(t, f.store.values, [2]uuid.UUID{f.ticket, f.shown.ID})
	})
}

func TestSetValues_NoChangeNoEntry(t *testing.T) {
	ctx := context.Background()
	f := newViewFixture(t)
	f.hold(t, held{f.shown, "SN-1"})
	f.store.audit = nil

	require.NoError(t, f.svc.SetValues(ctx, staffV, f.facts(), map[string]string{
		f.shown.ID.String():   "SN-1", // the same
		f.offForm.ID.String(): "",     // clearing nothing
	}))
	require.Empty(t, f.store.audit)

	require.NoError(t, f.svc.SetValues(ctx, staffV, f.facts(), nil))
	require.Empty(t, f.store.audit, "an empty request is nothing")

	// A number written with spaces is stored trimmed: the same value is no change.
	num := f.field("n_num", customfield.FieldTypeNumber, nil, customfield.CategoryScope, f.cat, true, false, false)
	f.hold(t, held{num, "1.5"})
	f.store.audit = nil
	require.NoError(t, f.svc.SetValues(ctx, staffV, f.facts(), map[string]string{num.ID.String(): " 1.5 "}))
	require.Empty(t, f.store.audit, "judged on what is stored, not on what was typed")
}

func TestSetValues_OrderOfRefusals(t *testing.T) {
	ctx := context.Background()
	f := newViewFixture(t)
	f.hold(t, held{f.shown, "keep"})
	f.store.audit = nil
	upper := f.shown.ID.String()
	other := f.onType.ID.String()

	missing := uuid.NewString()
	tooLong := strings.Repeat("a", 300)
	for _, tc := range []struct {
		name string
		raw  map[string]string
		want string // the refusal that wins: the others in the body are never reached
	}{
		{"an id that is not one", map[string]string{"nope": "x", other: "y"}, "invalid field_def_id: nope"},
		{"two spellings of one id", map[string]string{upper: "x", "{" + upper + "}": "y"}, "field_def_id is listed twice"},
		{"a field the ticket does not have", map[string]string{missing: "x", other: "y"}, "field_def_id is not a field on this ticket: " + missing},
		{"an inactive field", map[string]string{f.gone.ID.String(): "x", other: "y"}, "is deactivated"},
		{"a value the field refuses", map[string]string{other: "y", upper: tooLong}, "is too long"},

		// Two faults in one body: the earlier step is the one the caller is told.
		{"a bad id before a duplicate", map[string]string{"nope": "x", upper: "x", "{" + upper + "}": "y"}, "invalid field_def_id: nope"},
		{"a duplicate before a field the ticket does not have", map[string]string{missing: "z", upper: "x", "{" + upper + "}": "y"}, "field_def_id is listed twice"},
		{"a bad id before a field the ticket does not have", map[string]string{"nope": "x", missing: "z"}, "invalid field_def_id: nope"},
		{"a field the ticket does not have before an inactive one", map[string]string{missing: "x", f.gone.ID.String(): "y"}, "is not a field on this ticket"},
		{"a field the ticket does not have before a refused value", map[string]string{missing: "x", upper: tooLong}, "is not a field on this ticket"},
		{"an inactive field before a refused value", map[string]string{f.gone.ID.String(): "x", upper: tooLong}, "is deactivated"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := f.svc.SetValues(ctx, staffV, f.facts(), tc.raw)
			require.ErrorIs(t, err, customfield.ErrValidation, "a 400, and for every entry or none")
			require.ErrorContains(t, err, tc.want, "which refusal wins is the order")
			require.Equal(t, "keep", f.store.values[[2]uuid.UUID{f.ticket, f.shown.ID}])
			require.NotContains(t, f.store.values, [2]uuid.UUID{f.ticket, f.onType.ID}, "all or nothing")
			require.Empty(t, f.store.audit, "an entry for a change that did not happen is a lie")
		})
	}

	t.Run("a field only the item supplies is not on a ticket that has no item", func(t *testing.T) {
		facts := customfield.Facts{TicketID: f.ticket, CategoryID: f.cat, TypeID: &f.typ}
		err := f.svc.SetValues(ctx, staffV, facts, map[string]string{f.onItem.ID.String(): "x"})
		require.ErrorIs(t, err, customfield.ErrValidation)
	})
}

func TestSetCreationValues_RequesterHiddenFieldIsNotOffered(t *testing.T) {
	ctx := context.Background()
	f := newViewFixture(t)
	raw := func() map[string]string {
		return map[string]string{
			f.shown.ID.String():   "SN-1",
			f.offForm.ID.String(): "P1-secret",
			f.onItem.ID.String():  "VIP-1",
		}
	}

	t.Run("a requester's value for a field the form does not show is not written, and says so", func(t *testing.T) {
		tk := uuid.New()
		w, err := f.svc.SetCreationValues(ctx, reqItemsV, tk, f.cat, &f.typ, &f.item, raw())
		require.NoError(t, err)
		require.Equal(t, []customfield.Warning{{FieldID: f.offForm.ID.String(), Reason: customfield.ReasonNotOffered}}, w)
		require.Equal(t, "SN-1", f.store.values[[2]uuid.UUID{tk, f.shown.ID}])
		require.Equal(t, "VIP-1", f.store.values[[2]uuid.UUID{tk, f.onItem.ID}])
		require.NotContains(t, f.store.values, [2]uuid.UUID{tk, f.offForm.ID})
	})

	t.Run("a field the ticket does not have is still not_on_ticket", func(t *testing.T) {
		tk := uuid.New()
		stranger := uuid.NewString()
		w, err := f.svc.SetCreationValues(ctx, reqItemsV, tk, f.cat, nil, nil, map[string]string{stranger: "x"})
		require.NoError(t, err)
		require.Equal(t, []customfield.Warning{{FieldID: stranger, Reason: customfield.ReasonNotOnTicket}}, w)
	})

	t.Run("staff file the field the form does not show", func(t *testing.T) {
		tk := uuid.New()
		w, err := f.svc.SetCreationValues(ctx, staffV, tk, f.cat, &f.typ, &f.item, raw())
		require.NoError(t, err)
		require.Empty(t, w)
		require.Equal(t, "P1-secret", f.store.values[[2]uuid.UUID{tk, f.offForm.ID}])
	})

	t.Run("a requester who cannot see items cannot fill an item's field", func(t *testing.T) {
		tk := uuid.New()
		w, err := f.svc.SetCreationValues(ctx, reqV, tk, f.cat, &f.typ, &f.item, map[string]string{f.onItem.ID.String(): "VIP-1"})
		require.NoError(t, err)
		require.Equal(t, []customfield.Warning{{FieldID: f.onItem.ID.String(), Reason: customfield.ReasonNotOnTicket}}, w,
			"as it is not on the ticket they can see: the answer does not say which item it carries")
	})

	t.Run("creation writes no audit entry of its own: the values are part of created", func(t *testing.T) {
		f.store.audit = nil
		_, err := f.svc.SetCreationValues(ctx, staffV, uuid.New(), f.cat, nil, nil, map[string]string{f.shown.ID.String(): "x"})
		require.NoError(t, err)
		require.Empty(t, changed(f.store.audit))
	})
}

func TestCheckCreation_RequesterIsJudgedOverTheFormOnly(t *testing.T) {
	ctx := context.Background()
	f := newViewFixture(t)
	long := strings.Repeat("a", 300)

	_, err := f.svc.CheckCreation(ctx, staffV, f.cat, nil, nil, map[string]string{f.offForm.ID.String(): long})
	require.ErrorIs(t, err, customfield.ErrValidation, "staff are held to every field's limit")

	_, err = f.svc.CheckCreation(ctx, reqV, f.cat, nil, nil, map[string]string{f.offForm.ID.String(): long})
	require.NoError(t, err, "a field the form does not offer a requester is not one their request is judged by: creation warns")

	_, err = f.svc.CheckCreation(ctx, reqV, f.cat, nil, nil, map[string]string{f.shown.ID.String(): long})
	require.ErrorIs(t, err, customfield.ErrValidation)

	t.Run("required is judged over what the viewer is offered", func(t *testing.T) {
		f.field("r_req", customfield.FieldTypeText, nil, customfield.TypeScope, f.typ, true, true, false)
		has, err := f.svc.CheckCreation(ctx, reqItemsV, f.cat, &f.typ, nil, nil)
		require.ErrorIs(t, err, customfield.ErrValidation)
		require.True(t, has)
		// A requester who cannot see types is not asked for the type's field.
		has, err = f.svc.CheckCreation(ctx, viewer.Viewer{Kind: viewer.Requester}, f.cat, &f.typ, nil, nil)
		require.NoError(t, err)
		require.False(t, has)
	})
}
