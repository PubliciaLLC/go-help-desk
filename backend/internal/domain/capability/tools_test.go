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

// tools/list asks capability.Allowed, which passes no setting reader: a Gated
// cell counts as allowed. That is right only while no tool's capability is gated
// for a persona that can hold an MCP session; the test fails the day one is, so
// the filter is taught to read the gate before it lies.
func TestToolCaps_NoToolCapIsGatedForAnMCPPersona(t *testing.T) {
	for tool, c := range capability.ToolCaps {
		for _, p := range []capability.Persona{capability.Requester, capability.CC, capability.Staff, capability.Admin} {
			r, ok := capability.Lookup(c, p)
			require.True(t, ok)
			require.Empty(t, r.Gate, "%s mirrors %s, which has a gate for %s: tools/list does not read gates", tool, c, p)
			require.NotEqual(t, capability.Gated, r.Cell, "%s / %s", tool, p)
		}
	}
}
