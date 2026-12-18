package customfield_test

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/customfield"
)

// What a requester is given of a field value and of a form field is a list of
// keys written down here, and a key that is on neither list fails the test: a
// member added to a type later reaches a requester only by being put on the
// allowed list on purpose (DESIGN, "What a requester sees").

func structKeys(t *testing.T, typ reflect.Type) []string {
	t.Helper()
	var out []string
	for i := range typ.NumField() {
		tag := strings.Split(typ.Field(i).Tag.Get("json"), ",")[0]
		if tag != "" && tag != "-" {
			out = append(out, tag)
		}
	}
	return out
}

func setOf(keys ...string) map[string]bool {
	m := map[string]bool{}
	for _, k := range keys {
		m[k] = true
	}
	return m
}

func classify(t *testing.T, what string, found []string, allowed, never map[string]bool) {
	t.Helper()
	for _, k := range found {
		require.True(t, allowed[k] != never[k], "%s: key %q is on neither the requester's allowed list nor its never list (or on both): decide, here, whether a requester may read it", what, k)
	}
}

func TestRequesterKeys_EveryFieldValueKeyIsClassified(t *testing.T) {
	allowed := setOf("field_def_id", "field_name", "field_type", "value")
	never := setOf("ticket_id", "options", "retired_options", "effective_max_length", "updated_at", "staff_only", "locked_once_resolved")

	// What the store's row says on the wire, and what the view can say.
	max := 10
	row, err := json.Marshal(customfield.TicketFieldValue{
		TicketID: uuid.New(), FieldDefID: uuid.New(), FieldName: "x", FieldType: customfield.FieldTypeSelect,
		Options: []string{"a"}, RetiredOptions: []string{"b"}, MaxLength: &max, StaffOnly: true, LockedOnceResolved: true, Value: "a", UpdatedAt: time.Now(),
	})
	require.NoError(t, err)
	var rowKeys map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(row, &rowKeys))
	found := structKeys(t, reflect.TypeOf(customfield.ValueView{}))
	for k := range rowKeys {
		found = append(found, k)
	}
	classify(t, "field value", found, allowed, never)

	t.Run("and a requester is given exactly the allowed ones", func(t *testing.T) {
		f := newViewFixture(t)
		f.hold(t, held{f.shown, "SN-1"})
		rows, err := f.svc.ValuesFor(context.Background(), reqItemsV, f.facts())
		require.NoError(t, err)
		require.NotEmpty(t, rows)
		for _, r := range rows {
			require.Equal(t, allowed, jsonKeys(t, r))
		}
	})
}

func TestRequesterKeys_EveryFormFieldKeyIsClassified(t *testing.T) {
	allowed := setOf("id", "field_def_id", "field_def", "scope_type", "scope_id", "visible_on_new", "required_on_new")
	never := setOf("sort_order", "visible_to_guests", "required_to_resolve")
	defAllowed := setOf("id", "name", "field_type", "options", "retired_options", "sort_order", "active", "created_at", "max_length", "effective_max_length")
	defNever := setOf("place_count", "staff_only", "locked_once_resolved") // place_count: only the admin list sets it; staff_only: a requester is never given a staff-only field, so the key is never theirs

	// The assignment as the admin routes send it, and the form field's members.
	found := structKeys(t, reflect.TypeOf(customfield.FormField{}))
	asg, err := json.Marshal(customfield.Assignment{})
	require.NoError(t, err)
	var asgKeys map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(asg, &asgKeys))
	for k := range asgKeys {
		found = append(found, k)
	}
	found = append(found, "field_def") // omitted when nil
	classify(t, "form field", found, allowed, never)

	zero := 0
	def, err := json.Marshal(customfield.FieldDef{PlaceCount: &zero, StaffOnly: true, LockedOnceResolved: true})
	require.NoError(t, err)
	var defKeys map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(def, &defKeys))
	var nested []string
	for k := range defKeys {
		nested = append(nested, k)
	}
	classify(t, "form field's field_def", nested, defAllowed, defNever)

	t.Run("and a requester is given none of the never ones", func(t *testing.T) {
		f := newViewFixture(t)
		rows, err := f.svc.FormFieldsFor(context.Background(), reqItemsV, f.cat, &f.typ, &f.item, false)
		require.NoError(t, err)
		require.NotEmpty(t, rows)
		for _, r := range rows {
			keys := jsonKeys(t, r)
			for k := range keys {
				require.True(t, allowed[k], "key %q reached a requester", k)
			}
			var m map[string]json.RawMessage
			b, _ := json.Marshal(r)
			require.NoError(t, json.Unmarshal(b, &m))
			var nestedKeys map[string]json.RawMessage
			require.NoError(t, json.Unmarshal(m["field_def"], &nestedKeys))
			for k := range nestedKeys {
				require.True(t, defAllowed[k], "field_def key %q reached a requester", k)
			}
		}
	})
}
