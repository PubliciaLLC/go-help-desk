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

// Locked once resolved (#603, B2). A field flagged locked_once_resolved is
// edited by staff until its ticket is first resolved, and by administrators
// only from then on, audited as every edit is. A requester never edits a value
// after filing (the 1.3.0 rule, unchanged). The lock is about changing a value
// after filing: at creation, and in a follow-up's copy, a locked field is
// written as any other.

// makeLocked flags a definition the fixture already created, without going
// through the service.
func makeLocked(f *rulesFixture, d customfield.FieldDef) customfield.FieldDef {
	d.LockedOnceResolved = true
	f.store.defs[d.ID] = d
	return d
}

type lockedFixture struct {
	viewFixture
	// serial is on the form at the category and locked once resolved.
	serial customfield.FieldDef
}

func newLockedFixture(t *testing.T) lockedFixture {
	t.Helper()
	f := newViewFixture(t)
	serial := f.field("s_serial", customfield.FieldTypeText, nil, customfield.CategoryScope, f.cat, true, false, false)
	return lockedFixture{viewFixture: f, serial: makeLocked(f.rulesFixture, serial)}
}

func (f lockedFixture) factsResolved(resolved bool) customfield.Facts {
	t := f.facts()
	t.Resolved = resolved
	return t
}

func TestCanEditValue_LockedOnceResolved(t *testing.T) {
	plain := customfield.FieldDef{ID: uuid.New(), Name: "Serial", FieldType: customfield.FieldTypeText, Active: true}
	locked := plain
	locked.LockedOnceResolved = true
	inactiveLocked := locked
	inactiveLocked.Active = false

	open := customfield.Facts{}
	done := customfield.Facts{Resolved: true}

	for _, tc := range []struct {
		name string
		v    viewer.Viewer
		def  customfield.FieldDef
		t    customfield.Facts
		want error
	}{
		{"staff edit a locked field until the ticket is first resolved", staffV, locked, open, nil},
		{"an administrator edits it then too", adminV, locked, open, nil},
		{"staff are refused once the ticket has been resolved", staffV, locked, done, customfield.ErrForbidden},
		{"an administrator is not", adminV, locked, done, nil},
		{"a field that is not locked stays editable by staff on a resolved ticket", staffV, plain, done, nil},
		{"and by an administrator", adminV, plain, done, nil},
		{"a requester is refused before the lock is looked at, as ever", reqV, locked, open, customfield.ErrForbidden},
		{"and after", reqItemsV, locked, done, customfield.ErrForbidden},
		{"a guest is refused", guestV, locked, open, customfield.ErrForbidden},
		// A deactivated field takes no write from anybody: still a 400, the lock does not change it.
		{"an administrator on an inactive locked field", adminV, inactiveLocked, done, customfield.ErrValidation},
		{"staff on an inactive locked field, resolved: inactive is what is wrong", staffV, inactiveLocked, done, customfield.ErrValidation},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := customfield.CanEditValue(tc.v, tc.def, tc.t)
			if tc.want == nil {
				require.NoError(t, err)
				return
			}
			require.ErrorIs(t, err, tc.want)
		})
	}

	t.Run("the refusal names the field and says who can change it", func(t *testing.T) {
		err := customfield.CanEditValue(staffV, locked, done)
		require.ErrorIs(t, err, customfield.ErrForbidden)
		require.Contains(t, err.Error(), `"Serial"`)
		require.Contains(t, err.Error(), "administrator")
	})
	t.Run("a requester still gets the old words", func(t *testing.T) {
		require.EqualError(t, customfield.CanEditValue(reqV, locked, done), "only staff can edit custom fields")
	})
}

