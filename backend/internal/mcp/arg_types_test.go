package mcp

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"
	mcpgo "github.com/mark3labs/mcp-go/mcp"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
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
		// The text a ticket is made of: a number there is not "empty", it is a
		// mistake the caller should hear about (`description: 123` filed a ticket with
		// no description).
		{"create_ticket subject as a number", handleCreate, map[string]any{"subject": float64(1)}, "invalid subject"},
		{"create_ticket description as a number", handleCreate, map[string]any{"description": float64(123)}, "invalid description"},
		{"create_ticket description as an object", handleCreate, map[string]any{"description": map[string]any{"a": "b"}}, "invalid description"},
		{"create_ticket guest_name as a boolean", handleCreate, map[string]any{"guest_name": true}, "invalid guest_name"},
		{"create_ticket guest_phone as a list", handleCreate, map[string]any{"guest_phone": []any{"1"}}, "invalid guest_phone"},
		{"create_ticket format as a number", handleCreate, map[string]any{"format": float64(1)}, "invalid format"},
		{"add_reply body as a number", handleReply, map[string]any{"body": float64(5)}, "invalid body"},
		{"add_reply body as a list", handleReply, map[string]any{"body": []any{"x"}}, "invalid body"},
		{"add_reply format as a boolean", handleReply, map[string]any{"format": true}, "invalid format"},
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

	// The text arguments: null is "not given", a string is what it says.
	msg, isErr = handleCreate(s, map[string]any{"description": nil, "guest_name": nil, "guest_phone": nil})
	require.False(t, isErr, msg)
	require.Equal(t, "", d.createReq.Description)
	msg, isErr = handleCreate(s, map[string]any{"description": "d", "guest_name": "Ada", "guest_phone": "555"})
	require.False(t, isErr, msg)
	require.Equal(t, "d", d.createReq.Description)
	require.Equal(t, "Ada", d.createReq.GuestName)
	require.Equal(t, "555", d.createReq.GuestPhone)
}

// include_inactive and clear_assignee, the two booleans left, are refused when
// they are not booleans; null is not given.
func TestArguments_WrongTypedBooleansAreRefused(t *testing.T) {
	t.Run("list_categories include_inactive", func(t *testing.T) {
		// s.categories is nil: the type is judged before the catalogue is asked for.
		s := &Server{}
		for _, bad := range []any{"true", float64(1), []any{true}} {
			res, err := s.handleListCategories(ctxAs(user.RoleStaff), callToolRequest("list_categories", map[string]any{"include_inactive": bad}))
			require.NoError(t, err)
			require.True(t, res.IsError, "%v", bad)
			require.Equal(t, "invalid include_inactive", resultText(t, res), "%v", bad)
		}
		res, err := s.handleListCategories(ctxAs(user.RoleStaff), callToolRequest("list_categories", map[string]any{"include_inactive": nil}))
		require.NoError(t, err)
		require.Equal(t, "category catalogue is not available", resultText(t, res), "null is not given, and reaches the catalogue")
	})
	t.Run("assign_ticket clear_assignee", func(t *testing.T) {
		for _, bad := range []any{"true", float64(1), []any{true}} {
			msg, refused := assignArgumentProblem(map[string]any{"clear_assignee": bad})
			require.True(t, refused, "%v", bad)
			require.Equal(t, "invalid clear_assignee", msg, "%v", bad)
		}
		msg, refused := assignArgumentProblem(map[string]any{"clear_assignee": nil, "assignee_user_id": "6f1c"})
		require.False(t, refused, msg)
	})
}

