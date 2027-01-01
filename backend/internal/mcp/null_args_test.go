package mcp

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// null is "not given" almost everywhere in this package, but not for these:
// each is refused, and nothing reaches a door.
func TestArguments_NullIsRefusedForReporterEmailCustomFieldsAndFormat(t *testing.T) {
	for _, tc := range []struct {
		name string
		call func(s *Server, args map[string]any) (string, bool)
		arg  string
	}{
		{"create_ticket reporter_email", handleCreate, "reporter_email"},
		{"create_ticket custom_fields", handleCreate, "custom_fields"},
		{"create_ticket format", handleCreate, "format"},
		{"add_reply format", handleReply, "format"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := &doorSpy{}
			msg, isErr := tc.call(&Server{doors: d}, map[string]any{tc.arg: nil})
			require.True(t, isErr, msg)
			require.Contains(t, msg, tc.arg)
			require.Zero(t, d.created, "nothing reaches a door")
		})
	}
}
