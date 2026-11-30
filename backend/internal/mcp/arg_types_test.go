package mcp

import (
	"strings"
	"testing"

	"github.com/google/uuid"
	mcpgo "github.com/mark3labs/mcp-go/mcp"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// An argument of the wrong JSON type is refused, never read as absent. Read as
// absent, `"internal": "true"` posted a PUBLIC reply, which mails the requester,
// when the caller meant a note nobody is mailed about. The refusal comes before
// the ticket is looked up (s.tickets is nil here: a missed check panics).
func TestArguments_WrongTypeIsRefusedNotIgnored(t *testing.T) {
	cases := []struct {
		name string
		call func(s *Server, args map[string]any) (string, bool)
		args map[string]any
		want string
	}{
		{"add_reply internal as a string", handleReply, map[string]any{"internal": "true"}, "invalid internal"},
		{"add_reply internal as a number", handleReply, map[string]any{"internal": float64(1)}, "invalid internal"},
		{"get_ticket include_replies as a string", handleGet, map[string]any{"include_replies": "false"}, "invalid include_replies"},
		{"get_ticket include_replies as a number", handleGet, map[string]any{"include_replies": float64(0)}, "invalid include_replies"},
		{"create_ticket priority as a number", handleCreate, map[string]any{"priority": float64(1)}, "invalid priority"},
		{"create_ticket priority as a list", handleCreate, map[string]any{"priority": []any{"high"}}, "invalid priority"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d := &doorSpy{}
			s := &Server{doors: d}
			msg, isErr := tc.call(s, tc.args)
			require.True(t, isErr, msg)
			require.Equal(t, tc.want, msg)
			require.Zero(t, d.created, "nothing reaches a door")
		})
	}
}

// JSON null and the right type are accepted: null is "not given" as everywhere
// else in this package.
func TestArguments_NullAndRightTypeStillWork(t *testing.T) {
	d := &doorSpy{}
	s := &Server{doors: d}
	msg, isErr := handleCreate(s, map[string]any{"priority": "high"})
	require.False(t, isErr, msg)
	require.Equal(t, "high", d.createReq.Priority)
	msg, isErr = handleCreate(s, map[string]any{"priority": nil})
	require.False(t, isErr, msg)
	require.Equal(t, "", d.createReq.Priority)
}

func handleCreate(s *Server, extra map[string]any) (string, bool) {
	args := map[string]any{"subject": "s", "category_id": uuid.NewString()}
	for k, v := range extra {
		args[k] = v
	}
	res, _ := s.handleCreateTicket(ctxAs(user.RoleStaff), callToolRequest("create_ticket", args))
	return flat(res), res.IsError
}

func handleReply(s *Server, extra map[string]any) (string, bool) {
	args := map[string]any{"ticket_id": uuid.NewString(), "body": "b"}
	for k, v := range extra {
		args[k] = v
	}
	res, _ := s.handleAddReply(ctxAs(user.RoleStaff), callToolRequest("add_reply", args))
	return flat(res), res.IsError
}

func handleGet(s *Server, extra map[string]any) (string, bool) {
	args := map[string]any{"id": uuid.NewString()}
	for k, v := range extra {
		args[k] = v
	}
	res, _ := s.handleGetTicket(ctxAs(user.RoleStaff), callToolRequest("get_ticket", args))
	return flat(res), res.IsError
}

func flat(res *mcpgo.CallToolResult) string {
	var b strings.Builder
	for _, c := range res.Content {
		if tc, ok := c.(mcpgo.TextContent); ok {
			b.WriteString(tc.Text)
		}
	}
	return b.String()
}
