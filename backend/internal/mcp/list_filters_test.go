package mcp

import (
	"context"
	"errors"
	"net/url"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/catalogue"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/viewer"
	authmw "github.com/publiciallc/go-help-desk/backend/internal/middleware"
)

// list_tickets takes the filters GET /tickets takes, written as the query string
// the list door reads (listQuery) and parsed by the same function
// (ticket.ParseListFilter). These tests hold the MCP side of that: what an
// argument becomes. What each kind of caller is refused is the door's, and is
// pinned in internal/server (TestMCP_ListTickets_*, mcp_list_*_test.go).

// parseArgs is the filter the list door reads from a tool's arguments.
func parseArgs(args map[string]any) (ticket.Filter, error) {
	q, err := listQuery(args)
	if err != nil {
		return ticket.Filter{}, err
	}
	return ticket.ParseListFilter(q)
}

func TestListQuery_NewFiltersMapThrough(t *testing.T) {
	reporter, typeID, itemID, group := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	s1, s2 := uuid.New(), uuid.New()
	after := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	before := time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC)

	f, err := parseArgs(map[string]any{
		"reporter_id":       reporter.String(),
		"requester":         "  whitfield ",
		"created_after":     after.Format(time.RFC3339),
		"created_before":    before.Format(time.RFC3339),
		"updated_after":     after.Format(time.RFC3339),
		"updated_before":    before.Format(time.RFC3339),
		"priority":          []any{"high", "critical"},
		"type_id":           typeID.String(),
		"item_id":           itemID.String(),
		"assignee_group_id": group.String(),
		"status_ids":        []any{s1.String(), s2.String()},
		"include_closed":    false,
		"source_channel":    []any{"web", "mcp"},
		"sla":               "breached",
		"sort":              "subject",
		"order":             "desc",
		"q":                 "printer",
		"search_replies":    true,
	})
	require.NoError(t, err)

	require.Equal(t, &reporter, f.ReporterID)
	require.Equal(t, "whitfield", f.Requester, "trimmed by the parser")
	require.Equal(t, after, f.CreatedAfter.UTC())
	require.Equal(t, before, f.CreatedBefore.UTC())
	require.Equal(t, after, f.UpdatedAfter.UTC())
	require.Equal(t, before, f.UpdatedBefore.UTC())
	require.Equal(t, []ticket.Priority{ticket.PriorityHigh, ticket.PriorityCritical}, f.AllPriorities())
	require.Equal(t, &typeID, f.TypeID)
	require.Equal(t, &itemID, f.ItemID)
	require.Equal(t, &group, f.AssigneeGroupID)
	require.Equal(t, []uuid.UUID{s1, s2}, f.AllStatusIDs())
	require.False(t, f.ExcludeClosed, "an explicit status wins over include_closed=false")
	require.Equal(t, []ticket.SourceChannel{ticket.ChannelWeb, ticket.ChannelMCP}, f.SourceChannels)
	require.Equal(t, ticket.SLABreached, f.SLA)
	require.Equal(t, ticket.SortSubject, f.Sort)
	require.Equal(t, ticket.OrderDesc, f.Order)
	require.Equal(t, "printer", f.Query)
	require.True(t, f.SearchReplies)
}

func TestListQuery_IncludeClosedFalseLeavesOutClosed(t *testing.T) {
	f, err := parseArgs(map[string]any{"include_closed": false})
	require.NoError(t, err)
	require.True(t, f.ExcludeClosed)

	f, err = parseArgs(map[string]any{})
	require.NoError(t, err)
	require.False(t, f.ExcludeClosed, "closed tickets are listed unless asked otherwise, as before")
}

func TestListQuery_AwaitingReply(t *testing.T) {
	f, err := parseArgs(map[string]any{"awaiting_reply": true})
	require.NoError(t, err)
	require.True(t, f.AwaitingReply)

	for _, args := range []map[string]any{{}, {"awaiting_reply": false}, {"awaiting_reply": nil}} {
		f, err = parseArgs(args)
		require.NoError(t, err)
		require.False(t, f.AwaitingReply, "%v", args)
	}
}

