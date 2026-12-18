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

// Staff-only fields (#603, B1). A field flagged staff_only does not exist for a
// requester, a CC (a requester-kind viewer) or a guest: not its definition, not
// its name, not its id, not a value it holds, whether the field is attached,
// detached or deactivated. Staff and administrators see and edit it as any
// other. The rule is the field's, so it travels with every value.

// makeStaffOnly flags a definition the fixture already created (as deactivate
// does), without going through the service.
func makeStaffOnly(f *rulesFixture, d customfield.FieldDef) customfield.FieldDef {
	d.StaffOnly = true
	f.store.defs[d.ID] = d
	return d
}

type staffOnlyFixture struct {
	viewFixture
	// secret is on the form at the category, required on new, and staff only.
	secret customfield.FieldDef
}

func newStaffOnlyFixture(t *testing.T) staffOnlyFixture {
	t.Helper()
	f := newViewFixture(t)
	secret := f.field("s_secret", customfield.FieldTypeText, nil, customfield.CategoryScope, f.cat, true, true, false)
	return staffOnlyFixture{viewFixture: f, secret: makeStaffOnly(f.rulesFixture, secret)}
}

func TestReadable(t *testing.T) {
	for _, tc := range []struct {
		name      string
		v         viewer.Viewer
		staffOnly bool
		want      bool
	}{
		{"staff read a staff-only field", staffV, true, true},
		{"an administrator reads a staff-only field", adminV, true, true},
		{"a requester does not", reqItemsV, true, false},
		{"a CC (a requester-kind viewer) does not", viewer.Viewer{Kind: viewer.Requester, UserID: uuid.New(), Levels: all, CC: &viewer.CCParty{}}, true, false},
		{"a guest does not", guestV, true, false},
		{"anonymous does not", anonV, true, false},
		{"a requester reads any other field", reqItemsV, false, true},
		{"a guest reads any other field", guestV, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, customfield.Readable(tc.v, tc.staffOnly))
		})
	}
}

func TestFormFieldsFor_StaffOnly(t *testing.T) {
	ctx := context.Background()
	f := newStaffOnlyFixture(t)
	guestOffered := makeStaffOnly(f.rulesFixture, f.guest) // flagged after it was offered: a guest must still not get it

	t.Run("staff and administrators are offered it, flagged", func(t *testing.T) {
		for _, v := range []viewer.Viewer{staffV, adminV} {
			rows, err := f.svc.FormFieldsFor(ctx, v, f.cat, &f.typ, &f.item, false)
			require.NoError(t, err)
			require.Contains(t, formNames(rows), "s_secret")
			for _, r := range rows {
				if r.FieldDef.ID == f.secret.ID {
					require.True(t, r.FieldDef.StaffOnly)
				}
			}
		}
	})

	t.Run("a requester, and so a CC, is never offered it", func(t *testing.T) {
		for _, v := range []viewer.Viewer{reqItemsV, reqV, {Kind: viewer.Requester}} {
			rows, err := f.svc.FormFieldsFor(ctx, v, f.cat, &f.typ, &f.item, false)
			require.NoError(t, err)
			require.NotContains(t, formNames(rows), "s_secret")
			require.NotContains(t, formNames(rows), guestOffered.Name)
		}
	})

	t.Run("a guest is never offered it, even if an attachment still says so", func(t *testing.T) {
		rows, err := f.svc.FormFieldsFor(ctx, guestV, f.cat, nil, nil, false)
		require.NoError(t, err)
		require.NotContains(t, formNames(rows), guestOffered.Name)
		offered, err := f.svc.GuestFields(ctx, f.cat)
		require.NoError(t, err)
		for _, a := range offered {
			require.False(t, a.FieldDef.StaffOnly)
		}
	})
}

func TestFormFieldsFor_StaffOnlyKeyNeverReachesARequester(t *testing.T) {
	// A requester is never given a staff-only field, so the key is never theirs;
	// and the key is absent (not false) from every row that is not staff only, so
	// the rows a requester is given keep exactly the keys they had.
	f := newStaffOnlyFixture(t)
	rows, err := f.svc.FormFieldsFor(context.Background(), reqItemsV, f.cat, &f.typ, &f.item, false)
	require.NoError(t, err)
	require.NotEmpty(t, rows)
	for _, r := range rows {
		b, err := json.Marshal(r)
		require.NoError(t, err)
		require.NotContains(t, string(b), "staff_only")
	}
}

