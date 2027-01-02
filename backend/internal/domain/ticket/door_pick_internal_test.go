package ticket

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// The create door's classification words (H3.10, fix pass 3). The service
// holds the logic, so it is tested here against a store that knows three
// things about the catalogue and panics on anything else: a call this test did
// not expect is a statement the door did not need.

// pickStore is a catalogue of one category and one type, with switches.
type pickStore struct {
	Store    // nil: any other method panics
	cat, typ uuid.UUID

	noCategory    bool // the category id is not a category
	typeElsewhere bool // the type is another category's
	archivedCat   bool
	archivedType  bool
	err           error
}

func (p *pickStore) CategoryExists(_ context.Context, id uuid.UUID) (bool, error) {
	return id == p.cat && !p.noCategory, p.err
}

func (p *pickStore) CTIIsCoherent(_ context.Context, cat uuid.UUID, typ, item *uuid.UUID) (bool, error) {
	if p.err != nil {
		return false, p.err
	}
	if item != nil {
		return false, nil // no items in this catalogue
	}
	return typ == nil || (*typ == p.typ && cat == p.cat && !p.typeElsewhere), nil
}

func (p *pickStore) ArchivedCTINode(_ context.Context, cat, typ, _ *uuid.UUID) (string, error) {
	if p.err != nil {
		return "", p.err
	}
	if cat != nil && p.archivedCat {
		return "category", nil
	}
	if typ != nil && p.archivedType {
		return "type", nil
	}
	return "", nil
}

func TestDoorClassification(t *testing.T) {
	cat, typ := uuid.New(), uuid.New()
	base := func() *pickStore { return &pickStore{cat: cat, typ: typ} }
	in := func(door, requester bool) CreateInput {
		return CreateInput{Subject: "s", Description: "d", CategoryID: cat, TypeID: &typ, Door: door, Requester: requester}
	}
	boom := errors.New("boom")

	cases := []struct {
		name  string
		store func(*pickStore)
		in    CreateInput
		want  string // the whole message; empty is no error
	}{
		{"a clean pick passes, requester", func(*pickStore) {}, in(true, true), ""},
		{"a clean pick passes, staff", func(*pickStore) {}, in(true, false), ""},

		// every caller at the door: the type belongs to the category
		{"requester: a type of another category", func(p *pickStore) { p.typeElsewhere = true }, in(true, true), "type_id does not belong to category_id"},
		{"staff: a type of another category", func(p *pickStore) { p.typeElsewhere = true }, in(true, false), "type_id does not belong to category_id"},
		{"staff: the words come before the category is looked up", func(p *pickStore) { p.noCategory = true; p.typeElsewhere = true }, in(true, false), "type_id does not belong to category_id"},

		// the requester's own words
		{"requester: not a category", func(p *pickStore) { p.noCategory = true }, in(true, true), "category_id is not an active category"},
		{"requester: an archived category", func(p *pickStore) { p.archivedCat = true }, in(true, true), "category_id is not an active category"},
		{"requester: an archived type", func(p *pickStore) { p.archivedType = true }, in(true, true), "type_id is not an active type"},
		{"requester: the category is judged before the type", func(p *pickStore) { p.archivedCat = true; p.typeElsewhere = true }, in(true, true), "category_id is not an active category"},

		// staff meet the archived nodes in the service's words, which every create uses
		{"staff: not a category", func(p *pickStore) { p.noCategory = true }, in(true, false), "validation failed: category_id is not a category on this help desk"},
		{"staff: an archived category", func(p *pickStore) { p.archivedCat = true }, in(true, false), "validation failed: category_id is not an active category"},
		{"staff: an archived type", func(p *pickStore) { p.archivedType = true }, in(true, false), "validation failed: type_id is not an active type"},

		// not the door: the service's words, as the guest form and MCP have them
		{"not the door: a type of another category", func(p *pickStore) { p.typeElsewhere = true }, in(false, false), "validation failed: type_id and item_id must belong to the category and to each other"},
		{"not the door: an archived category is not the requester's words", func(p *pickStore) { p.archivedCat = true }, in(false, true), "validation failed: category_id is not an active category"},

		// text first, then the classification
		{"text is judged before the classification", func(p *pickStore) { p.typeElsewhere = true },
			CreateInput{Subject: "a\x00b", Description: "d", CategoryID: cat, TypeID: &typ, Door: true, Requester: true}, "subject: must not contain a NUL character: validation failed"},

		{"a store failure is not a refusal", func(p *pickStore) { p.err = boom }, in(true, true), "boom"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			st := base()
			tc.store(st)
			err := (&Service{store: st}).ValidateClassification(context.Background(), tc.in)
			if tc.want == "" {
				require.NoError(t, err)
				return
			}
			require.EqualError(t, err, tc.want)
			if !errors.Is(err, boom) {
				require.ErrorIs(t, err, ErrValidation)
			}
		})
	}
}

// A follow-up copies the closed ticket's classification, which may have been
// retired since: it is not a new pick, so neither the door's words nor the
// archived check apply (the requester's follow-up is held to the active-only
// rule by its own caller).
func TestDoorClassification_FollowUpIsExempt(t *testing.T) {
	cat, typ := uuid.New(), uuid.New()
	st := &pickStore{cat: cat, typ: typ, archivedCat: true, archivedType: true, typeElsewhere: true}
	in := CreateInput{Subject: "s", Description: "d", CategoryID: cat, TypeID: &typ, Door: true, Requester: true}

	s := &Service{store: st}
	require.Error(t, s.validateClassification(context.Background(), in, nil), "a new pick is refused")
	st.typeElsewhere = false // coherence is still the follow-up's to keep
	require.NoError(t, s.validateClassification(context.Background(), in, &Ticket{}), "a follow-up is not")
}
