package audit

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// user.role_changed shows the role it moved to. Every key it writes is on the
// allow-list, so none is hidden from the feed, and none is a free-text value.
func TestRoleChanged_KeysAreShown(t *testing.T) {
	_, after := Redact(
		nil,
		map[string]any{"role": "user"},
	)
	assert.Equal(t, "user", after["role"])
}