func TestSetValues_LockedOnceResolved(t *testing.T) {
	ctx := context.Background()

	t.Run("staff write it while the ticket has never been resolved", func(t *testing.T) {
		f := newLockedFixture(t)
		require.NoError(t, f.svc.SetValues(ctx, staffV, f.factsResolved(false), map[string]string{f.serial.ID.String(): "SN-1"}))
		require.Equal(t, "SN-1", f.store.values[[2]uuid.UUID{f.ticket, f.serial.ID}])
	})

	t.Run("staff are refused once it has been, and the request is all or nothing", func(t *testing.T) {
		f := newLockedFixture(t)
		f.hold(t, held{f.serial, "SN-1"})
		f.store.audit = nil
		writes := f.store.lockedWrites
		err := f.svc.SetValues(ctx, staffV, f.factsResolved(true), map[string]string{
			f.shown.ID.String():  "changed too", // an ordinary field in the same request
			f.serial.ID.String(): "SN-2",
		})
		require.ErrorIs(t, err, customfield.ErrForbidden)
		require.Equal(t, "SN-1", f.store.values[[2]uuid.UUID{f.ticket, f.serial.ID}])
		require.NotContains(t, f.store.values, [2]uuid.UUID{f.ticket, f.shown.ID}, "the ordinary field was not written either")
		require.Empty(t, f.store.audit, "a refused write leaves no entry")
		require.Equal(t, writes, f.store.lockedWrites, "the transaction was never opened")
	})

	t.Run("an ordinary field on the same resolved ticket is still staff's", func(t *testing.T) {
		f := newLockedFixture(t)
		require.NoError(t, f.svc.SetValues(ctx, staffV, f.factsResolved(true), map[string]string{f.shown.ID.String(): "x"}))
	})

	t.Run("an administrator changes it, and the change is audited", func(t *testing.T) {
		f := newLockedFixture(t)
		f.hold(t, held{f.serial, "SN-1"})
		f.store.audit = nil
		require.NoError(t, f.svc.SetValues(ctx, adminV, f.factsResolved(true), map[string]string{f.serial.ID.String(): "SN-2"}))
		require.Equal(t, "SN-2", f.store.values[[2]uuid.UUID{f.ticket, f.serial.ID}])
		es := changed(f.store.audit)
		require.Len(t, es, 1)
		require.Equal(t, adminV.UserID, *es[0].ActorID)
		require.Equal(t, "s_serial", es[0].After["field_name"])
	})

	t.Run("a requester is refused before the body is read", func(t *testing.T) {
		f := newLockedFixture(t)
		err := f.svc.SetValues(ctx, reqItemsV, f.factsResolved(true), map[string]string{"not-an-id": "x"})
		require.Error(t, err)
		require.NotErrorIs(t, err, customfield.ErrValidation)
	})
}

func TestLocked_CreationAndFollowUpWriteItAsAnyOtherField(t *testing.T) {
	ctx := context.Background()

	t.Run("a requester files it", func(t *testing.T) {
		f := newLockedFixture(t)
		tk := uuid.New()
		w, err := f.svc.SetCreationValues(ctx, reqItemsV, tk, f.cat, nil, nil, map[string]string{f.serial.ID.String(): "SN-1"})
		require.NoError(t, err)
		require.Empty(t, w)
		require.Equal(t, "SN-1", f.store.values[[2]uuid.UUID{tk, f.serial.ID}])
	})
	t.Run("staff file it", func(t *testing.T) {
		f := newLockedFixture(t)
		tk := uuid.New()
		w, err := f.svc.SetCreationValues(ctx, staffV, tk, f.cat, nil, nil, map[string]string{f.serial.ID.String(): "SN-1"})
		require.NoError(t, err)
		require.Empty(t, w)
		require.Equal(t, "SN-1", f.store.values[[2]uuid.UUID{tk, f.serial.ID}])
	})
	t.Run("a follow-up copies it, a requester's and staff's alike", func(t *testing.T) {
		f := newLockedFixture(t)
		from := uuid.New()
		require.NoError(t, f.svc.WriteValues(ctx, from, map[uuid.UUID]string{f.serial.ID: "SN-1"}))
		for _, byRequester := range []bool{true, false} {
			to := uuid.New()
			_, err := f.svc.CopyValues(ctx, from, to, f.cat, nil, nil, byRequester)
			require.NoError(t, err)
			require.Equal(t, "SN-1", f.store.values[[2]uuid.UUID{to, f.serial.ID}])
		}
	})
}

func TestValuesFor_LockedFlagIsStaffs(t *testing.T) {
	ctx := context.Background()
	f := newLockedFixture(t)
	f.hold(t, held{f.shown, "a"}, held{f.serial, "SN-1"})

	for _, v := range []viewer.Viewer{staffV, adminV} {
		rows, err := f.svc.ValuesFor(ctx, v, f.facts())
		require.NoError(t, err)
		var found bool
		for _, r := range rows {
			if r.FieldName == "s_serial" {
				found = true
				require.True(t, r.LockedOnceResolved)
			} else {
				require.False(t, r.LockedOnceResolved)
			}
		}
		require.True(t, found)
	}
	for _, v := range []viewer.Viewer{reqItemsV, reqV} {
		rows, err := f.svc.ValuesFor(ctx, v, f.facts())
		require.NoError(t, err)
		require.Contains(t, valueNames(rows), "s_serial", "the lock does not hide a value")
		for _, r := range rows {
			require.NotContains(t, jsonKeys(t, r), "locked_once_resolved", "the rule is the administrator's business")
		}
	}
}