func handleCreate(s *Server, extra map[string]any) (string, bool) {
	args := map[string]any{"subject": "s", "description": "d", "category_id": uuid.NewString()}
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

// An identifier is echoed back in "not found: ticket ...", and a refusal is plain
// text from the server, not marked as ticket text. A long one (copied out of a
// ticket's text, say) is refused without being echoed, before any lookup
// (s.tickets is nil: a lookup panics).
func TestResolveTicket_RefusesALongIdentifierWithoutEchoingIt(t *testing.T) {
	s := &Server{doors: &doorSpy{}}
	long := strings.Repeat("A", maxIdentifier+1)
	for tool, call := range map[string]func(string) (string, bool){
		"get_ticket":           func(id string) (string, bool) { return handleGet(s, map[string]any{"id": id}) },
		"add_reply":            func(id string) (string, bool) { return handleReply(s, map[string]any{"ticket_id": id}) },
		"list_attachments":     func(id string) (string, bool) { return handleAttachments(s, id) },
		"create_follow_up":     func(id string) (string, bool) { return handleFollowUp(s, id) },
		"assign_ticket":        func(id string) (string, bool) { return handleAssign(s, id) },
		"update_ticket_status": func(id string) (string, bool) { return handleStatus(s, id) },
	} {
		t.Run(tool, func(t *testing.T) {
			msg, isErr := call(long)
			require.True(t, isErr)
			require.NotContains(t, msg, "AAAA")
			require.Regexp(t, `^invalid (id|ticket_id)$`, msg)
		})
	}
}

func handleAttachments(s *Server, id string) (string, bool) {
	res, _ := s.handleListAttachments(ctxAs(user.RoleStaff), callToolRequest("list_attachments", map[string]any{"ticket_id": id}))
	return flat(res), res.IsError
}

func handleFollowUp(s *Server, id string) (string, bool) {
	res, _ := s.handleCreateFollowUp(ctxAs(user.RoleStaff), callToolRequest("create_follow_up", map[string]any{"ticket_id": id}))
	return flat(res), res.IsError
}

func handleAssign(s *Server, id string) (string, bool) {
	res, _ := s.handleAssignTicket(ctxAs(user.RoleStaff), callToolRequest("assign_ticket", map[string]any{
		"ticket_id": id, "assignee_user_id": uuid.NewString()}))
	return flat(res), res.IsError
}

func handleStatus(s *Server, id string) (string, bool) {
	res, _ := s.handleUpdateTicketStatus(ctxAs(user.RoleStaff), callToolRequest("update_ticket_status", map[string]any{
		"ticket_id": id, "status_id": uuid.NewString()}))
	return flat(res), res.IsError
}

func listingOf(n int) ticket.Listing {
	var l ticket.Listing
	for i := 0; i < n; i++ {
		l.Tickets = append(l.Tickets, ticket.Ticket{
			ID: uuid.New(), Subject: "Subject", Description: "A long description of the problem",
			DescriptionFormat: ticket.TextFormatMarkdown, Priority: ticket.PriorityHigh,
		})
	}
	return l
}

func listAs(t *testing.T, role user.Role, l ticket.Listing, args map[string]any) (*mcpgo.CallToolResult, []map[string]any) {
	t.Helper()
	s := &Server{doors: &doorSpy{listing: l}}
	res, err := s.handleListTickets(ctxAs(role), callToolRequest("list_tickets", args))
	require.NoError(t, err)
	if res.IsError {
		return res, nil
	}
	var rows []map[string]any
	require.NoError(t, json.Unmarshal([]byte(unwrapUntrusted(t, resultText(t, res))), &rows), resultText(t, res))
	return res, rows
}

// A list is a page of summaries: each ticket without its description, which can
// run to 50,000 bytes (a hundred a page used to reach 5 MB). get_ticket has it.
func TestListTickets_SummaryByDefault(t *testing.T) {
	for _, role := range []user.Role{user.RoleUser, user.RoleStaff, user.RoleAdmin} {
		t.Run(string(role), func(t *testing.T) {
			res, rows := listAs(t, role, listingOf(3), map[string]any{})
			require.False(t, res.IsError, resultText(t, res))
			require.Len(t, rows, 3)
			for _, row := range rows {
				require.NotContains(t, row, "description")
				require.Equal(t, "Subject", row["subject"], "the rest of the row is there")
				require.Equal(t, "markdown", row["description_format"])
			}
			require.NotContains(t, resultText(t, res), "A long description")
		})
	}
	t.Run("explicit false", func(t *testing.T) {
		_, rows := listAs(t, user.RoleStaff, listingOf(1), map[string]any{"include_description": false})
		require.NotContains(t, rows[0], "description")
	})
	t.Run("with a reply search", func(t *testing.T) {
		l := listingOf(2)
		l.Filter.SearchReplies = true
		l.Matches = map[uuid.UUID]ticket.ReplyMatch{l.Tickets[0].ID: {Snippet: "the snippet"}}
		_, rows := listAs(t, user.RoleStaff, l, map[string]any{"search_replies": true})
		require.Len(t, rows, 2)
		for _, row := range rows {
			require.NotContains(t, row, "description")
		}
		require.Contains(t, rows[0], "reply_match", "the excerpt is the search's, and stays")
	})
}

func TestListTickets_IncludeDescription(t *testing.T) {
	for _, role := range []user.Role{user.RoleUser, user.RoleStaff} {
		t.Run(string(role), func(t *testing.T) {
			_, rows := listAs(t, role, listingOf(2), map[string]any{"include_description": true})
			require.Len(t, rows, 2)
			for _, row := range rows {
				require.Equal(t, "A long description of the problem", row["description"])
			}
		})
	}
	t.Run("with a reply search", func(t *testing.T) {
		l := listingOf(1)
		l.Filter.SearchReplies = true
		_, rows := listAs(t, user.RoleStaff, l, map[string]any{"include_description": true, "search_replies": true})
		require.Equal(t, "A long description of the problem", rows[0]["description"])
	})
	t.Run("the wrong type is refused, not read as false", func(t *testing.T) {
		d := &doorSpy{listing: listingOf(1)}
		s := &Server{doors: d}
		res, err := s.handleListTickets(ctxAs(user.RoleStaff), callToolRequest("list_tickets", map[string]any{"include_description": "yes"}))
		require.NoError(t, err)
		require.True(t, res.IsError)
		require.Equal(t, "invalid include_description", resultText(t, res))
		require.Zero(t, d.calls)
	})
	t.Run("it is a property of the tool", func(t *testing.T) {
		_, ok := registered(t)["list_tickets"].InputSchema.Properties["include_description"]
		require.True(t, ok)
	})
}
