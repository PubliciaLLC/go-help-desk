package audit_test

import (
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
)

// A custom field value changed on a ticket (1.3.0, H3) is audited with the
// field's id and name and whether it holds a value, never the value: it is free
// text, and the audit view shows none (#362).
func TestAuditRedact_CustomFieldChangedShowsNoValue(t *testing.T) {
	id := uuid.NewString()
	side := func(set bool, value string) map[string]any {
		return map[string]any{"field_def_id": id, "field_name": "Asset tag", "value_set": set, "value": value}
	}
	before, after := audit.Redact(side(false, ""), side(true, "SN-4711 (patient 9)"))

	require.Equal(t, map[string]any{"field_def_id": id, "field_name": "Asset tag", "value_set": false}, before)
	require.Equal(t, map[string]any{"field_def_id": id, "field_name": "Asset tag", "value_set": true}, after,
		"the id, the field's name and the flag; the value is not a shown key")
}

// The three keys are searchable too, by the spelling the writer uses.
func TestSearchableKeys_CustomFieldChangedKeys(t *testing.T) {
	keys := audit.SearchableKeys()
	for _, want := range []string{"field_def_id", "field_name", "value_set"} {
		require.True(t, slices.Contains(keys, want), "%q is shown, so a search may look in it", want)
	}
}
