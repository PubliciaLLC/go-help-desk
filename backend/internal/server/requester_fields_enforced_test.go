package server_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/mcp"
)

// One definition of what a requester or a guest may see of a ticket
// (ticket.RequesterTicketKeys, Erik 2026-10-15), enforced where responses leave
// the server. This test does not trust that every route was wrapped: it calls
// EVERY route the router serves as a requester, against a ticket with every
// field filled, and fails if a key from the never list turns up anywhere in any
// body, or a ticket-shaped object carries a key outside the allowed list.
//
// Write routes are called with an empty body, which mostly answers 400; the ones
// that return a ticket on success (create, follow-up) are driven again with a
// real body below. MCP is not on the router, so its tools are driven by name in
// TestRequesterResponses_MCP; mcp's own test fails when a tool is not classified.

type fieldRules struct {
	never   map[string]bool
	allowed map[string]bool // keys a ticket-shaped object may carry

	// The objects around a ticket have lists of their own (1.3.0, H3): a
	// reply-shaped object (it has a body_format) and an attachment-shaped one
	// (it has a filename and a size) may carry only these. nil means the viewer
	// is shown no such object, so the shape is not looked for.
	reply, attachment map[string]bool
	replyNever        map[string]bool
	attachmentNever   map[string]bool
}

func requesterRules() fieldRules {
	r := fieldRules{never: map[string]bool{}, allowed: map[string]bool{}}
	for _, k := range ticket.RequesterNeverTicketKeys() {
		r.never[k] = true
	}
	for _, k := range append(ticket.RequesterTicketKeys(), ticket.RequesterWrapperKeys()...) {
		r.allowed[k] = true
	}
	r.reply, r.replyNever = asKeySet(ticket.RequesterReplyKeys()), asKeySet(ticket.RequesterNeverReplyKeys())
	r.attachment, r.attachmentNever = asKeySet(ticket.RequesterAttachmentKeys()), asKeySet(ticket.RequesterNeverAttachmentKeys())
	return r
}

func asKeySet(keys []string) map[string]bool {
	m := map[string]bool{}
	for _, k := range keys {
		m[k] = true
	}
	return m
}

func guestRules() fieldRules {
	r := requesterRules()
	r.allowed = map[string]bool{"status": true, "replies": true, "has_follow_up": true}
	for _, k := range ticket.GuestTicketKeys() {
		r.allowed[k] = true
	}
	// A guest's reply is {id, body, body_format, created_at, from_you, side}; no
	// attachment is listed to a guest.
	r.reply = map[string]bool{"id": true, "body": true, "body_format": true, "created_at": true, "from_you": true, "side": true}
	r.replyNever = asKeySet(ticket.RequesterNeverReplyKeys())
	r.attachment, r.attachmentNever = nil, nil
	return r
}

// scan walks decoded JSON. A "ticket-shaped" object is one with a tracking
// number. It reports whether it saw one.
func (r fieldRules) scan(t *testing.T, label string, v any) (sawTicket bool) {
	t.Helper()
	switch x := v.(type) {
	case map[string]any:
		_, isTicket := x["tracking_number"]
		_, isReply := x["body_format"]
		_, isFile := x["filename"]
		isFile = isFile && x["size_bytes"] != nil
		for k, child := range x {
			if isReply && r.reply != nil {
				require.True(t, r.reply[k], "%s: a reply carries %q, which is not on its allowed list", label, k)
				require.False(t, r.replyNever[k], "%s: a reply carries %q", label, k)
			}
			if isFile && r.attachment != nil {
				require.True(t, r.attachment[k], "%s: an attachment carries %q, which is not on its allowed list", label, k)
				require.False(t, r.attachmentNever[k], "%s: an attachment carries %q", label, k)
			}
			// updated_at and closed_at are ordinary names (a user has an updated_at
			// too), so they are checked inside a ticket-shaped object only.
			if r.never[k] && (isTicket || (k != "updated_at" && k != "closed_at")) {
				require.Fail(t, "key must never reach this viewer", "%s: key %q", label, k)
			}
			if isTicket {
				require.True(t, r.allowed[k], "%s: ticket carries %q, which is not on the allowed list", label, k)
			}
			if r.scan(t, label, child) {
				sawTicket = true
			}
		}
		return sawTicket || isTicket
	case []any:
		for _, e := range x {
			if r.scan(t, label, e) {
				sawTicket = true
			}
		}
	}
	return sawTicket
}

