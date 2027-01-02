package mcp

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/capability"
)

// Invariant 0 (S1 design): no MCP tool touches a factor. Every factor route is
// session only, so a tool mapped to AccountSecurity would be a machine route to
// one. The mapping is pinned here, tool by tool.
func TestToolCaps_NoToolIsAccountSecurity(t *testing.T) {
	for name, c := range capability.ToolCaps {
		require.NotEqual(t, capability.AccountSecurity, c, "tool %s is mapped to AccountSecurity", name)
	}
}
