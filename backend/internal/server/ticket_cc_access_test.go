package server_test

import (
	"context"
	"io"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/ticketstore"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/server"
)

// copyStaffOn makes the seeded staff member a copy recipient of a ticket, with
// the requester's reply tier, and turns the copy switch on. A copy row is
// written through the store because the add door is not built yet (WP-8).
func copyStaffOn(t *testing.T, h *harness, ticketID uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	require.NoError(t, h.adminSvc.SetBool(ctx, admin.KeyTicketCCEnabled, true))
	_, err := h.ticketStore.InsertCC(ctx, ticketstore.CC{
		ID:       uuid.New(),
		TicketID: ticketID,
		Email:    "copied-staff@example.test",
		UserID:   uuid.NullUUID{UUID: h.staffID, Valid: true},
		AddedBy:  "requester",
		CanReply: true,
	})
	require.NoError(t, err)
}

// copiedStaffTicket is a ticket the staff member's scope does not cover, which
// they are copied on. Scope is enforced first, so their only way in is the copy.
func copiedStaffTicket(t *testing.T, h *harness) ticket.Ticket {
	t.Helper()
	tk := ticketFor(t, h, "Copied staff member", h.userID)
	enableScope(t, h)
	copyStaffOn(t, h, tk.ID)
	return tk
}

var pathParam = regexp.MustCompile(`\{[^}]+\}`)

// staffOnlyRoutes are the groups behind RequireRole(admin, staff): a copy is a
// user role once requireTicketAccess has swapped the actor, so each is refused
// with 403, not 404. Matched on the route after the id.
var staffOnlyRoutes = []string{
	"/links", "/history", "/audit", "/tags", "/followers", "/follow",
	"/followers/", "/canned-responses", "/attachments/{attachId}/reputation",
}

// copyReadRoutes are what a copy recipient may read on a ticket.
var copyReadRoutes = map[string]bool{
	"GET /api/v1/tickets/{id}/":              true,
	"GET /api/v1/tickets/{id}/replies":       true,
	"GET /api/v1/tickets/{id}/attachments":   true,
	"GET /api/v1/tickets/{id}/custom-fields": true,
	// A copy reads its own row of the copy list, and only that (WP-11).
	"GET /api/v1/tickets/{id}/ccs": true,
}

// TestCCPersona_StaffIsAUserCC walks every route under /tickets/{id} as a staff
// member who is copied on the ticket and outside their scope. The read routes
// answer; the staff-only groups refuse with 403; every other route refuses
// (not 2xx). No route lets the copy act as staff.
func TestCCPersona_StaffIsAUserCC(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	tk := copiedStaffTicket(t, h)

	routes := server.TicketRoutes(h.srv)
	require.Greater(t, len(routes), 20, "the walk found almost no /tickets/{id} routes")

	for _, route := range routes {
		method, pattern, _ := strings.Cut(route, " ")
		path := strings.ReplaceAll(pattern, "{id}", tk.ID.String())
		path = pathParam.ReplaceAllString(path, uuid.NewString())
		rest := strings.TrimPrefix(pattern, "/api/v1/tickets/{id}")
		t.Run(route, func(t *testing.T) {
			// A PATCH with an empty body changes nothing, so it is sent a change a
			// requester is not allowed to make.
			var body any
			if method == http.MethodPatch {
				body = map[string]any{"priority": "high"}
			}
			resp := h.do(t, method, path, body)
			switch {
			case copyReadRoutes[route]:
				require.Equal(t, http.StatusOK, resp.StatusCode, "a copy may read this")
			case isStaffOnly(rest):
				require.Equal(t, http.StatusForbidden, resp.StatusCode, "a staff-only route refuses a copy")
			default:
				require.False(t, resp.StatusCode >= 200 && resp.StatusCode < 300,
					"a copy must not reach %s, got %d", route, resp.StatusCode)
			}
		})
	}
}

func isStaffOnly(rest string) bool {
	for _, p := range staffOnlyRoutes {
		if strings.HasSuffix(p, "/") {
			if strings.HasPrefix(rest, p) {
				return true
			}
			continue
		}
		if rest == p || strings.HasPrefix(rest, p+"/") {
			return true
		}
	}
	return false
}

// TestLinks_ACCdTicketIsNotALinkTarget: a staff member in scope on A, and copied
// on B which is out of their scope, cannot link A to B. B is not a link target
// for them, so the answer is the same as for a ticket that does not exist.
func TestLinks_ACCdTicketIsNotALinkTarget(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	mine := ticketFor(t, h, "In my scope", h.staffID)
	copied := ticketFor(t, h, "Copied only", h.userID)
	enableScope(t, h)
	copyStaffOn(t, h, copied.ID)

	resp := h.do(t, http.MethodPost, "/api/v1/tickets/"+mine.ID.String()+"/links", map[string]any{
		"target_id": copied.ID.String(),
		"link_type": string(ticket.LinkRelatedTo),
	})
	require.Equal(t, http.StatusNotFound, resp.StatusCode)
}

