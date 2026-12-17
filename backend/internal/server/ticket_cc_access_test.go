package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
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
// the requester's reply tier, and turns the copy switch on, in the position
// Copy recipients only, where a copy reaches an account's ticket. A copy row is
// written through the store because the add door is not built yet (WP-8).
func copyStaffOn(t *testing.T, h *harness, ticketID uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	require.NoError(t, h.adminSvc.SetBool(ctx, admin.KeyTicketCCEnabled, true))
	setGuestPosition(t, h, posCopyOnly)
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
	// A copy downloads an attachment of the ticket it is copied on (#165: download only).
	"GET /api/v1/tickets/{id}/attachments/{attachId}": true,
}

// TestCCPersona_StaffIsAUserCC walks every route under /tickets/{id} as a staff
// member who is copied on the ticket and outside their scope. It is walked twice:
// with the staff member's session, which is the reference (a key never does more
// than the person's session), and with the API key. Every route is in one of three
// places that say what a copy gets: copyReadRoutes (200), staffOnlyRoutes (403
// forbidden), or copyRefusals (the copy's exact refusal, and the same request as
// an administrator on the same ticket, which must work). A route in none of them
// fails the walk, so a new route is a decision and not a default.
func TestCCPersona_StaffIsAUserCC(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	administrator := loggedInAdmin(t, h)
	_, err := h.userSvc.Create(ctx, user.CreateUserInput{
		Email: "copy-target@test.local", DisplayName: "Copy Target",
		Role: user.RoleUser, Password: "a-real-passphrase",
	})
	require.NoError(t, err)

	routes := server.TicketRoutes(h.srv)
	require.Greater(t, len(routes), 20, "the walk found almost no /tickets/{id} routes")

	for _, cred := range []string{"session", "key"} {
		for _, route := range routes {
			method, pattern, _ := strings.Cut(route, " ")
			t.Run(cred+" "+route, func(t *testing.T) {
				fx := newCopyWalkFixture(t, h, administrator)
				path := walkPath(pattern, fx)
				rest := strings.TrimPrefix(pattern, "/api/v1/tickets/{id}")
				switch {
				case copyReadRoutes[route]:
					resp, _ := copyWalkRequest(t, h, cred, method, path, nil, nil)
					require.Equal(t, http.StatusOK, resp.StatusCode, "a copy may read %s", route)
				case isStaffOnly(rest):
					resp, body := copyWalkRequest(t, h, cred, method, path, nil, nil)
					require.Equal(t, http.StatusForbidden, resp.StatusCode, "a staff-only route refuses a copy: %s", body)
					code, _ := refusalOf(t, body)
					require.Equal(t, "forbidden", code)
				default:
					row, ok := copyRefusalsFor(fx)[route]
					require.True(t, ok, "%s: no row says what a copy gets; add it to copyReadRoutes, staffOnlyRoutes or copyRefusals", route)
					row.check(t, h, administrator, cred, method, path, fx)
				}
			})
		}
	}
}

// copyWalkFixture is a ticket a staff member is copied on, with an attachment and
// a second copy row on it, fresh for each walk row (the rows change the ticket).
type copyWalkFixture struct {
	ticket ticket.Ticket
	attach string // a real attachment on the ticket
	cc     string // another copy row on the ticket, not the staff member's own
}

func newCopyWalkFixture(t *testing.T, h *harness, administrator *session) copyWalkFixture {
	t.Helper()
	ctx := context.Background()
	tk := copiedStaffTicket(t, h)
	res := uploadAsSession(t, administrator, tk.ID.String(), "seed.txt", []byte("seed"))
	require.Equal(t, http.StatusCreated, res.StatusCode, copyBody(t, res))
	atts := attachmentsOf(t, h, tk.ID)
	require.NotEmpty(t, atts)
	ccID := uuid.New()
	_, err := h.ticketStore.InsertCC(ctx, ticketstore.CC{
		ID: ccID, TicketID: tk.ID, Email: "another-copy@example.test",
		AddedBy: "requester", CanReply: true, StaffGrant: true,
	})
	require.NoError(t, err)
	return copyWalkFixture{ticket: tk, attach: atts[0].ID.String(), cc: ccID.String()}
}

