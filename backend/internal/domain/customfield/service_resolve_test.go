package customfield_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/customfield"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/viewer"
)

// Required to resolve (#603, B3). It belongs to the place, as required_on_new
// does: the most specific attachment of a field on the ticket's classification
// decides. A ticket moved by a person from an open status into Resolved or
// Closed must hold a value for each active field whose place says so. Whose move
// it is and which moves count is the ticket service's (it asks this); what is
// missing is this package's.

// requireResolve attaches a fresh field at scope, with required_to_resolve set as
// asked, and returns it.
func requireResolve(t *testing.T, f *rulesFixture, name string, scope customfield.ScopeType, scopeID uuid.UUID, req bool) customfield.FieldDef {
	t.Helper()
	ctx := context.Background()
	d, err := f.svc.CreateFieldDef(ctx, name, customfield.FieldTypeText, nil, 1, nil)
	require.NoError(t, err)
	_, err = f.svc.Attach(ctx, customfield.Assignment{
		FieldDefID: d.ID, ScopeType: scope, ScopeID: scopeID, SortOrder: 1, RequiredToResolve: req,
	}, nil)
	require.NoError(t, err)
	return d
}

func TestMissingToResolve(t *testing.T) {
	ctx := context.Background()
	typ, item, tk := uuid.New(), uuid.New(), uuid.New()

	type fixture struct {
		f                                           *rulesFixture
		cause, notes, gone, onType, onItem, staffer customfield.FieldDef
	}
	build := func(t *testing.T) fixture {
		f := newRulesFixture(t)
		x := fixture{f: f}
		x.cause = requireResolve(t, f, "Root cause", customfield.CategoryScope, f.cat, true)
		x.notes = requireResolve(t, f, "Notes", customfield.CategoryScope, f.cat, false)
		x.gone = requireResolve(t, f, "Retired", customfield.CategoryScope, f.cat, true)
		f.deactivate(x.gone)
		x.onType = requireResolve(t, f, "Fix", customfield.TypeScope, typ, true)
		x.onItem = requireResolve(t, f, "Part", customfield.ItemScope, item, true)
		x.staffer = requireResolve(t, f, "Internal", customfield.CategoryScope, f.cat, true)
		x.staffer.StaffOnly = true
		x.staffer.LockedOnceResolved = true
		f.store.defs[x.staffer.ID] = x.staffer
		return x
	}
	facts := func(x fixture, typeID, itemID *uuid.UUID) customfield.Facts {
		return customfield.Facts{TicketID: tk, CategoryID: x.f.cat, TypeID: typeID, ItemID: itemID}
	}
	set := func(x fixture, d customfield.FieldDef, v string) { x.f.store.values[[2]uuid.UUID{tk, d.ID}] = v }

	for _, tc := range []struct {
		name   string
		hold   func(x fixture)
		typeID *uuid.UUID
		itemID *uuid.UUID
		want   []string
	}{
		{"nothing held: every required field is named, in the order the form lists them (category, type, item)",
			func(fixture) {}, &typ, &item, []string{"Internal", "Root cause", "Fix", "Part"}},
		{"a value for each clears them",
			func(x fixture) {
				set(x, x.cause, "a")
				set(x, x.onType, "b")
				set(x, x.onItem, "c")
				set(x, x.staffer, "d")
			}, &typ, &item, nil},
		{"spaces are no value",
			func(x fixture) {
				set(x, x.cause, "   ")
				set(x, x.onType, "b")
				set(x, x.onItem, "c")
				set(x, x.staffer, "d")
			}, &typ, &item, []string{"Root cause"}},
		{"a field that is not required to resolve is never named",
			func(x fixture) {
				set(x, x.cause, "a")
				set(x, x.staffer, "d")
			}, nil, nil, nil},
		{"a type's field is not required on a ticket without that type",
			func(x fixture) { set(x, x.staffer, "d") }, nil, nil, []string{"Root cause"}},
		{"an item's field is not required without the item",
			func(x fixture) { set(x, x.staffer, "d") }, &typ, nil, []string{"Root cause", "Fix"}},
		{"a staff-only, locked field counts: the gate is not a requester's form",
			func(x fixture) { set(x, x.cause, "a") }, nil, nil, []string{"Internal"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			x := build(t)
			tc.hold(x)
			got, err := x.f.svc.MissingToResolve(ctx, facts(x, tc.typeID, tc.itemID))
			require.NoError(t, err)
			require.Equal(t, tc.want, got)
		})
	}

	t.Run("the most specific place wins: an item that does not require it frees a field its category requires", func(t *testing.T) {
		f := newRulesFixture(t)
		d, err := f.svc.CreateFieldDef(ctx, "Root cause", customfield.FieldTypeText, nil, 1, nil)
		require.NoError(t, err)
		_, err = f.svc.Attach(ctx, customfield.Assignment{FieldDefID: d.ID, ScopeType: customfield.CategoryScope, ScopeID: f.cat, RequiredToResolve: true}, nil)
		require.NoError(t, err)
		_, err = f.svc.Attach(ctx, customfield.Assignment{FieldDefID: d.ID, ScopeType: customfield.ItemScope, ScopeID: item}, nil)
		require.NoError(t, err)

		got, err := f.svc.MissingToResolve(ctx, customfield.Facts{TicketID: tk, CategoryID: f.cat, ItemID: &item})
		require.NoError(t, err)
		require.Empty(t, got, "the item's own place says no")
		got, err = f.svc.MissingToResolve(ctx, customfield.Facts{TicketID: tk, CategoryID: f.cat})
		require.NoError(t, err)
		require.Equal(t, []string{"Root cause"}, got, "and the category's says yes where the ticket has no item")
	})

	t.Run("a value on a field no longer attached is not required, and one that is held elsewhere does not count", func(t *testing.T) {
		x := build(t)
		other := x.f.field("Elsewhere", customfield.FieldTypeText, nil, customfield.CategoryScope, uuid.New(), true, false, false)
		set(x, other, "x")
		got, err := x.f.svc.MissingToResolve(ctx, facts(x, nil, nil))
		require.NoError(t, err)
		require.Equal(t, []string{"Internal", "Root cause"}, got)
	})
}