// status_id (one) predates status_ids and keeps working, alone and beside it.
func TestListQuery_StatusIDStillWorksBesideStatusIDs(t *testing.T) {
	one, two := uuid.New(), uuid.New()

	f, err := parseArgs(map[string]any{"status_id": one.String()})
	require.NoError(t, err)
	require.Equal(t, []uuid.UUID{one}, f.AllStatusIDs())

	f, err = parseArgs(map[string]any{
		"status_id": one.String(), "status_ids": []any{two.String(), one.String()},
	})
	require.NoError(t, err)
	require.ElementsMatch(t, []uuid.UUID{one, two}, f.AllStatusIDs(), "both forms are ORed, and an id named twice counts once")
}

func TestListQuery_PriorityIsAStringOrAnArray(t *testing.T) {
	f, err := parseArgs(map[string]any{"priority": "low"})
	require.NoError(t, err)
	require.Equal(t, []ticket.Priority{ticket.PriorityLow}, f.AllPriorities())

	f, err = parseArgs(map[string]any{"priority": []any{"low", "medium"}})
	require.NoError(t, err)
	require.Equal(t, []ticket.Priority{ticket.PriorityLow, ticket.PriorityMedium}, f.AllPriorities())
}

func TestListQuery_RejectsWhatTheParserRejects(t *testing.T) {
	many := make([]any, 21)
	for i := range many {
		many[i] = uuid.NewString()
	}
	cases := []struct {
		name string
		args map[string]any
		want string
	}{
		{"unknown sort", map[string]any{"sort": "bogus"}, "invalid sort"},
		{"relevance is not a sort a caller may ask for", map[string]any{"sort": "relevance"}, "invalid sort"},
		{"unknown order", map[string]any{"sort": "number", "order": "up"}, "invalid order"},
		{"unknown order without a sort", map[string]any{"order": "up"}, "invalid order"},
		{"sla", map[string]any{"sla": "late"}, "invalid sla"},
		{"source_channel", map[string]any{"source_channel": []any{"carrier-pigeon"}}, "invalid source_channel"},
		{"status_ids", map[string]any{"status_ids": []any{"nope"}}, "invalid status_id"},
		{"too many status_ids", map[string]any{"status_ids": many}, "too many status_ids values (max 20)"},
		{"reporter_id", map[string]any{"reporter_id": "nope"}, "invalid reporter_id"},
		{"type_id", map[string]any{"type_id": "nope"}, "invalid type_id"},
		{"item_id", map[string]any{"item_id": "nope"}, "invalid item_id"},
		{"assignee_group_id", map[string]any{"assignee_group_id": "nope"}, "invalid assignee_group_id"},
		{"created_after", map[string]any{"created_after": "yesterday"}, "invalid created_after"},
		{"updated_before", map[string]any{"updated_before": "yesterday"}, "invalid updated_before"},
		{"a range that runs backwards", map[string]any{
			"created_after": "2026-04-01T00:00:00Z", "created_before": "2026-03-01T00:00:00Z",
		}, "created_after must be before created_before"},
		{"requester too short", map[string]any{"requester": "x"}, "requester must be 2 to 254 characters"},
		// A value of the wrong JSON type is refused, not skipped: skipping a
		// filter returns more than the caller asked to narrow to.
		{"a number for an id", map[string]any{"status_id": 5.0}, "invalid status_id"},
		{"a number in a list of ids", map[string]any{"status_ids": []any{5.0}}, "invalid status_id"},
		{"a string for a bool", map[string]any{"search_replies": "yes"}, "invalid search_replies"},
		{"a string for include_closed", map[string]any{"include_closed": "no"}, "invalid include_closed"},
		{"a string for awaiting_reply", map[string]any{"awaiting_reply": "true"}, "invalid awaiting_reply"},
		{"a number for awaiting_reply", map[string]any{"awaiting_reply": 1.0}, "invalid awaiting_reply"},
		{"an object for awaiting_reply", map[string]any{"awaiting_reply": map[string]any{}}, "invalid awaiting_reply"},
		{"a number for sort", map[string]any{"sort": 3.0}, "invalid sort"},
		{"a string for limit", map[string]any{"limit": "100"}, "invalid limit"},
		{"a bool for limit", map[string]any{"limit": true}, "invalid limit"},
		{"a string for offset", map[string]any{"offset": "5"}, "invalid offset"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := parseArgs(tc.args)
			require.Error(t, err)
			require.ErrorIs(t, err, ticket.ErrValidation, "a caller's mistake, so MCP answers it and does not log it")
			require.Contains(t, err.Error(), tc.want)
		})
	}
}