// TestMCP_StaffCCCannotAssignOrSetStatusOrPostNote: over MCP a staff member who
// is copied on a ticket outside their scope reads it as a copy, and every
// staff-only tool that takes the ticket is refused, as a requester's would be.
func TestMCP_StaffCCCannotAssignOrSetStatusOrPostNote(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	tk := copiedStaffTicket(t, h)
	id := tk.ID.String()

	for _, tr := range mcpTransports {
		t.Run(tr.name, func(t *testing.T) {
			c := tr.open(t, h, h.apiKey)
			// The read tools answer a copy as they answer a requester.
			mcpJSON(t, c, "get_ticket", map[string]any{"id": id})
			mcpRefused(t, c, "create_follow_up", map[string]any{"ticket_id": id})
			mcpRefused(t, c, "assign_ticket", map[string]any{"ticket_id": id, "assignee_user_id": h.staffID.String()})
			mcpRefused(t, c, "update_ticket_status", map[string]any{"ticket_id": id, "status_id": statusIDNamed(t, h, ticket.StatusNameResolved).String()})
			mcpRefused(t, c, "add_reply", map[string]any{"ticket_id": id, "body": "a staff note", "internal": true})
			_, isErr := mcpToolText(t, c.call(t, "list_attachments", map[string]any{"ticket_id": id}))
			require.False(t, isErr, "a copy may list the attachments, as a requester may")
		})
	}
}

// TestMCP_ACopyIsToldAFollowUpIsNotFound: a copy recipient asking for a follow-up
// on a closed ticket it is copied on is refused as "not found", as REST refuses
// it. Over MCP that answer used to be a fault ("create follow-up failed", logged
// at ERROR), because the tool had no arm for a not-found door error.
func TestMCP_ACopyIsToldAFollowUpIsNotFound(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	tk := copiedStaffTicket(t, h)
	id := tk.ID.String()
	require.NoError(t, h.ticketSvc.Close(ctx, tk.ID, ticket.Actor{UserID: &h.adminID, Role: user.RoleAdmin}))

	for _, tr := range mcpTransports {
		t.Run(tr.name, func(t *testing.T) {
			c := tr.open(t, h, h.apiKey)
			require.Equal(t, "not found: ticket "+id,
				mcpRefused(t, c, "create_follow_up", map[string]any{"ticket_id": id}))
		})
	}

	res := h.doSession(t, h.session(t, asStaff), http.MethodPost, "/api/v1/tickets/"+id+"/follow-up", nil)
	body := readBody(t, res)
	require.Equal(t, http.StatusNotFound, res.StatusCode, body)
	require.Equal(t, "not_found", errCode(t, []byte(body)))

	links, err := h.ticketSvc.ListLinks(ctx, tk.ID)
	require.NoError(t, err)
	require.Empty(t, links, "nothing was created")
}

// TestMCP_StaffCopyGetsTheCopyView: over both MCP transports, get_ticket answers
// a staff member copied out of scope with the copy view (P1, P3). Without a
// staff grant the internal note and the requester line are absent. With a staff
// grant the note appears, and the requester line stays absent. A copy's read
// must not depend on which transport carries it.
func TestMCP_StaffCopyGetsTheCopyView(t *testing.T) {
	for _, grant := range []bool{false, true} {
		t.Run(map[bool]string{false: "no staff grant", true: "staff grant"}[grant], func(t *testing.T) {
			h, cleanup := newHarness(t)
			defer cleanup()
			ctx := context.Background()
			tk := ticketFor(t, h, "MCP copy view", h.userID)
			id := tk.ID.String()
			const note = "SECRET-NOTE-MCP"
			res := h.doAsAdmin(t, http.MethodPost, "/api/v1/tickets/"+id+"/replies", map[string]any{"body": note, "internal": true})
			require.Equal(t, http.StatusCreated, res.StatusCode, copyBody(t, res))

			enableScope(t, h)
			require.NoError(t, h.adminSvc.SetBool(ctx, admin.KeyTicketCCEnabled, true))
			addedBy := "requester"
			if grant {
				addedBy = "staff"
			}
			_, err := h.ticketStore.InsertCC(ctx, ticketstore.CC{
				ID: uuid.New(), TicketID: tk.ID, Email: "copied-staff@example.test",
				UserID: uuid.NullUUID{UUID: h.staffID, Valid: true}, AddedBy: addedBy,
				CanReply: true, StaffGrant: grant,
			})
			require.NoError(t, err)

			for _, tr := range mcpTransports {
				t.Run(tr.name, func(t *testing.T) {
					c := tr.open(t, h, h.apiKey)
					text, isErr := mcpToolText(t, c.call(t, "get_ticket", map[string]any{"id": id}))
					require.False(t, isErr, text)
					require.NotContains(t, text, `"requester"`, "a copy read the requester line")
					require.NotContains(t, text, `"reporter_user_id"`, "a copy read the reporter")
					if grant {
						require.Contains(t, text, note, "a staff-granted copy reads internal notes")
					} else {
						require.NotContains(t, text, note, "a copy without a grant read an internal note")
					}
				})
			}
		})
	}
}