func (r fieldRules) scanBody(t *testing.T, label string, body []byte) bool {
	t.Helper()
	var v any
	if json.Unmarshal(body, &v) != nil {
		return false // not JSON: a file, a redirect, an empty body
	}
	return r.scan(t, label, v)
}

// everyFieldTicket files a ticket for the requester and fills every field a
// ticket has, including the ones only staff set.
func everyFieldTicket(t *testing.T, h *harness) ticket.Ticket {
	t.Helper()
	ctx := context.Background()
	ty, err := h.categorySvc.CreateTypeWithDescription(ctx, h.catID, "T"+uuid.NewString()[:6], "", 1)
	require.NoError(t, err)
	it, err := h.categorySvc.CreateItemWithDescription(ctx, ty.ID, "I"+uuid.NewString()[:6], "", 1)
	require.NoError(t, err)
	grp, err := h.groupSvc.Create(ctx, "G"+uuid.NewString()[:6], "d")
	require.NoError(t, err)

	tk, err := h.ticketSvc.Create(ctx, ticket.CreateInput{DescriptionFormat: ticket.TextFormatPlain, SourceChannel: ticket.ChannelWeb,
		Subject: "Every field", Description: "all of them", CategoryID: h.catID, TypeID: &ty.ID, ItemID: &it.ID,
		Priority: ticket.PriorityHigh, ReporterUserID: &h.userID,
	})
	require.NoError(t, err)
	now := time.Now().UTC().Truncate(time.Second)
	notes := "fixed it"
	tk.AssigneeUserID, tk.AssigneeGroupID = &h.staffID, &grp.ID
	tk.ResolutionNotes, tk.ResolvedAt, tk.ClosedAt = &notes, &now, &now
	tk.PendingSince, tk.SLAPausedSeconds, tk.ReopenCount = &now, 120, 2
	tk.LastReopenedAt, tk.PausedSecondsAtLastReopen = &now, 60
	require.NoError(t, h.ticketStore.Update(ctx, tk))
	return tk
}