func TestValuesFor_StaffOnlyHiddenFromRequesterAndCC(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name  string
		setup func(f staffOnlyFixture) customfield.Facts
	}{
		{"attached", func(f staffOnlyFixture) customfield.Facts { return f.facts() }},
		{"detached from the ticket's classification", func(f staffOnlyFixture) customfield.Facts {
			return customfield.Facts{TicketID: f.ticket, CategoryID: uuid.New()} // another category: the field is attached nowhere here
		}},
		{"deactivated", func(f staffOnlyFixture) customfield.Facts {
			f.deactivate(f.secret)
			return f.facts()
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newStaffOnlyFixture(t)
			f.hold(t, held{f.shown, "SN-1"}, held{f.secret, "CANARY-STAFF-ONLY"})
			facts := tc.setup(f)
			for _, v := range []viewer.Viewer{reqItemsV, reqV, {Kind: viewer.Requester}} {
				rows, err := f.svc.ValuesFor(ctx, v, facts)
				require.NoError(t, err)
				b, _ := json.Marshal(rows)
				require.NotContains(t, string(b), "CANARY-STAFF-ONLY", "the value")
				require.NotContains(t, string(b), "s_secret", "the name")
				require.NotContains(t, string(b), f.secret.ID.String(), "the id")
			}
			for _, v := range []viewer.Viewer{staffV, adminV} {
				rows, err := f.svc.ValuesFor(ctx, v, facts)
				require.NoError(t, err)
				require.Contains(t, valueNames(rows), "s_secret", "staff and administrators read it, as any other")
				for _, r := range rows {
					if r.FieldName == "s_secret" {
						require.Equal(t, "CANARY-STAFF-ONLY", r.Value)
						require.True(t, r.StaffOnly, "the page marks it for staff")
					}
				}
			}
		})
	}
}

func TestValuesFor_StaffOnlyAcrossReclassification(t *testing.T) {
	// Reclassifying a ticket from a place that offered the field to one that
	// does not attach it must not publish what staff wrote: the rule is the
	// field's, not the place's.
	ctx := context.Background()
	f := newStaffOnlyFixture(t)
	f.hold(t, held{f.secret, "CANARY-STAFF-ONLY"})
	elsewhere := customfield.Facts{TicketID: f.ticket, CategoryID: uuid.New()}
	for _, facts := range []customfield.Facts{f.facts(), elsewhere} {
		rows, err := f.svc.ValuesFor(ctx, reqItemsV, facts)
		require.NoError(t, err)
		require.Empty(t, rows)
	}

	t.Run("and turning the flag off shows the value again", func(t *testing.T) {
		d := f.store.defs[f.secret.ID]
		d.StaffOnly = false
		f.store.defs[d.ID] = d
		rows, err := f.svc.ValuesFor(ctx, reqItemsV, elsewhere)
		require.NoError(t, err)
		require.Equal(t, []string{"s_secret"}, valueNames(rows))
	})
}

func TestCheckCreation_StaffOnlyRequiredDoesNotBindRequester(t *testing.T) {
	ctx := context.Background()
	f := newStaffOnlyFixture(t)

	has, err := f.svc.CheckCreation(ctx, reqItemsV, f.cat, nil, nil, nil)
	require.NoError(t, err, "a requester is not held to a field they are never shown")
	require.False(t, has)

	_, err = f.svc.CheckCreation(ctx, staffV, f.cat, nil, nil, nil)
	require.ErrorIs(t, err, customfield.ErrValidation, "staff filing are held to it")
	require.Contains(t, err.Error(), "s_secret")

	_, err = f.svc.CheckCreation(ctx, staffV, f.cat, nil, nil, map[string]string{f.secret.ID.String(): "x"})
	require.NoError(t, err)
}