func TestCheckToResolve_Words(t *testing.T) {
	ctx := context.Background()
	f := newRulesFixture(t)
	requireResolve(t, f, "Root cause", customfield.CategoryScope, f.cat, true)
	tk := uuid.New()
	facts := customfield.Facts{TicketID: tk, CategoryID: f.cat}

	t.Run("one field", func(t *testing.T) {
		err := f.svc.CheckToResolve(ctx, facts)
		require.ErrorIs(t, err, customfield.ErrValidation, "a 400 bad_request")
		require.EqualError(t, err, `custom field "Root cause" is required to resolve this ticket`)
	})
	t.Run("several", func(t *testing.T) {
		requireResolve(t, f, "Fix", customfield.CategoryScope, f.cat, true)
		err := f.svc.CheckToResolve(ctx, facts)
		require.ErrorIs(t, err, customfield.ErrValidation)
		require.EqualError(t, err, `custom fields are required to resolve this ticket: "Fix", "Root cause"`)
	})
	t.Run("none missing", func(t *testing.T) {
		for _, d := range f.store.defs {
			f.store.values[[2]uuid.UUID{tk, d.ID}] = "x"
		}
		require.NoError(t, f.svc.CheckToResolve(ctx, facts))
	})
}

func TestAttach_RequiredToResolveIsStoredAndDefaultsOff(t *testing.T) {
	ctx := context.Background()
	f := newRulesFixture(t)
	d, err := f.svc.CreateFieldDef(ctx, "Root cause", customfield.FieldTypeText, nil, 1, nil)
	require.NoError(t, err)

	a, err := f.svc.CreateAssignment(ctx, d.ID, customfield.CategoryScope, f.cat, 1, true, false, nil)
	require.NoError(t, err)
	require.False(t, a.RequiredToResolve, "a place created the old way does not gate a resolve: no API change")

	a.RequiredToResolve = true
	require.NoError(t, f.svc.UpdateAssignment(ctx, a, nil))
	got, err := f.svc.GetAssignment(ctx, a.ID)
	require.NoError(t, err)
	require.True(t, got.RequiredToResolve)

	b, err := json.Marshal(got)
	require.NoError(t, err)
	require.Contains(t, string(b), `"required_to_resolve":true`, "the admin routes send it")
}

