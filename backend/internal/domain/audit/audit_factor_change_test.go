package audit_test

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
)

// The entries the owner's own factor changes write (S1) carry counts, a scope
// and flags. Redact drops any key it is not told to show, so these must be on
// the allow-list, and in the searchable spellings with them. Nothing a session
// proved is written: no session id, no fingerprint, no secret.
func TestRedact_FactorChangeKeysAreShown(t *testing.T) {
	cases := []struct {
		action string
		after  map[string]any
	}{
		{"passkey_removed", map[string]any{
			"passkey_id": "p1", "sessions_ended": 2, "caller_restricted": true,
		}},
		{"passkey_removed", map[string]any{"passkey_id": "p1", "sessions_ended": 0, "enrolment_required": true}},
		{"mfa_replaced", map[string]any{"sessions_ended": 0}},
		{"sessions_revoked_by_owner", map[string]any{"scope": "first_factor", "count": 1, "caller_ended": false}},
		{"sessions_revoked_by_owner", map[string]any{"scope": "other", "count": 3, "caller_ended": false}},
		{"sessions_revoked_by_owner", map[string]any{"scope": "restricted", "count": 1, "caller_ended": true}},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			got, _ := audit.Redact(tc.after, nil)
			for k, v := range tc.after {
				require.Equal(t, v, got[k], "%s: %s was not shown", tc.action, k)
			}
		})
	}
}

// A searcher can find the new keys by their spelling, as for every shown key.
func TestSearchableKeys_FactorChangeKeys(t *testing.T) {
	keys := audit.SearchableKeys()
	for _, k := range []string{"sessions_ended", "caller_restricted", "scope", "count", "caller_ended", "enrolment_required"} {
		require.True(t, slices.Contains(keys, k), "%s is not searchable", k)
	}
}