func actorWith(role user.Role, machine bool, scopes ...string) *authmw.Actor {
	return &authmw.Actor{UserID: uuid.New(), Role: role, Machine: machine, Scopes: scopes}
}

// viewerWith is the viewer of the same caller, as the list filter takes it.
func viewerWith(role user.Role, machine bool, scopes ...string) viewer.Viewer {
	return viewer.Viewer{
		Kind: viewer.KindOfRole(role, true), UserID: uuid.New(), Machine: machine, Scopes: scopes,
		// Every level: the filters are checked against what a caller may see of the
		// catalogue (#711), which these tests are not about.
		Levels: catalogue.Levels{Types: true, Items: true},
	}
}

func TestToolSchema_ListTicketsAdvertisesTheFilters(t *testing.T) {
	s := New(nil, nil, nil)
	tool := s.mcp.GetTool("list_tickets")
	require.NotNil(t, tool)
	props := tool.Tool.InputSchema.Properties

	for _, name := range []string{
		"assignee_user_id", "status_id", "priority", "category_id", "q", "search_replies", "limit", "offset", // as before
		"status_ids", "reporter_id", "requester", "created_after", "created_before", "updated_after", "updated_before",
		"type_id", "item_id", "assignee_group_id", "include_closed", "source_channel", "sla", "sort", "order",
		"awaiting_reply",
	} {
		require.Contains(t, props, name)
	}
	aw, ok := props["awaiting_reply"].(map[string]any)
	require.True(t, ok)
	require.Equal(t, "boolean", aw["type"], "awaiting_reply is a JSON boolean, like include_closed")
	require.NotContains(t, props, "include_internal", "it is not an argument")

	for _, name := range []string{"status_ids", "source_channel"} {
		p, ok := props[name].(map[string]any)
		require.True(t, ok, name)
		require.Equal(t, "array", p["type"], "%s is a JSON array", name)
	}
	// priority is one string for existing callers or a list, and the schema says
	// so: a client that validates against it must be able to send either.
	oneOf, ok := props["priority"].(map[string]any)["oneOf"].([]any)
	require.True(t, ok, "priority declares both shapes")
	var types []string
	for _, alt := range oneOf {
		types = append(types, alt.(map[string]any)["type"].(string))
	}
	require.ElementsMatch(t, []string{"string", "array"}, types)
}

// limit and offset are written as the integer they are, for the page parser REST
// uses; a number that is not one reaches it as it is, and is refused there in
// REST's words (internal/server's TestMCP_ListTickets_PageLimitsComeFromTheDoor).
func TestListQuery_PagingIsWrittenAsAnInteger(t *testing.T) {
	cases := []struct {
		args map[string]any
		want url.Values
	}{
		{map[string]any{"limit": float64(50), "offset": float64(900)}, url.Values{"limit": {"50"}, "offset": {"900"}}},
		{map[string]any{"limit": 20.5}, url.Values{"limit": {"20.5"}}},
		{map[string]any{"limit": float64(-7)}, url.Values{"limit": {"-7"}}},
		{map[string]any{"limit": 1e30}, url.Values{"limit": {"1000000000000000000000000000000"}}},
		{map[string]any{"limit": nil, "offset": nil}, url.Values{}},
	}
	for _, tc := range cases {
		q, err := listQuery(tc.args)
		require.NoError(t, err, "%v", tc.args)
		require.Equal(t, tc.want, q, "%v", tc.args)
	}
	for _, bad := range []any{"100", true, []any{}} {
		_, err := listQuery(map[string]any{"limit": bad})
		require.ErrorIs(t, err, ticket.ErrValidation)
		require.Contains(t, err.Error(), "invalid limit")
	}
}