func TestAudit_RequiredToResolveBothSides(t *testing.T) {
	ctx := context.Background()
	f := newRulesFixture(t)
	actor := uuid.New()
	d, err := f.svc.CreateFieldDef(ctx, "Root cause", customfield.FieldTypeText, nil, 1, nil)
	require.NoError(t, err)

	t.Run("attached without it reads as it always did", func(t *testing.T) {
		f.store.audit = nil
		a, err := f.svc.Attach(ctx, customfield.Assignment{FieldDefID: d.ID, ScopeType: customfield.CategoryScope, ScopeID: f.cat}, &actor)
		require.NoError(t, err)
		es := entriesByAction(f.store.audit, "custom_field_attached")
		require.Len(t, es, 1)
		require.NotContains(t, es[0].After, "required_to_resolve")

		f.store.audit = nil
		a.RequiredToResolve = true
		require.NoError(t, f.svc.UpdateAssignment(ctx, a, &actor))
		es = entriesByAction(f.store.audit, "custom_field_attachment_changed")
		require.Len(t, es, 1, "turning it on is a change someone will want to find")
		require.Equal(t, false, es[0].Before["required_to_resolve"])
		require.Equal(t, true, es[0].After["required_to_resolve"])
		require.Equal(t, &actor, es[0].ActorID)

		f.store.audit = nil
		require.NoError(t, f.svc.UpdateAssignment(ctx, a, &actor))
		require.Empty(t, f.store.audit, "no change, no entry")

		a.RequiredToResolve = false
		require.NoError(t, f.svc.UpdateAssignment(ctx, a, &actor))
		es = entriesByAction(f.store.audit, "custom_field_attachment_changed")
		require.Len(t, es, 1)
		require.Equal(t, true, es[0].Before["required_to_resolve"])
		require.Equal(t, false, es[0].After["required_to_resolve"])
	})

	t.Run("attached with it says so, and so does detaching it", func(t *testing.T) {
		d2, err := f.svc.CreateFieldDef(ctx, "Fix", customfield.FieldTypeText, nil, 2, nil)
		require.NoError(t, err)
		f.store.audit = nil
		a, err := f.svc.Attach(ctx, customfield.Assignment{FieldDefID: d2.ID, ScopeType: customfield.CategoryScope, ScopeID: f.cat, RequiredToResolve: true}, &actor)
		require.NoError(t, err)
		es := entriesByAction(f.store.audit, "custom_field_attached")
		require.Len(t, es, 1)
		require.Equal(t, true, es[0].After["required_to_resolve"])

		f.store.audit = nil
		require.NoError(t, f.svc.DeleteAssignment(ctx, a.ID, &actor))
		es = entriesByAction(f.store.audit, "custom_field_detached")
		require.Len(t, es, 1)
		require.Equal(t, true, es[0].Before["required_to_resolve"])
	})
}

// The administrator's setting is the administrator's business: a requester, a CC
// and a guest are never sent it, and a member of staff is, on the form rows.
func TestFormFieldsFor_RequiredToResolveIsStaffs(t *testing.T) {
	ctx := context.Background()
	f := newViewFixture(t)
	gate := f.shown
	for id, asg := range f.store.assignments {
		if asg.FieldDefID == gate.ID {
			asg.RequiredToResolve = true
			f.store.assignments[id] = asg
		}
	}

	staffRows, err := f.svc.FormFieldsFor(ctx, staffV, f.cat, &f.typ, &f.item, false)
	require.NoError(t, err)
	var seen bool
	for _, r := range staffRows {
		require.NotNil(t, r.RequiredToResolve, "staff are given the member on every row")
		if r.FieldDefID == gate.ID {
			seen = true
			require.True(t, *r.RequiredToResolve)
		} else {
			require.False(t, *r.RequiredToResolve)
		}
	}
	require.True(t, seen)

	for name, v := range map[string]viewer.Viewer{"requester": reqItemsV, "requester at category only": reqV, "guest": guestV} {
		rows, err := f.svc.FormFieldsFor(ctx, v, f.cat, &f.typ, &f.item, false)
		require.NoError(t, err, name)
		for _, r := range rows {
			require.NotContains(t, jsonKeys(t, r), "required_to_resolve", name)
		}
	}
}