func TestRequesterResponses_NoRouteLeaksAFieldOutsideTheAllowedList(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	tk := everyFieldTicket(t, h)
	other, err := h.ticketSvc.Create(ctx, ticket.CreateInput{DescriptionFormat: ticket.TextFormatPlain, SourceChannel: ticket.ChannelWeb,
		Subject: "Linked", Description: "d", CategoryID: h.catID, Priority: ticket.PriorityLow, ReporterUserID: &h.userID,
	})
	require.NoError(t, err)
	staff := ticket.Actor{UserID: &h.staffID, Role: user.RoleStaff}
	require.NoError(t, addLinkAs(h.ticketSvc, ctx, tk.ID, other.ID, ticket.LinkRelatedTo, staff))
	newStatus := statusIDNamed(t, h, ticket.StatusNameNew)
	_, err = h.ticketSvc.AddReply(ctx, ticket.ReplyInput{
		TicketID:             tk.ID,
		Body:                 "public answer",
		Format:               ticket.TextFormatPlain,
		NotifyCustomer:       true,
		Actor:                staff,
		ReopenWindowDays:     7,
		ReopenTargetStatusID: newStatus,
	})
	require.NoError(t, err)
	_, err = h.ticketSvc.AddReply(ctx, ticket.ReplyInput{
		TicketID:             tk.ID,
		Body:                 "staff only note",
		Format:               ticket.TextFormatPlain,
		Internal:             true,
		Actor:                staff,
		ReopenWindowDays:     7,
		ReopenTargetStatusID: newStatus,
	})
	require.NoError(t, err)
	virus := "Eicar-Test-Signature"
	addAttachmentRow(t, h, tk.ID, "held.zip", &virus, nil)

	rules := requesterRules()
	routes := h.srv.RoutesForTest()
	require.Greater(t, len(routes), 100, "the walk found almost no routes, so it is not looking at the router")

	called, sawTickets := 0, 0
	sawReplies, sawFiles := false, false
	byRoute := map[string]bool{}
	for _, rt := range routes {
		if !strings.HasPrefix(rt.Pattern, "/api/v1/") || strings.Contains(rt.Pattern, "*") ||
			strings.HasPrefix(rt.Pattern, "/api/v1/auth/") {
			continue
		}
		path := rt.Pattern
		for _, sub := range [][2]string{{"{id}", tk.ID.String()}, {"{targetId}", other.ID.String()}, {"{linkType}", "related_to"}} {
			path = strings.ReplaceAll(path, sub[0], sub[1])
		}
		for strings.Contains(path, "{") {
			i, j := strings.Index(path, "{"), strings.Index(path, "}")
			path = path[:i] + uuid.NewString() + path[j+1:]
		}
		var body any
		if rt.Method != http.MethodGet && rt.Method != http.MethodHead {
			body = map[string]any{}
		}
		res := h.doAsUser(t, rt.Method, path, body)
		b, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if rt.Method == http.MethodGet && rt.Pattern == "/api/v1/tickets/{id}/" {
			// The one ticket a requester reads is exactly the allowed list plus the
			// wrapper keys: nothing on it is missing and nothing else is there (no
			// closed_at, no updated_at, and since 1.3.0 no assignee_user_id: owner
			// ruling Q4).
			var got map[string]any
			require.NoError(t, json.Unmarshal(b, &got))
			keys := []string{}
			for k := range got {
				keys = append(keys, k)
			}
			// Spelled out, not read from the list under test.
			// item_id is the conditional key (#711): with Items not visible to
			// the requester, which is the default, it is not sent.
			require.ElementsMatch(t, []string{
				"category_id", "created_at", "description", "description_format", "id", "priority",
				"resolution_notes", "resolved_at", "status_id", "subject", "tracking_number", "type_id",
				"sla", "can_reopen",
			}, keys)
			require.NotContains(t, got, "item_id")
		}
		if rt.Method == http.MethodGet && rt.Pattern == "/api/v1/tickets/{id}/replies" {
			// The conversation a requester reads: the public answer, never the
			// note, each reply cut to its own list.
			var rows []map[string]any
			require.NoError(t, json.Unmarshal(b, &rows), string(b))
			require.Len(t, rows, 1, string(b))
			require.ElementsMatch(t, ticket.RequesterReplyKeys(), mapKeys(rows[0]))
			sawReplies = true
		}
		if rt.Method == http.MethodGet && rt.Pattern == "/api/v1/tickets/{id}/attachments" {
			var rows []map[string]any
			require.NoError(t, json.Unmarshal(b, &rows), string(b))
			require.Len(t, rows, 1, string(b))
			require.Equal(t, true, rows[0]["quarantined"])
			require.NotContains(t, rows[0], "reputation")
			require.NotContains(t, rows[0], "ticket_id")
			sawFiles = true
		}
		called++
		if rules.scanBody(t, rt.Method+" "+rt.Pattern, b) {
			sawTickets++
			byRoute[rt.Method+" "+rt.Pattern] = true
		}
	}
	require.Greater(t, called, 60, "too few routes were called to mean anything")
	require.True(t, sawReplies, "the replies route was not walked, so no reply was checked")
	require.True(t, sawFiles, "the attachments route was not walked, so no attachment was checked")
	// The routes known to return tickets were among those that did, so the scan
	// was looking at real ticket bodies.
	for _, want := range []string{"GET /api/v1/tickets/", "GET /api/v1/tickets/{id}/", "PATCH /api/v1/tickets/{id}/"} {
		require.True(t, byRoute[want], "%s did not return a ticket-shaped body to the requester; got %v", want, byRoute)
	}
	require.GreaterOrEqual(t, sawTickets, 3)
}

func mapKeys(m map[string]any) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

// The write routes that return a ticket on success need a body that succeeds.
func TestRequesterResponses_WritesThatReturnATicket(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	rules := requesterRules()

	res := h.doAsUser(t, http.MethodPost, "/api/v1/tickets", map[string]any{
		"subject": "New one", "description": "x", "category_id": h.catID.String(),
	})
	b, _ := io.ReadAll(res.Body)
	res.Body.Close()
	require.Equal(t, http.StatusCreated, res.StatusCode, string(b))
	require.True(t, rules.scanBody(t, "POST /tickets", b))

	tk := everyFieldTicket(t, h)
	admin := ticket.Actor{UserID: &h.adminID, Role: user.RoleAdmin}
	require.NoError(t, h.ticketSvc.Close(ctx, tk.ID, admin))
	res = h.doAsUser(t, http.MethodPost, "/api/v1/tickets/"+tk.ID.String()+"/follow-up", map[string]any{})
	b, _ = io.ReadAll(res.Body)
	res.Body.Close()
	require.Equal(t, http.StatusCreated, res.StatusCode, string(b))
	require.True(t, rules.scanBody(t, "POST /tickets/{id}/follow-up", b))
}

