package audit_test

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
)

// The console's email-twins commands (rename, retire) write a boolean and a
// count that the admin audit view must show: that an address changed (never
// which), and how many open tickets went back to the queue. The console's own
// "actor" key is a fixed phrase, not an id, a count or a flag, and stays hidden
// as it is for unlock.
func TestRedact_ConsoleAccountChangeKeysAreShown(t *testing.T) {
	after := map[string]any{"email_changed": true, "tickets_unassigned": 3, "actor": "server console"}
	got, _ := audit.Redact(after, nil)
	require.Equal(t, true, got["email_changed"])
	require.Equal(t, 3, got["tickets_unassigned"])
	require.NotContains(t, got, "actor", "a free phrase is not on the allow-list")
}

func TestSearchableKeys_ConsoleAccountChangeKeys(t *testing.T) {
	keys := audit.SearchableKeys()
	for _, k := range []string{"email_changed", "tickets_unassigned"} {
		require.True(t, slices.Contains(keys, k), "%s is not searchable", k)
	}
}
