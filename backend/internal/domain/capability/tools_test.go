package capability_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/capability"
)

// ToolCaps and ToolScopes name the same tools, and a tool's capability is a row
// of the table whose MCP column names that tool for at least one persona (the
// rows the table says a tool mirrors), so the filter and the table cannot
// describe two different tools.
func TestToolCaps_AreRowsThatNameTheirTool(t *testing.T) {
	require.Len(t, capability.ToolCaps, 11)
	require.Equal(t, len(capability.ToolCaps), len(capability.ToolScopes))
	for tool, c := range capability.ToolCaps {
		_, ok := capability.ToolScopes[tool]
		require.True(t, ok, "%s has a capability and no scope", tool)

		named := false
		for p := capability.Anonymous; p <= capability.Admin; p++ {
			if r, ok := capability.Lookup(c, p); ok && r.MCP == tool {
				named = true
			}
		}
		require.True(t, named, "the table's row %s does not name the tool %s", c, tool)
	}
}
