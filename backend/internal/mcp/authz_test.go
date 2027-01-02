package mcp

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"testing"

	"github.com/google/uuid"
	mcpgo "github.com/mark3labs/mcp-go/mcp"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/viewer"
	authmw "github.com/publiciallc/go-help-desk/backend/internal/middleware"
)

// What a caller may do over MCP is the doors' and the capability table's, asked of
// the viewer ProtectMCP planted. These tests pin that the tools hand the doors
// that viewer and refuse nothing on a role of their own, and that no doors means
// nothing is allowed.
//
// As in server_test.go, s.tickets is nil wherever a handler must refuse before
// touching it: a nil service turns a missed check into a panic rather than a
// silently passing test.

// ctxAs is the context of a tool call from an actor of this role, as requestActor
// builds it: the actor, and the viewer of the same person arriving through MCP.
func ctxAs(role user.Role) context.Context {
	a := &authmw.Actor{UserID: uuid.New(), Role: role, MFAPassed: true}
	ctx := context.WithValue(context.Background(), actorCtxKey{}, a)
	return authmw.WithViewer(ctx, viewer.Viewer{
		Kind: viewer.KindOfRole(role, true), UserID: a.UserID, Via: viewer.ViaMCP,
	})
}

// create_ticket, add_reply and create_follow_up are no longer staff's (1.3.0): a
// requester reaches the door, which decides what of the request they may make.
// The 1.2 pin of the refusal ("this tool requires a staff or administrator
// account") is flipped here by the owner's decision.
func TestCreateTicket_IsNotGatedOnRole(t *testing.T) {
	for _, role := range []user.Role{user.RoleUser, user.RoleStaff, user.RoleAdmin} {
		t.Run(string(role), func(t *testing.T) {
			d := &doorSpy{}
			s := &Server{doors: d}
			res, err := s.handleCreateTicket(ctxAs(role), callToolRequest("create_ticket", map[string]any{
				"subject": "Filed over MCP", "description": "d", "category_id": uuid.New().String(),
			}))
			require.NoError(t, err)
			require.False(t, res.IsError, resultText(t, res))
			require.Equal(t, 1, d.created, "the door decides, not the tool")
			require.Equal(t, viewer.ViaMCP, d.viewer.Via)
			require.Equal(t, "Filed over MCP", d.createReq.Subject)
		})
	}
}

// assign_ticket and update_ticket_status are refused to a requester by the
// capability table before anything of the request is looked at.
func TestAssignAndStatus_RefuseARequester(t *testing.T) {
	s := &Server{doors: &doorSpy{}} // nil ticket service on purpose
	ticketID := uuid.New().String()
	for name, call := range map[string]func(context.Context) (*mcpgo.CallToolResult, error){
		"assign_ticket": func(ctx context.Context) (*mcpgo.CallToolResult, error) {
			return s.handleAssignTicket(ctx, callToolRequest("assign_ticket", map[string]any{
				"ticket_id": ticketID, "assignee_user_id": uuid.New().String(),
			}))
		},
		"update_ticket_status": func(ctx context.Context) (*mcpgo.CallToolResult, error) {
			return s.handleUpdateTicketStatus(ctx, callToolRequest("update_ticket_status", map[string]any{
				"ticket_id": ticketID, "status_id": uuid.New().String(),
			}))
		},
	} {
		t.Run(name, func(t *testing.T) {
			res, err := call(ctxAs(user.RoleUser))
			require.NoError(t, err, "refusal is reported in the result, not as a transport error")
			require.True(t, res.IsError)
			require.Equal(t, forbiddenMessage, resultText(t, res))
		})
	}
}

// An internal note is refused to a requester by the capability table before the
// ticket is looked up, for any id, as assign_ticket and update_ticket_status are.
// The ticket service is nil: a lookup would panic rather than pass.
func TestAddReply_InternalNoteAsksTheCapabilityBeforeTheTicket(t *testing.T) {
	s := &Server{doors: &doorSpy{}}
	for _, id := range []string{uuid.NewString(), "not-a-real-ticket"} {
		res, err := s.handleAddReply(ctxAs(user.RoleUser), callToolRequest("add_reply", map[string]any{
			"ticket_id": id, "body": "x", "internal": true}))
		require.NoError(t, err)
		require.True(t, res.IsError)
		require.Equal(t, "only staff can post internal notes", resultText(t, res))
	}
}