// walkPath fills the route with the fixture's ids; a path parameter the fixture
// does not name is a random id (the staff-only routes need no real one).
func walkPath(pattern string, fx copyWalkFixture) string {
	path := strings.ReplaceAll(pattern, "{id}", fx.ticket.ID.String())
	path = strings.ReplaceAll(path, "{attachId}", fx.attach)
	path = strings.ReplaceAll(path, "{ccId}", fx.cc)
	return pathParam.ReplaceAllString(path, uuid.NewString())
}

// copyWalkRequest sends one request as the copy: with the staff member's session
// (the reference) or with the API key. upload, when set, is a multipart file.
func copyWalkRequest(t *testing.T, h *harness, cred, method, path string, body any, upload []byte) (*http.Response, string) {
	t.Helper()
	var buf bytes.Buffer
	contentType := "application/json"
	switch {
	case upload != nil:
		mw := multipart.NewWriter(&buf)
		fw, err := mw.CreateFormFile("file", "note.txt")
		require.NoError(t, err)
		_, err = fw.Write(upload)
		require.NoError(t, err)
		require.NoError(t, mw.Close())
		contentType = mw.FormDataContentType()
	case body != nil:
		require.NoError(t, json.NewEncoder(&buf).Encode(body))
	}
	req := httptest.NewRequest(method, path, &buf)
	if cred == "key" {
		req.Header.Set("Authorization", "ApiKey "+h.apiKey)
	} else {
		req.Header.Set("Cookie", h.session(t, asStaff))
	}
	if upload != nil || body != nil {
		req.Header.Set("Content-Type", contentType)
	}
	rr := httptest.NewRecorder()
	h.srv.ServeHTTP(rr, req)
	resp := rr.Result()
	return resp, readBody(t, resp)
}

// refusalOf reads the code and the message of a JSON error body.
func refusalOf(t *testing.T, body string) (code, message string) {
	t.Helper()
	var e struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	require.NoError(t, json.Unmarshal([]byte(body), &e), "body: %s", body)
	return e.Error.Code, e.Error.Message
}

// copyRefusal is one write a copy is refused. The copy gets status, code and
// words (keyCode replaces the code for the API key, where the route denies
// machine credentials first). The same request as an administrator, on the same
// ticket and after the copy's refusal, must answer control (0: any 2xx).
type copyRefusal struct {
	closed  bool   // the ticket is Closed before the request
	policy  bool   // closed_reopen_policy is staff_admin before the request
	upload  []byte // the request is a multipart file
	body    any
	status  int
	code    string
	words   string
	keyCode string
	control int
}

// check sends the copy's request, asserts its refusal exactly, then sends the
// administrator's control and asserts it works.
func (row copyRefusal) check(t *testing.T, h *harness, administrator *session, cred, method, path string, fx copyWalkFixture) {
	t.Helper()
	ctx := context.Background()
	if row.closed {
		require.NoError(t, h.ticketSvc.Close(ctx, fx.ticket.ID, ticket.Actor{UserID: &h.adminID, Role: user.RoleAdmin}))
	}
	policy := "off"
	if row.policy {
		policy = "staff_admin"
	}
	require.NoError(t, h.adminSvc.SetString(ctx, admin.KeyClosedReopenPolicy, policy))

	resp, body := copyWalkRequest(t, h, cred, method, path, row.body, row.upload)
	require.Equal(t, row.status, resp.StatusCode, "copy (%s): %s", cred, body)
	code, message := refusalOf(t, body)
	if cred == "key" && row.keyCode != "" {
		require.Equal(t, row.keyCode, code, "key: %s", body)
	} else {
		require.Equal(t, row.code, code, body)
		require.Equal(t, row.words, message, body)
	}

	var controlStatus int
	if row.upload != nil {
		res := uploadAsSession(t, administrator, fx.ticket.ID.String(), "admin.txt", row.upload)
		controlStatus = res.StatusCode
		require.Equal(t, http.StatusCreated, controlStatus, copyBody(t, res), "the administrator may do this")
		return
	}
	resp, raw := administrator.send(t, method, path, row.body)
	controlStatus = resp.StatusCode
	if row.control == 0 {
		require.True(t, controlStatus >= 200 && controlStatus < 300, "the administrator may do this: %s", raw)
		return
	}
	require.Equal(t, row.control, controlStatus, "the administrator may do this: %s", raw)
}

