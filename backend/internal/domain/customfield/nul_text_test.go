package customfield_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/customfield"
)

// A NUL in a field's name or in any option is ErrValidation on create and on
// change, whatever the type: Postgres cannot store the character, and the
// options column is jsonb, which cannot hold it either (J4).
func TestFieldDef_NULInNameOrOptionIsErrValidation(t *testing.T) {
	ctx := context.Background()
	svc := customfield.NewService(newFakeStore())

	text, err := svc.CreateFieldDef(ctx, "Serial", customfield.FieldTypeText, nil, 1, nil)
	require.NoError(t, err)
	sel, err := svc.CreateFieldDef(ctx, "Pick", customfield.FieldTypeSelect, []string{"a"}, 1, nil)
	require.NoError(t, err)

	nul := "a\x00b"
	nameNUL := func(s string) *string { return &s }
	cases := map[string]func() error{
		"create name": func() error {
			_, err := svc.CreateFieldDef(ctx, nul, customfield.FieldTypeText, nil, 1, nil)
			return err
		},
		"create select option": func() error {
			_, err := svc.CreateFieldDef(ctx, "P", customfield.FieldTypeSelect, []string{nul}, 1, nil)
			return err
		},
		"create text option": func() error {
			_, err := svc.CreateFieldDef(ctx, "T", customfield.FieldTypeText, []string{nul}, 1, nil)
			return err
		},
		"patch name": func() error {
			_, err := svc.PatchFieldDef(ctx, text.ID, customfield.FieldDefPatch{Name: nameNUL(nul)}, nil)
			return err
		},
		"patch select options": func() error {
			_, err := svc.PatchFieldDef(ctx, sel.ID, customfield.FieldDefPatch{Options: []string{nul}}, nil)
			return err
		},
		"patch select retired option": func() error {
			_, err := svc.PatchFieldDef(ctx, sel.ID, customfield.FieldDefPatch{Options: []string{"a"}, RetiredOptions: []string{nul}}, nil)
			return err
		},
		"patch text options": func() error {
			_, err := svc.PatchFieldDef(ctx, text.ID, customfield.FieldDefPatch{Options: []string{nul}}, nil)
			return err
		},
	}
	for name, call := range cases {
		t.Run(name, func(t *testing.T) {
			require.ErrorIs(t, call(), customfield.ErrValidation)
		})
	}
}
