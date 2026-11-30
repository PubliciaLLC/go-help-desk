package mcp

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// list_tickets takes `scope` and `held_by` (#676). The queue is
// ticket.ResolveQueue's, the one rule GET /tickets uses, run by the list door
// (pinned in the ticket package, TestResolveQueue, and over this transport in
// internal/server's mcp_list_scope_test.go): a refusal is REST's refusal in
// REST's words. An absent scope is `visible`, which is what this tool has always
// listed; a scope that is not a string, or is empty, is refused here
// (TestListQuery_ScopeTypeChecksAreThisToolsAndTheRestIsTheDoors).

func TestToolSchema_ListTicketsAdvertisesScopeAndHeldBy(t *testing.T) {
	s := New(nil, nil, nil, nil, nil, nil)
	tool := s.mcp.GetTool("list_tickets")
	require.NotNil(t, tool)
	props := tool.Tool.InputSchema.Properties

	scope, ok := props["scope"].(map[string]any)
	require.True(t, ok, "scope is advertised")
	require.Equal(t, "string", scope["type"])
	require.ElementsMatch(t,
		[]any{"mine", "assigned_to_me", "my_groups", "unassigned", "all", "visible"}, scope["enum"])
	require.Contains(t, scope["description"], "absent means visible")

	held, ok := props["held_by"].(map[string]any)
	require.True(t, ok, "held_by is advertised")
	require.Equal(t, "string", held["type"])
	require.ElementsMatch(t, []any{"nobody", "me", "others"}, held["enum"])
}