// A guest: every guest route, against a ticket with the guest's own fields.
func TestGuestResponses_NoRouteLeaksAFieldOutsideTheGuestList(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	tk, token := seedGuestTicket(t, h)
	rules := guestRules()

	var routes []string
	for _, rt := range h.srv.RoutesForTest() {
		if strings.HasPrefix(rt.Pattern, "/api/v1/guest/") {
			routes = append(routes, rt.Method+" "+rt.Pattern)
		}
	}
	require.GreaterOrEqual(t, len(routes), 5, "the walk found almost no guest routes: %v", routes)

	res := h.doGuest(t, http.MethodGet, "/api/v1/guest/ticket", token, nil)
	b, _ := io.ReadAll(res.Body)
	res.Body.Close()
	require.Equal(t, http.StatusOK, res.StatusCode, string(b))
	require.True(t, rules.scanBody(t, "GET /guest/ticket", b))
	var got map[string]any
	require.NoError(t, json.Unmarshal(b, &got))
	keys := []string{}
	for k := range got {
		keys = append(keys, k)
	}
	require.ElementsMatch(t, []string{"tracking_number", "subject", "description", "description_format", "status", "created_at", "replies", "has_follow_up"}, keys)
	_ = tk

	for _, rt := range routes {
		method, pattern, _ := strings.Cut(rt, " ")
		var body any
		if method != http.MethodGet {
			body = map[string]any{"body": "hello", "subject": "s", "description": "d", "email": "g@example.test", "name": "G",
				"category_id": h.catID.String(), "tracking_number": string(tk.TrackingNumber)}
		}
		res := h.doGuest(t, method, pattern, token, body)
		b, _ := io.ReadAll(res.Body)
		res.Body.Close()
		rules.scanBody(t, rt, b)
	}
}

// MCP: every tool that can return a ticket, called as a requester. The set is
// the one mcp's own test insists is classified.
func TestRequesterResponses_MCP(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	tk := everyFieldTicket(t, h)
	rules := requesterRules()
	id := tk.ID.String()

	// Arguments for each tool that can return a ticket. The tools themselves come
	// from mcp.TicketTools, so a tool added there without arguments here fails.
	args := map[string]map[string]any{
		"get_ticket":           {"id": id},
		"list_tickets":         {},
		"create_ticket":        {"subject": "x", "description": "d", "category_id": h.catID.String()},
		"assign_ticket":        {"ticket_id": id, "assignee_user_id": uuid.NewString()},
		"update_ticket_status": {"ticket_id": id, "status_id": uuid.NewString()},
		"create_follow_up":     {"ticket_id": id}, // the open ticket: refused. Each transport below swaps in a closed one.
	}
	type toolCall struct {
		tool string
		args map[string]any
	}
	var calls []toolCall
	for _, tool := range mcp.TicketTools() {
		a, ok := args[tool]
		require.True(t, ok, "mcp.TicketTools lists %q but this test has no arguments for it", tool)
		calls = append(calls, toolCall{tool, a})
	}
	require.Len(t, args, len(calls), "this test has arguments for a tool mcp.TicketTools no longer lists")
	for _, tr := range mcpTransports {
		t.Run(tr.name, func(t *testing.T) {
			c := tr.open(t, h, h.asRequester)
			// The follow-up of a closed ticket is a ticket a requester is now given
			// by this tool, so it is swept like the rest: one closed ticket each,
			// since a requester has one follow-up per ticket.
			closed := reporterClosedTicket(t, h)
			saw := map[string]bool{}
			for _, tc := range calls {
				if tc.tool == "create_follow_up" {
					tc.args = map[string]any{"ticket_id": closed.ID.String()}
				}
				raw := c.call(t, tc.tool, tc.args)
				var rpc struct {
					Result struct {
						Content []struct {
							Text string `json:"text"`
						} `json:"content"`
					} `json:"result"`
				}
				if json.Unmarshal([]byte(strings.TrimSpace(raw)), &rpc) != nil {
					continue
				}
				for _, part := range rpc.Result.Content {
					if rules.scanBody(t, tc.tool, []byte(part.Text)) {
						saw[tc.tool] = true
					}
					// A refusal's text is a sentence, not JSON; scan it as text too.
					for k := range rules.never {
						require.NotContains(t, part.Text, `"`+k+`"`, "%s", tc.tool)
					}
				}
			}
			// The tools a requester may use and that answer with a ticket, each
			// checked on its own: one flag for all of them let a tool that returned
			// nothing hide behind the others.
			for _, tool := range []string{"get_ticket", "list_tickets", "create_ticket", "create_follow_up"} {
				require.True(t, saw[tool], "%s returned no ticket to the requester, so nothing was checked", tool)
			}
		})
	}
}