func TestSetCreationValues_RequesterStaffOnlyIsNotWrittenAndDoesNotAnnounceItself(t *testing.T) {
	ctx := context.Background()
	f := newStaffOnlyFixture(t)
	stranger := uuid.NewString()

	tk := uuid.New()
	w, err := f.svc.SetCreationValues(ctx, reqItemsV, tk, f.cat, nil, nil,
		map[string]string{f.secret.ID.String(): "mine", stranger: "x"})
	require.NoError(t, err)
	require.NotContains(t, f.store.values, [2]uuid.UUID{tk, f.secret.ID})
	byID := map[string]customfield.Reason{}
	for _, x := range w {
		byID[x.FieldID] = x.Reason
	}
	require.Equal(t, byID[stranger], byID[f.secret.ID.String()],
		"the answer for a staff-only field is the answer for a field that is not there: it does not say the id is one")
	require.Equal(t, customfield.ReasonNotOnTicket, byID[f.secret.ID.String()])

	tk = uuid.New()
	w, err = f.svc.SetCreationValues(ctx, staffV, tk, f.cat, nil, nil, map[string]string{f.secret.ID.String(): "staff's"})
	require.NoError(t, err)
	require.Empty(t, w)
	require.Equal(t, "staff's", f.store.values[[2]uuid.UUID{tk, f.secret.ID}], "staff file it as any other field")
}

func TestCopyValues_StaffOnly(t *testing.T) {
	ctx := context.Background()
	f := newRulesFixture(t)
	secret := makeStaffOnly(f, f.field("Root cause", customfield.FieldTypeText, nil, customfield.CategoryScope, f.cat, true, false, false))
	plain := f.field("Serial", customfield.FieldTypeText, nil, customfield.CategoryScope, f.cat, true, false, false)
	from := uuid.New()
	require.NoError(t, f.svc.WriteValues(ctx, from, map[uuid.UUID]string{secret.ID: "bad cable", plain.ID: "SN-1"}))
	got := func(to, id uuid.UUID) (string, bool) { v, ok := f.store.values[[2]uuid.UUID{to, id}]; return v, ok }

	t.Run("a requester's follow-up leaves a staff-only value behind", func(t *testing.T) {
		to := uuid.New()
		_, err := f.svc.CopyValues(ctx, from, to, f.cat, nil, nil, true)
		require.NoError(t, err)
		_, ok := got(to, secret.ID)
		require.False(t, ok)
		v, _ := got(to, plain.ID)
		require.Equal(t, "SN-1", v)
	})
	t.Run("a staff member's follow-up carries it", func(t *testing.T) {
		to := uuid.New()
		_, err := f.svc.CopyValues(ctx, from, to, f.cat, nil, nil, false)
		require.NoError(t, err)
		v, _ := got(to, secret.ID)
		require.Equal(t, "bad cable", v)
	})
}

func TestGuestOffer_RefusedOnStaffOnlyField(t *testing.T) {
	ctx := context.Background()
	f := newRulesFixture(t)
	secret := makeStaffOnly(f, f.field("Root cause", customfield.FieldTypeText, nil, customfield.CategoryScope, f.cat, true, false, false))

	t.Run("attaching it to guests is refused", func(t *testing.T) {
		_, err := f.svc.Attach(ctx, customfield.Assignment{FieldDefID: secret.ID, ScopeType: customfield.TypeScope, ScopeID: uuid.New(), VisibleOnNew: true}, nil)
		require.NoError(t, err, "attached without the guest switch is fine")
		_, err = f.svc.Attach(ctx, customfield.Assignment{FieldDefID: secret.ID, ScopeType: customfield.CategoryScope, ScopeID: uuid.New(), VisibleOnNew: true, VisibleToGuests: true}, nil)
		require.ErrorIs(t, err, customfield.ErrValidation)
		require.Contains(t, err.Error(), "staff only")
	})
	t.Run("switching the guest offer on is refused", func(t *testing.T) {
		var a customfield.Assignment
		for _, x := range f.store.assignments {
			if x.FieldDefID == secret.ID && x.ScopeType == customfield.CategoryScope && x.ScopeID == f.cat {
				a = x
			}
		}
		a.VisibleToGuests = true
		err := f.svc.UpdateAssignment(ctx, a, nil)
		require.ErrorIs(t, err, customfield.ErrValidation)
		require.Contains(t, err.Error(), "staff only")
		a.VisibleToGuests = false
		require.NoError(t, f.svc.UpdateAssignment(ctx, a, nil), "other changes to the attachment still go through")
	})
}