// A viewer on the context that is not an account (a credential with no user
// behind it) is refused by the two write tools that need one, with the words of
// the door's own refusal, before a ticket is looked up.
func TestAssignAndStatus_RefuseACredentialWithNoUserIdentity(t *testing.T) {
	s := &Server{doors: &doorSpy{}}
	a := &authmw.Actor{Role: user.RoleStaff, Machine: true}
	ctx := authmw.WithViewer(context.WithValue(context.Background(), actorCtxKey{}, a),
		viewer.Viewer{Kind: viewer.Staff, Machine: true, Via: viewer.ViaMCP})

	res, err := s.handleAssignTicket(ctx, callToolRequest("assign_ticket", map[string]any{
		"ticket_id": uuid.NewString(), "assignee_user_id": uuid.NewString()}))
	require.NoError(t, err)
	require.True(t, res.IsError)
	require.Equal(t, noUserIdentityMessage, resultText(t, res))
	res, err = s.handleUpdateTicketStatus(ctx, callToolRequest("update_ticket_status", map[string]any{
		"ticket_id": uuid.NewString(), "status_id": uuid.NewString()}))
	require.NoError(t, err)
	require.True(t, res.IsError)
	require.Equal(t, noUserIdentityMessage, resultText(t, res))
}

// A tool reads the viewer the request planted and builds none: a context with no
// viewer is Anonymous, who may do and see the least.
func TestViewerOf_IsThePlantedOneAndNothingElseIsNobody(t *testing.T) {
	ctx := ctxAs(user.RoleStaff)
	planted, ok := authmw.ViewerFrom(ctx)
	require.True(t, ok)
	require.Equal(t, planted, viewerOf(ctx))

	require.Equal(t, viewer.Anonymous, viewerOf(context.Background()).Kind)
}

// A missing Doors must deny, not permit. This is the fail-closed guard on the
// constructor: the original defect was a surface that served whoever asked.
func TestNew_WithoutDoors_DeniesByDefault(t *testing.T) {
	s := New(nil, nil, nil)
	ctx := ctxAs(user.RoleAdmin)
	v := viewerOf(ctx)

	_, err := s.doors.CreateTicket(ctx, v, ticket.CreateRequest{})
	require.ErrorIs(t, err, ticket.ErrForbidden)
	_, err = s.doors.AddReply(ctx, v, ticket.Ticket{}, ticket.ReplyRequest{})
	require.ErrorIs(t, err, ticket.ErrForbidden)
	_, err = s.doors.CreateFollowUp(ctx, v, ticket.Ticket{})
	require.ErrorIs(t, err, ticket.ErrForbidden)
	_, err = s.doors.ListTickets(ctx, v, url.Values{}, ticket.ScopeVisible)
	require.ErrorIs(t, err, ticket.ErrForbidden)
	_, err = s.doors.TicketView(ctx, v, ticket.Ticket{}, true)
	require.ErrorIs(t, err, ticket.ErrForbidden)

	res, err := s.handleCreateTicket(ctx, callToolRequest("create_ticket", map[string]any{
		"subject": "x", "description": "d", "category_id": uuid.NewString()}))
	require.NoError(t, err)
	require.True(t, res.IsError)
	require.Equal(t, forbiddenMessage, resultText(t, res))
}

// A ticket the caller may not see must be indistinguishable from one that does
// not exist. If the store's wording ever changes, this fails and notFoundFor
// must be changed with it — otherwise get_ticket becomes an oracle telling a
// caller which tracking numbers are real.
func TestNotFoundFor_MatchesStoreWording(t *testing.T) {
	id := uuid.New()

	// The other half of this pin lives in the database package's
	// TestGetByID_NotFoundWording, which asserts a real missing-ticket lookup
	// produces this same string. Both must agree for the two cases to be
	// indistinguishable; if either drifts, one of the two tests fails.
	require.Equal(t, "not found: ticket "+id.String(), notFoundFor(id.String()))
}

// A ticket that does not exist must answer exactly as one the caller may not
// see does. The hidden path already answered notFoundFor(id); a real miss went
// through storeErr and said "get ticket failed", so get_ticket still told a
// reporting user which tracking numbers are real. See #174.
func TestTicketLookupErr_RealMissMatchesHidden(t *testing.T) {
	id := uuid.New().String()
	miss := fmt.Errorf("%w: ticket %s", ticket.ErrNotFound, id)

	res, err := ticketLookupErr(context.Background(), "get ticket", id, miss)
	require.NoError(t, err)
	require.True(t, res.IsError)
	require.Equal(t, notFoundFor(id), resultText(t, res))
}

