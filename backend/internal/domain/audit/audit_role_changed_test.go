package audit

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// user.role_changed shows the role it moved and the two copy-row counts. Every
// key it writes is on the allow-list, so none is hidden from the feed, and
// none is a free-text value.
func TestRoleChanged_KeysAreShown(t *testing.T) {
	before, after := Redact(
		map[string]any{"role": "staff"},
		map[string]any{"role": "user", "cc_grants_widened": 2, "cc_grants_narrowed": 0},
	)
	assert.Equal(t, "staff", before["role"])
	assert.Equal(t, "user", after["role"])
	assert.Contains(t, after, "cc_grants_widened")
	assert.Contains(t, after, "cc_grants_narrowed")
}
