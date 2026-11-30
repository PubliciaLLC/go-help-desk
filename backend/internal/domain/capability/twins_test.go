package capability_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/capability"
)

// Every MCP tool has exactly one REST twin, named by routes that exist, and the
// capability the tool mirrors is the one its twin's door asks.
func TestTwins_NameRealRoutesAndToolsAndShareTheirDoor(t *testing.T) {
	seen := map[string]bool{}
	for _, tw := range capability.Twins {
		require.False(t, seen[tw.Tool], "%s has two twins", tw.Tool)
		seen[tw.Tool] = true

		c, ok := capability.ToolCaps[tw.Tool]
		require.True(t, ok, "%s is not a tool", tw.Tool)
		require.NotEmpty(t, tw.Routes, tw.Tool)

		door := false
		for _, key := range tw.Routes {
			caps, ok := capability.RouteCaps[key]
			require.True(t, ok, "%s: %q is not a route key", tw.Tool, key)
			if caps[0] == c {
				door = true
			}
		}
		require.True(t, door, "%s mirrors %s and none of its twin routes has that as its door", tw.Tool, c)
	}
	for tool := range capability.ToolCaps {
		require.True(t, seen[tool], "%s has no twin", tool)
	}
}

// Every difference between a tool and its twin is declared with its reason, and
// the one every tool has (the untrusted-text wrapper) is on every twin.
func TestTwins_EveryDifferenceSaysWhy(t *testing.T) {
	for _, tw := range capability.Twins {
		require.NotEmpty(t, tw.Differs, tw.Tool)
		wrapped := false
		what := map[string]bool{}
		for _, d := range tw.Differs {
			require.NotEmpty(t, strings.TrimSpace(d.What), tw.Tool)
			require.NotEmpty(t, strings.TrimSpace(d.Why), "%s / %s: says why", tw.Tool, d.What)
			require.False(t, what[d.What], "%s declares %q twice", tw.Tool, d.What)
			what[d.What] = true
			wrapped = wrapped || d.What == capability.UntrustedText.What
		}
		require.True(t, wrapped, "%s does not declare the untrusted-text wrapper", tw.Tool)
	}
}

// The differences the reviews found, each by tool: a Twin the matrix compares
// values for must not leave one of these undeclared.
func TestTwins_TheKnownDifferencesAreDeclared(t *testing.T) {
	declared := map[string]string{}
	for _, tw := range capability.Twins {
		for _, d := range tw.Differs {
			declared[tw.Tool+"/"+d.What] = d.Why
		}
	}
	for _, key := range []string{
		"get_ticket/include_replies",
		"list_tickets/description",
		"list_tickets/paging",
		"list_tickets/row keys",
		"list_tickets/reply_match",
		"list_attachments/reputation",
		"list_ticket_fields/shape",
		"create_ticket/text format",
		"create_ticket/source_channel",
		"add_reply/text format",
		"add_reply/notify_customer",
		"assign_ticket/answer",
		"update_ticket_status/answer",
	} {
		require.Contains(t, declared, key)
	}
	require.Contains(t, declared["list_attachments/reputation"], "null")
	require.Contains(t, declared["list_tickets/row keys"], "can_reopen")
	require.Contains(t, declared["assign_ticket/answer"], "ValidatePatch")
}