// copyBody reads a response body and closes it.
func copyBody(t *testing.T, r *http.Response) string {
	t.Helper()
	defer r.Body.Close()
	b, err := io.ReadAll(r.Body)
	require.NoError(t, err)
	return string(b)
}

// TestCCPersona_StaffCopyGetsTheCopyViewAndNoPower: a staff member copied out of
// scope reads the ticket as a copy. The body has no requester line, and internal
// notes appear only for a staff-granted row (P3). Every staff power is refused
// with a real body, so a 400 for a missing field cannot hide a missing refusal.
// A public reply is the one write a copy may make.
func TestCCPersona_StaffCopyGetsTheCopyViewAndNoPower(t *testing.T) {
	for _, grant := range []bool{false, true} {
		t.Run(map[bool]string{false: "no staff grant", true: "staff grant"}[grant], func(t *testing.T) {
			h, cleanup := newHarness(t)
			defer cleanup()
			ctx := context.Background()
			tk := ticketFor(t, h, "Copy view", h.userID)
			id := tk.ID.String()
			const note = "SECRET-NOTE"
			res := h.doAsAdmin(t, http.MethodPost, "/api/v1/tickets/"+id+"/replies", map[string]any{"body": note, "internal": true})
			require.Equal(t, http.StatusCreated, res.StatusCode, copyBody(t, res))

			enableScope(t, h)
			require.NoError(t, h.adminSvc.SetBool(ctx, admin.KeyTicketCCEnabled, true))
			addedBy := "requester"
			if grant {
				addedBy = "staff"
			}
			_, err := h.ticketStore.InsertCC(ctx, ticketstore.CC{
				ID: uuid.New(), TicketID: tk.ID, Email: "copied-staff@example.test",
				UserID: uuid.NullUUID{UUID: h.staffID, Valid: true}, AddedBy: addedBy,
				CanReply: true, StaffGrant: grant,
			})
			require.NoError(t, err)

			get := copyBody(t, h.do(t, http.MethodGet, "/api/v1/tickets/"+id, nil))
			require.NotContains(t, get, `"requester"`, "a copy read the requester line")

			replies := copyBody(t, h.do(t, http.MethodGet, "/api/v1/tickets/"+id+"/replies", nil))
			if grant {
				require.Contains(t, replies, note, "a staff-granted copy reads internal notes")
			} else {
				require.NotContains(t, replies, note, "a copy without a grant read an internal note")
			}

			resolved := statusIDNamed(t, h, ticket.StatusNameResolved)
			for _, c := range []struct {
				method, path string
				body         any
			}{
				{http.MethodPatch, "", map[string]any{"status_id": resolved.String()}},
				{http.MethodPatch, "", map[string]any{"assignee_user_id": h.staffID.String()}},
				{http.MethodPatch, "", map[string]any{"priority": "low"}},
				{http.MethodPost, "/resolve", map[string]any{"notes": "x"}},
				{http.MethodPost, "/close", map[string]any{}},
				{http.MethodPost, "/reopen", map[string]any{}},
				{http.MethodPost, "/follow-up", map[string]any{}},
				{http.MethodPost, "/replies", map[string]any{"body": "a staff note", "internal": true}},
				{http.MethodPut, "/custom-fields", map[string]any{"values": map[string]any{}}},
				{http.MethodPost, "/links", map[string]any{"target_id": uuid.NewString(), "link_type": "related_to"}},
				{http.MethodPost, "/tags", map[string]any{"name": "x"}},
			} {
				res := h.do(t, c.method, "/api/v1/tickets/"+id+c.path, c.body)
				require.Containsf(t, []int{http.StatusForbidden, http.StatusNotFound}, res.StatusCode,
					"%s %s: a copy must be refused by the access gate, got %d: %s", c.method, c.path, res.StatusCode, copyBody(t, res))
			}

			res = h.do(t, http.MethodPost, "/api/v1/tickets/"+id+"/replies", map[string]any{"body": "a public reply by a copy"})
			require.Equal(t, http.StatusCreated, res.StatusCode, "a copy may reply in public: %s", copyBody(t, res))
		})
	}
}
