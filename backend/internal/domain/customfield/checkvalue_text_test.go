package customfield

import "testing"

// A text value Postgres cannot hold (a NUL, or bytes that are not UTF-8) is
// refused as not saved, by checkValue, which every door asks. Written, it
// faulted the insert (SQLSTATE 22021) and dropped the request's values with an
// ERROR line; a guest was answered 201 for it.
func TestCheckValue_NotStorableTextIsNotSaved(t *testing.T) {
	def := FieldDef{Name: "Notes", FieldType: FieldTypeText, Active: true}
	for _, v := range []string{"a\x00b", "\xff"} {
		if _, reason := checkValue(def, v); reason != ReasonNotSaved {
			t.Errorf("checkValue(%q): reason %q, want %q", v, reason, ReasonNotSaved)
		}
	}
	if _, reason := checkValue(def, "a b"); reason != "" {
		t.Errorf("checkValue of plain text: reason %q, want none", reason)
	}
}