// copyRefusalsFor is what a copy is refused, route by route, with the
// administrator's control for the same request. A route in none of the three
// lists fails the walk.
func copyRefusalsFor(fx copyWalkFixture) map[string]copyRefusal {
	const generic = "you do not have permission to perform this action"
	id := fx.ticket.ID.String()
	return map[string]copyRefusal{
		"PATCH /api/v1/tickets/{id}/": {
			body: map[string]any{"priority": "high"}, status: http.StatusForbidden,
			code: "forbidden", words: generic, control: http.StatusOK,
		},
		"POST /api/v1/tickets/{id}/attachments": {
			upload: []byte("a copy's upload"), status: http.StatusNotFound,
			code: "not_found", words: "not found", control: http.StatusCreated,
		},
		"POST /api/v1/tickets/{id}/ccs": {
			body:   map[string]any{"emails": []string{"copy-target@test.local"}},
			status: http.StatusForbidden, code: "forbidden",
			words: "copy recipients cannot add others", keyCode: "session_required",
		},
		"DELETE /api/v1/tickets/{id}/ccs/{ccId}": {
			status: http.StatusForbidden, code: "forbidden", words: generic,
			keyCode: "session_required", control: http.StatusNoContent,
		},
		"POST /api/v1/tickets/{id}/close": {
			body: map[string]any{}, status: http.StatusForbidden, code: "forbidden",
			words: "only admins can close tickets", control: http.StatusOK,
		},
		// The copy is refused by the handler's capability check, after the body
		// is decoded as PATCH's is; the control names the ticket's own requester,
		// so the administrator's request changes nothing.
		"PUT /api/v1/tickets/{id}/requester": {
			body: map[string]any{"reporter_user_id": fx.ticket.ReporterUserID.String()}, status: http.StatusForbidden,
			code: "forbidden", words: generic, control: http.StatusOK,
		},
		"PUT /api/v1/tickets/{id}/custom-fields": {
			body: map[string]any{}, status: http.StatusForbidden, code: "forbidden",
			words: "only staff can edit custom fields", control: http.StatusNoContent,
		},
		"POST /api/v1/tickets/{id}/follow-up": {
			closed: true, body: map[string]any{}, status: http.StatusNotFound,
			code: "not_found", words: "not found: ticket " + id, control: http.StatusCreated,
		},
		"POST /api/v1/tickets/{id}/reopen": {
			closed: true, policy: true, body: map[string]any{}, status: http.StatusForbidden,
			code: "forbidden", words: "users cannot directly reopen tickets", control: http.StatusOK,
		},
		"POST /api/v1/tickets/{id}/replies": {
			body:   map[string]any{"body": "x", "internal": true},
			status: http.StatusForbidden, code: "forbidden",
			words: "only staff can post internal notes", control: http.StatusCreated,
		},
		"POST /api/v1/tickets/{id}/resolve": {
			body: map[string]any{}, status: http.StatusForbidden, code: "forbidden",
			words: generic, control: http.StatusOK,
		},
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
			require.Equal(t, "you do not have permission to perform this action",
				mcpRefused(t, c, "assign_ticket", map[string]any{"ticket_id": id, "assignee_user_id": h.staffID.String()}))
			require.Equal(t, "you do not have permission to perform this action",
				mcpRefused(t, c, "update_ticket_status", map[string]any{"ticket_id": id, "status_id": statusIDNamed(t, h, ticket.StatusNameResolved).String()}))
			require.Equal(t, "only staff can post internal notes",
				mcpRefused(t, c, "add_reply", map[string]any{"ticket_id": id, "body": "a staff note", "internal": true}))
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
			setGuestPosition(t, h, posCopyOnly)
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
			setGuestPosition(t, h, posCopyOnly)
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
