package database_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/auditstore"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/catalogue"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/customfield"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/viewer"
)

// A change to a ticket's custom field values writes its audit entries in the
// transaction that writes the values (1.3.0, H3): each commits with the other or
// neither does. Needs writes that really commit on a connection of their own,
// which the rolled-back harness cannot give, so the fixture has a database of its
// own.

// staffViewer files and edits as staff: every level of the catalogue is theirs.
var staffViewer = viewer.Viewer{Kind: viewer.Staff, Levels: catalogue.Levels{Types: true, Items: true}}

func (f *lockFixture) valuesViewer(actor uuid.UUID) viewer.Viewer {
	return viewer.Viewer{Kind: viewer.Staff, UserID: actor, Levels: catalogue.Levels{Types: true, Items: true}}
}

func (f *lockFixture) facts() customfield.Facts {
	return customfield.Facts{TicketID: f.ticketID, CategoryID: f.categoryID()}
}

func (f *lockFixture) changedEntries() int {
	f.t.Helper()
	var n int
	require.NoError(f.t, f.db.SQL.QueryRow(
		`SELECT count(*) FROM audit_log WHERE entity_type = 'ticket' AND entity_id = $1 AND action = 'custom_field_changed'`,
		f.ticketID).Scan(&n))
	return n
}

func TestSetValues_AuditRolledBackWithTheChange(t *testing.T) {
	f := newLockFixture(t)
	ctx := context.Background()
	a := f.field("Serial", customfield.FieldTypeText)
	b := f.field("Colour", customfield.FieldTypeText)
	for _, d := range []customfield.FieldDef{a, b} {
		_, err := f.svc.CreateAssignment(ctx, d.ID, customfield.CategoryScope, f.categoryID(), 1, true, false, nil)
		require.NoError(t, err)
	}

	t.Run("an entry the database refuses takes the values with it", func(t *testing.T) {
		ghost := f.valuesViewer(uuid.New()) // no such user: the audit entry's foreign key refuses it
		err := f.svc.SetValues(ctx, ghost, f.facts(), map[string]string{a.ID.String(): "SN-1", b.ID.String(): "red"})
		require.Error(t, err)
		_, ok := f.stored(a.ID)
		require.False(t, ok, "a value must not change without its entry")
		_, ok = f.stored(b.ID)
		require.False(t, ok)
		require.Zero(t, f.changedEntries())
	})

	t.Run("a value the database refuses takes the entries with it", func(t *testing.T) {
		_, err := f.db.SQL.ExecContext(ctx, `
			CREATE FUNCTION refuse_boom() RETURNS trigger LANGUAGE plpgsql AS $$
			BEGIN IF NEW.value = 'boom' THEN RAISE EXCEPTION 'boom'; END IF; RETURN NEW; END $$;
			CREATE TRIGGER refuse_boom BEFORE INSERT OR UPDATE ON ticket_custom_field_values
			FOR EACH ROW EXECUTE FUNCTION refuse_boom();`)
		require.NoError(t, err)
		defer func() {
			_, err := f.db.SQL.ExecContext(ctx, `DROP TRIGGER refuse_boom ON ticket_custom_field_values; DROP FUNCTION refuse_boom()`)
			require.NoError(t, err)
		}()
		// The failing entry is written second (id order), so the first has written when it fails.
		first, second := a, b
		if first.ID.String() > second.ID.String() {
			first, second = second, first
		}
		err = f.svc.SetValues(ctx, f.valuesViewer(uuid.Nil), f.facts(), map[string]string{first.ID.String(): "fine", second.ID.String(): "boom"})
		require.Error(t, err)
		_, ok := f.stored(first.ID)
		require.False(t, ok)
		require.Zero(t, f.changedEntries(), "an entry for a change that did not happen is a lie")
	})

	t.Run("and the change that commits commits with one entry per changed field", func(t *testing.T) {
		require.NoError(t, f.svc.SetValues(ctx, f.valuesViewer(uuid.Nil), f.facts(), map[string]string{a.ID.String(): "SN-1", b.ID.String(): ""}))
		v, ok := f.stored(a.ID)
		require.True(t, ok)
		require.Equal(t, "SN-1", v)
		require.Equal(t, 1, f.changedEntries(), "the clear of a field that held nothing is no change")

		es, err := auditstore.New(f.db.Queries).ListByEntity(ctx, "ticket", f.ticketID, 20, 0)
		require.NoError(t, err)
		var e = es[0]
		require.Equal(t, "custom_field_changed", e.Action)
		require.Nil(t, e.ActorID, "a credential with no person behind it is the system")
		require.Equal(t, map[string]any{"field_def_id": a.ID.String(), "field_name": "Serial", "value_set": true}, e.After)
		require.Equal(t, false, e.Before["value_set"])

		// The same again: nothing changed, nothing recorded.
		require.NoError(t, f.svc.SetValues(ctx, f.valuesViewer(uuid.Nil), f.facts(), map[string]string{a.ID.String(): "SN-1"}))
		require.Equal(t, 1, f.changedEntries())
	})
}