func TestStaffOnly_RefusedWhileOfferedToGuests(t *testing.T) {
	ctx := context.Background()
	f := newRulesFixture(t)
	offered := f.field("Contact", customfield.FieldTypeText, nil, customfield.CategoryScope, f.cat, true, false, true)
	yes := true

	_, err := f.svc.PatchFieldDef(ctx, offered.ID, customfield.FieldDefPatch{StaffOnly: &yes}, nil)
	require.ErrorIs(t, err, customfield.ErrValidation)
	require.Contains(t, err.Error(), "guests", "the refusal says why")
	require.False(t, f.store.defs[offered.ID].StaffOnly, "nothing changed")

	t.Run("it goes through once no place offers it to guests", func(t *testing.T) {
		var a customfield.Assignment
		for _, x := range f.store.assignments {
			if x.FieldDefID == offered.ID {
				a = x
			}
		}
		a.VisibleToGuests = false
		require.NoError(t, f.svc.UpdateAssignment(ctx, a, nil))
		d, err := f.svc.PatchFieldDef(ctx, offered.ID, customfield.FieldDefPatch{StaffOnly: &yes}, nil)
		require.NoError(t, err)
		require.True(t, d.StaffOnly)
	})
}

func TestCreateFieldDef_StaffOnlyDefaultsOff(t *testing.T) {
	ctx := context.Background()
	svc := customfield.NewService(newFakeStore())

	d, err := svc.CreateFieldDef(ctx, "Plain", customfield.FieldTypeText, nil, 1, nil)
	require.NoError(t, err)
	require.False(t, d.StaffOnly, "a new field is for the requester and staff: today's behaviour, no API change")

	d, err = svc.CreateFieldDefWith(ctx, customfield.NewFieldDef{Name: "Cause", FieldType: customfield.FieldTypeText, SortOrder: 2, StaffOnly: true}, nil)
	require.NoError(t, err)
	require.True(t, d.StaffOnly)
}

func TestAudit_StaffOnlyBothSides(t *testing.T) {
	ctx := context.Background()
	store := newFakeStore()
	svc := customfield.NewService(store)
	actor := uuid.New()
	d, err := svc.CreateFieldDef(ctx, "Cause", customfield.FieldTypeText, nil, 1, nil)
	require.NoError(t, err)
	store.audit = nil

	yes, no := true, false
	_, err = svc.PatchFieldDef(ctx, d.ID, customfield.FieldDefPatch{StaffOnly: &yes}, &actor)
	require.NoError(t, err)
	es := entriesByAction(store.audit, "custom_field_visibility_changed")
	require.Len(t, es, 1)
	require.Equal(t, map[string]any{"field_name": "Cause", "staff_only": false}, es[0].Before)
	require.Equal(t, map[string]any{"field_name": "Cause", "staff_only": true}, es[0].After)
	require.Equal(t, &actor, es[0].ActorID)

	store.audit = nil
	_, err = svc.PatchFieldDef(ctx, d.ID, customfield.FieldDefPatch{StaffOnly: &yes}, &actor)
	require.NoError(t, err)
	require.Empty(t, entriesByAction(store.audit, "custom_field_visibility_changed"), "no change, no entry")

	_, err = svc.PatchFieldDef(ctx, d.ID, customfield.FieldDefPatch{StaffOnly: &no}, &actor)
	require.NoError(t, err)
	es = entriesByAction(store.audit, "custom_field_visibility_changed")
	require.Len(t, es, 1)
	require.Equal(t, true, es[0].Before["staff_only"])
	require.Equal(t, false, es[0].After["staff_only"])

	t.Run("a field created staff only says so in its created entry", func(t *testing.T) {
		store.audit = nil
		_, err := svc.CreateFieldDefWith(ctx, customfield.NewFieldDef{Name: "Cause 2", FieldType: customfield.FieldTypeText, StaffOnly: true}, &actor)
		require.NoError(t, err)
		es := entriesByAction(store.audit, "custom_field_created")
		require.Len(t, es, 1)
		require.Equal(t, true, es[0].After["staff_only"])

		store.audit = nil
		_, err = svc.CreateFieldDef(ctx, "Plain", customfield.FieldTypeText, nil, 1, &actor)
		require.NoError(t, err)
		es = entriesByAction(store.audit, "custom_field_created")
		require.Len(t, es, 1)
		require.NotContains(t, es[0].After, "staff_only", "a field that is not staff only reads as it always did")
	})
}

func TestRequesterKeys_StaffOnlyIsNeverOnAValueView(t *testing.T) {
	f := newStaffOnlyFixture(t)
	f.hold(t, held{f.shown, "SN-1"}, held{f.secret, "x"})
	rows, err := f.svc.ValuesFor(context.Background(), reqItemsV, f.facts())
	require.NoError(t, err)
	require.NotEmpty(t, rows)
	for _, r := range rows {
		require.NotContains(t, jsonKeys(t, r), "staff_only")
	}
}