func TestFormFieldsFor_LockedFlagIsStaffs(t *testing.T) {
	ctx := context.Background()
	f := newLockedFixture(t)

	for _, v := range []viewer.Viewer{staffV, adminV} {
		rows, err := f.svc.FormFieldsFor(ctx, v, f.cat, &f.typ, &f.item, false)
		require.NoError(t, err)
		var found bool
		for _, r := range rows {
			if r.FieldDef.ID == f.serial.ID {
				found = true
				require.True(t, r.FieldDef.LockedOnceResolved)
			}
		}
		require.True(t, found)
	}

	for _, v := range []viewer.Viewer{reqItemsV, reqV, guestV} {
		rows, err := f.svc.FormFieldsFor(ctx, v, f.cat, &f.typ, &f.item, false)
		require.NoError(t, err)
		for _, r := range rows {
			b, err := json.Marshal(r)
			require.NoError(t, err)
			require.NotContains(t, string(b), "locked_once_resolved")
		}
	}

	t.Run("and the stored definition is not changed by stripping it", func(t *testing.T) {
		_, err := f.svc.FormFieldsFor(ctx, reqItemsV, f.cat, &f.typ, &f.item, false)
		require.NoError(t, err)
		require.True(t, f.store.defs[f.serial.ID].LockedOnceResolved)
		rows, err := f.svc.FormFieldsFor(ctx, staffV, f.cat, &f.typ, &f.item, false)
		require.NoError(t, err)
		for _, r := range rows {
			if r.FieldDef.ID == f.serial.ID {
				require.True(t, r.FieldDef.LockedOnceResolved)
			}
		}
	})
}

func TestCreateFieldDef_LockedDefaultsOff(t *testing.T) {
	ctx := context.Background()
	svc := customfield.NewService(newFakeStore())

	d, err := svc.CreateFieldDef(ctx, "Plain", customfield.FieldTypeText, nil, 1, nil)
	require.NoError(t, err)
	require.False(t, d.LockedOnceResolved, "a new field is not locked: today's behaviour, no API change")
	b, err := json.Marshal(d)
	require.NoError(t, err)
	require.NotContains(t, string(b), "locked_once_resolved", "the default adds no key")

	d, err = svc.CreateFieldDefWith(ctx, customfield.NewFieldDef{Name: "Serial", FieldType: customfield.FieldTypeText, SortOrder: 2, LockedOnceResolved: true}, nil)
	require.NoError(t, err)
	require.True(t, d.LockedOnceResolved)
}

func TestPatchFieldDef_LockedAbsentLeavesItAlone(t *testing.T) {
	ctx := context.Background()
	svc := customfield.NewService(newFakeStore())
	d, err := svc.CreateFieldDefWith(ctx, customfield.NewFieldDef{Name: "Serial", FieldType: customfield.FieldTypeText, LockedOnceResolved: true}, nil)
	require.NoError(t, err)
	name := "Serial number"
	d, err = svc.PatchFieldDef(ctx, d.ID, customfield.FieldDefPatch{Name: &name}, nil)
	require.NoError(t, err)
	require.True(t, d.LockedOnceResolved)
}

func TestAudit_LockedBothSides(t *testing.T) {
	ctx := context.Background()
	store := newFakeStore()
	svc := customfield.NewService(store)
	actor := uuid.New()
	d, err := svc.CreateFieldDef(ctx, "Serial", customfield.FieldTypeText, nil, 1, nil)
	require.NoError(t, err)
	store.audit = nil

	yes, no := true, false
	_, err = svc.PatchFieldDef(ctx, d.ID, customfield.FieldDefPatch{LockedOnceResolved: &yes}, &actor)
	require.NoError(t, err)
	es := entriesByAction(store.audit, "custom_field_lock_changed")
	require.Len(t, es, 1)
	require.Equal(t, map[string]any{"field_name": "Serial", "locked_once_resolved": false}, es[0].Before)
	require.Equal(t, map[string]any{"field_name": "Serial", "locked_once_resolved": true}, es[0].After)
	require.Equal(t, &actor, es[0].ActorID)

	store.audit = nil
	_, err = svc.PatchFieldDef(ctx, d.ID, customfield.FieldDefPatch{LockedOnceResolved: &yes}, &actor)
	require.NoError(t, err)
	require.Empty(t, entriesByAction(store.audit, "custom_field_lock_changed"), "no change, no entry")

	_, err = svc.PatchFieldDef(ctx, d.ID, customfield.FieldDefPatch{LockedOnceResolved: &no}, &actor)
	require.NoError(t, err)
	es = entriesByAction(store.audit, "custom_field_lock_changed")
	require.Len(t, es, 1)
	require.Equal(t, true, es[0].Before["locked_once_resolved"])
	require.Equal(t, false, es[0].After["locked_once_resolved"])

	t.Run("a field created locked says so, and any other reads as it always did", func(t *testing.T) {
		store.audit = nil
		_, err := svc.CreateFieldDefWith(ctx, customfield.NewFieldDef{Name: "Serial 2", FieldType: customfield.FieldTypeText, LockedOnceResolved: true}, &actor)
		require.NoError(t, err)
		es := entriesByAction(store.audit, "custom_field_created")
		require.Len(t, es, 1)
		require.Equal(t, true, es[0].After["locked_once_resolved"])

		store.audit = nil
		_, err = svc.CreateFieldDef(ctx, "Plain", customfield.FieldTypeText, nil, 1, &actor)
		require.NoError(t, err)
		es = entriesByAction(store.audit, "custom_field_created")
		require.Len(t, es, 1)
		require.NotContains(t, es[0].After, "locked_once_resolved")
	})
}