// A scope that is not a non-empty string is refused in this tool's words (an empty
// one on the owner's decision: this tool never skips an argument). A string is
// the door's to read, so an unknown one is not refused here.
func TestListQuery_ScopeTypeChecksAreThisToolsAndTheRestIsTheDoors(t *testing.T) {
	for _, bad := range []any{"", "   ", 1.0, true, []any{"mine"}, map[string]any{"scope": "mine"}} {
		_, err := listQuery(map[string]any{"scope": bad})
		require.ErrorIs(t, err, ticket.ErrValidation, "%v", bad)
		require.Contains(t, err.Error(), "invalid scope", "%v", bad)
	}
	for _, args := range []map[string]any{{}, {"scope": nil}} {
		q, err := listQuery(args)
		require.NoError(t, err)
		require.False(t, q.Has("scope"), "absent is the door's default, visible: %v", args)
	}
	q, err := listQuery(map[string]any{"scope": "everything"})
	require.NoError(t, err)
	require.Equal(t, "everything", q.Get("scope"))
}

// doorSpy is a Doors that records what a tool handed it and answers as told.
type doorSpy struct {
	deniedDoors
	viewer    viewer.Viewer
	query     url.Values
	def       ticket.Scope
	listing   ticket.Listing
	err       error
	calls     int
	created   int
	createReq ticket.CreateRequest
	replayed  bool // CreateTicket answers as a replay
}

func (d *doorSpy) ListTickets(_ context.Context, v viewer.Viewer, q url.Values, def ticket.Scope) (ticket.Listing, error) {
	d.calls++
	d.viewer, d.query, d.def = v, q, def
	return d.listing, d.err
}

// withViewer is a context a tool call carries: the actor, and the viewer
// requestActor planted.
func withViewer(role user.Role, machine bool, scopes ...string) (context.Context, viewer.Viewer) {
	a := actorWith(role, machine, scopes...)
	v := viewerWith(role, machine, scopes...)
	v.UserID = a.UserID
	v.Via = viewer.ViaMCP
	ctx := context.WithValue(context.Background(), actorCtxKey{}, a)
	return authmw.WithViewer(ctx, v), v
}

// list_tickets hands the door the planted viewer (so the door's page limits and
// provenance are MCP's) and the scope this surface defaults to, and the door's
// refusals are answered, in the door's words, and are not errors in the log.
func TestHandleListTickets_CallsTheDoorWithThePlantedViewer(t *testing.T) {
	ctx, v := withViewer(user.RoleStaff, false)
	d := &doorSpy{}
	s := &Server{doors: d}

	res, err := s.handleListTickets(ctx, callToolRequest("list_tickets", map[string]any{"q": "printer", "limit": float64(5)}))
	require.NoError(t, err)
	require.False(t, res.IsError, resultText(t, res))
	require.Equal(t, v, d.viewer)
	require.Equal(t, viewer.ViaMCP, d.viewer.Via)
	require.Equal(t, ticket.ScopeVisible, d.def, "an absent scope is visible on this surface")
	require.Equal(t, url.Values{"q": {"printer"}, "limit": {"5"}}, d.query)

	for name, refusal := range map[string]error{
		"a refused listing": &ticket.FilterError{Kind: ticket.FilterForbidden, Msg: "you are not a member of that group"},
		"a missing scope":   &ticket.FilterError{Kind: ticket.FilterMissingScope, Msg: "this credential does not carry the requester_search:read scope"},
		"an invalid one":    &ticket.FilterError{Kind: ticket.FilterInvalid, Msg: "SLA tracking is off"},
	} {
		d.err = refusal
		res, err := s.handleListTickets(ctx, callToolRequest("list_tickets", map[string]any{}))
		require.NoError(t, err)
		require.True(t, res.IsError, name)
		require.Equal(t, refusal.(*ticket.FilterError).Msg, resultText(t, res), name)
	}

	d.calls = 0
	_, err = s.handleListTickets(ctx, callToolRequest("list_tickets", map[string]any{"limit": "ten"}))
	require.NoError(t, err)
	require.Zero(t, d.calls, "an argument of the wrong type never reaches the door")
}

var _ = errors.New