func TestTicketLookupErr_OtherFailuresStayGeneric(t *testing.T) {
	res, err := ticketLookupErr(context.Background(), "get ticket", "x", errors.New("connection reset by peer"))
	require.NoError(t, err)
	require.True(t, res.IsError)
	require.Equal(t, "get ticket failed", resultText(t, res),
		"an infrastructure failure must not be dressed up as a missing ticket or leak its detail")
}

func TestParseArgs_AcceptsFilters(t *testing.T) {
	statusID, categoryID, assignee := uuid.New(), uuid.New(), uuid.New()
	f, err := parseArgs(map[string]any{
		"status_id":        statusID.String(),
		"category_id":      categoryID.String(),
		"assignee_user_id": assignee.String(),
		"priority":         "high",
		"q":                "printer",
	})
	require.NoError(t, err)
	require.Equal(t, []uuid.UUID{statusID}, f.AllStatusIDs())
	require.Equal(t, &categoryID, f.CategoryID)
	require.Equal(t, &assignee, f.AssigneeUserID)
	require.Equal(t, []ticket.Priority{ticket.PriorityHigh}, f.AllPriorities())
	require.Equal(t, "printer", f.Query)
}

// An absent filter must be nil, not a zero value: uuid.Nil is a real UUID and
// would silently match nothing instead of meaning "any".
func TestParseArgs_AbsentFiltersAreNil(t *testing.T) {
	f, err := parseArgs(map[string]any{})
	require.NoError(t, err)
	require.Nil(t, f.CategoryID)
	require.Nil(t, f.AssigneeUserID)
	require.Empty(t, f.AllStatusIDs())
	require.Empty(t, f.AllPriorities())
	require.Empty(t, f.Query)
}

func TestParseArgs_RejectsBadFilters(t *testing.T) {
	cases := []struct {
		name string
		args map[string]any
		want string
	}{
		{"priority", map[string]any{"priority": "urgent"}, "priority must be one of"},
		{"priority in a list", map[string]any{"priority": []any{"high", "urgent"}}, "priority must be one of"},
		{"status_id", map[string]any{"status_id": "not-a-uuid"}, "invalid status_id"},
		{"category_id", map[string]any{"category_id": "not-a-uuid"}, "invalid category_id"},
		{"assignee_user_id", map[string]any{"assignee_user_id": "not-a-uuid"}, "invalid assignee_user_id"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := parseArgs(tc.args)
			require.Error(t, err, "a malformed filter must be reported, not ignored")
			require.ErrorIs(t, err, ticket.ErrValidation)
			require.Contains(t, err.Error(), tc.want)
		})
	}
}

// search_replies is the caller's choice; which replies may be searched is not.
// IncludeInternal is not an argument: the list door sets it from the viewer.
func TestParseArgs_SearchRepliesIsAnArgumentIncludeInternalIsNot(t *testing.T) {
	f, err := parseArgs(map[string]any{"q": "printer", "search_replies": true, "include_internal": true})
	require.NoError(t, err)
	require.True(t, f.SearchReplies)
	require.False(t, f.IncludeInternal)

	f, err = parseArgs(map[string]any{"q": "printer"})
	require.NoError(t, err)
	require.False(t, f.SearchReplies, "replies are searched only when asked for")
}

// doorSpy answers the other doors by recording the call.
func (d *doorSpy) CreateTicket(_ context.Context, v viewer.Viewer, req ticket.CreateRequest) (ticket.CreatedTicket, error) {
	d.created++
	d.viewer, d.createReq = v, req
	return ticket.CreatedTicket{Ticket: map[string]any{"id": "x"}, Replayed: d.replayed}, d.err
}

var _ = errors.New
var _ = fmt.Sprint

// list_attachments asks the capability table first, as REST's attachment list
// does: a viewer the table does not let through (here Anonymous, an actor the
// request planted no viewer for) is refused before any ticket is looked up
// (s.tickets is nil: a missed check panics).
func TestListAttachments_AsksTheCapabilityTable(t *testing.T) {
	s := &Server{doors: &doorSpy{}}
	a := &authmw.Actor{UserID: uuid.New(), Role: user.RoleStaff, MFAPassed: true}
	ctx := context.WithValue(context.Background(), actorCtxKey{}, a)

	res, err := s.handleListAttachments(ctx, callToolRequest("list_attachments", map[string]any{"ticket_id": uuid.NewString()}))
	require.NoError(t, err)
	require.True(t, res.IsError)
	require.Equal(t, forbiddenMessage, resultText(t, res))
}
