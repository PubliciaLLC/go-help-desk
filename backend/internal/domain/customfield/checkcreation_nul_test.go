package customfield

import (
	"strings"
	"testing"

	"github.com/google/uuid"
)

// Two spellings of one field id (lower and upper case hex) both reach the same
// field. A NUL in either must refuse the create every time: valuesByID keeps the
// last entry the map yields, so reading it there gave a different answer on
// each call.
func TestCheckCreationNUL_AnySpellingOfTheIdRefuses(t *testing.T) {
	id := uuid.MustParse("0a1b2c3d-4e5f-4a6b-8c7d-9e0f1a2b3c4d")
	lower, upper := strings.ToLower(id.String()), strings.ToUpper(id.String())
	offered := []Assignment{{
		FieldDefID: id,
		FieldDef:   &FieldDef{ID: id, Name: "Notes", FieldType: FieldTypeText, Active: true},
	}}

	cases := []struct {
		name    string
		raw     map[string]string
		wantErr bool
	}{
		{"plain value in one spelling", map[string]string{lower: "fine"}, false},
		{"NUL in the lower spelling, plain in the upper", map[string]string{lower: "a\x00b", upper: "fine"}, true},
		{"NUL in the upper spelling, plain in the lower", map[string]string{lower: "fine", upper: "a\x00b"}, true},
		{"NUL in the only spelling", map[string]string{upper: "a\x00b"}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// The answer must be the same on every call, not only on one.
			for i := 0; i < 200; i++ {
				err := checkCreationNUL(offered, tc.raw)
				if (err != nil) != tc.wantErr {
					t.Fatalf("call %d: err = %v, want error %v", i, err, tc.wantErr)
				}
			}
		})
	}
}
