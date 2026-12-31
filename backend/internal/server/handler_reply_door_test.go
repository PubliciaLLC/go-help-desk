package server_test

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/ticketstore"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/capability"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/viewer"
	"github.com/publiciallc/go-help-desk/backend/internal/server"
)

// H3.10, WP-D2: POST /tickets/{id}/replies, POST /tickets/{id}/follow-up and
// GET /tickets/{id} are parse + the door + respond. What a reply may say and
// whom it tells is ticket.ShapeReply's; the plumbing is Server.AddReply.

// openTicketOf files an open ticket for the seeded requester.
func openTicketOf(t *testing.T, h *harness) ticket.Ticket {
	t.Helper()
	tk, err := h.ticketSvc.Create(context.Background(), ticket.CreateInput{DescriptionFormat: ticket.TextFormatPlain,
		SourceChannel: ticket.ChannelWeb, Subject: "Dock dead", Description: "x", CategoryID: h.catID, ReporterUserID: &h.userID})
	require.NoError(t, err)
	return tk
}

func repliesOf(t *testing.T, h *harness, id uuid.UUID) []ticket.Reply {
	t.Helper()
	rs, err := h.ticketSvc.ListReplies(context.Background(), id)
	require.NoError(t, err)
	return rs
}

func (h *harness) viewerOfRole(kind viewer.Kind, via viewer.Via) viewer.Viewer {
	v := viewer.Viewer{Kind: kind, Via: via, Machine: via != viewer.ViaWeb}
	switch kind {
	case viewer.Staff:
		v.UserID = h.staffID
	case viewer.Admin:
		v.UserID = h.adminID
	case viewer.Requester:
		v.UserID = h.userID
	}
	return v
}

// An empty reply says nothing and tells the requester so. The refusal is the
// service's, so no door can forget it: REST for every role, the guest link, MCP,
// the door itself and the service called bare all give the same answer, and
// nothing is written.
func TestAddReply_BlankBodyRefusedOnEveryDoor(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	tk := openTicketOf(t, h)
	gt, token := seedGuestTicket(t, h)
	path := "/api/v1/tickets/" + tk.ID.String() + "/replies"

	for _, blank := range []string{"", "   ", "\t\n"} {
		name := strings.NewReplacer("\t", `\t`, "\n", `\n`).Replace(blank)

		t.Run("REST staff "+name, func(t *testing.T) {
			res := h.do(t, http.MethodPost, path, map[string]any{"body": blank})
			b := readAll(t, res)
			require.Equal(t, http.StatusBadRequest, res.StatusCode, string(b))
			require.Equal(t, "body is required", messageOf(t, b))
			require.Equal(t, "bad_request", errCode(t, b))
		})
		t.Run("REST requester "+name, func(t *testing.T) {
			res := h.doAsUser(t, http.MethodPost, path, map[string]any{"body": blank})
			b := readAll(t, res)
			require.Equal(t, http.StatusBadRequest, res.StatusCode, string(b))
			require.Equal(t, "body is required", messageOf(t, b))
		})
		t.Run("guest link "+name, func(t *testing.T) {
			res := h.doGuest(t, http.MethodPost, "/api/v1/guest/replies", token, map[string]any{"body": blank})
			b := readAll(t, res)
			require.Equal(t, http.StatusBadRequest, res.StatusCode, string(b))
			require.Equal(t, "body is required", messageOf(t, b))
		})
		t.Run("MCP "+name, func(t *testing.T) {
			c := openMCP(t, h, h.apiKey)
			defer c.closeBody()
			out := c.call(t, "add_reply", map[string]any{"ticket_id": tk.ID.String(), "body": blank})
			require.Contains(t, out, `"isError":true`, out)
			require.Contains(t, out, "body is required", out)
		})
		t.Run("the door "+name, func(t *testing.T) {
			for _, v := range []viewer.Viewer{
				h.viewerOfRole(viewer.Staff, viewer.ViaMCP),
				h.viewerOfRole(viewer.Requester, viewer.ViaMCP),
			} {
				_, err := h.srv.AddReply(ctx, v, tk, ticket.ReplyRequest{Body: blank, Format: ticket.TextFormatPlain})
				require.ErrorIs(t, err, ticket.ErrValidation, v.Kind.String())
				require.EqualError(t, err, "body is required")
			}
		})
		t.Run("the service "+name, func(t *testing.T) {
			actor := ticket.Actor{UserID: &h.staffID, Role: "staff"}
			_, err := h.ticketSvc.AddReply(ctx, ticket.ReplyInput{
				TicketID:             tk.ID,
				Body:                 blank,
				Format:               ticket.TextFormatPlain,
				NotifyCustomer:       true,
				Actor:                actor,
				ReopenWindowDays:     7,
				ReopenTargetStatusID: uuid.New(),
			})
			require.ErrorIs(t, err, ticket.ErrValidation)
			require.EqualError(t, err, "body is required")
			_, err = h.ticketSvc.AddGuestReply(ctx, ticket.ReplyInput{
				TicketID:             gt.ID,
				Body:                 blank,
				Format:               ticket.TextFormatPlain,
				ReopenWindowDays:     7,
				ReopenTargetStatusID: uuid.New(),
			})
			require.ErrorIs(t, err, ticket.ErrValidation)
			require.EqualError(t, err, "body is required")
		})
	}
	require.Empty(t, repliesOf(t, h, tk.ID), "nothing was written")
	require.Empty(t, repliesOf(t, h, gt.ID), "nothing was written to the guest's ticket either")
}

type replyAnswer struct {
	ID         string        `json:"id"`
	Body       string        `json:"body"`
	AuthorName string        `json:"author_name"`
	Warnings   []wireWarning `json:"warnings"`
}

// A requester who asks for a silent reply is not given one: the requester's
// reply is always a message to the people handling the ticket, so it is sent
// with notify_customer true, and the answer says so. Staff are not told anything.
func TestReply_RequesterSilentWarning(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	tk := openTicketOf(t, h)
	path := "/api/v1/tickets/" + tk.ID.String() + "/replies"
	silent := []wireWarning{{Field: "notify_customer", Reason: "not_offered"}}

	res := h.doAsUser(t, http.MethodPost, path, map[string]any{"body": "psst", "notify_customer": false})
	b := readAll(t, res)
	require.Equal(t, http.StatusCreated, res.StatusCode, string(b))
	var got replyAnswer
	require.NoError(t, json.Unmarshal(b, &got), string(b))
	require.Equal(t, silent, got.Warnings)
	require.Equal(t, "psst", got.Body)
	for _, k := range []string{"author_id", "ticket_id", "internal", "notify_customer"} {
		require.NotContains(t, keysOfBody(t, b), k, "a requester's reply carries no "+k)
	}
	rs := repliesOf(t, h, tk.ID)
	require.Len(t, rs, 1)
	require.True(t, rs[0].NotifyCustomer, "sent with true")

	// nothing to say: no key, and what a requester's reply always was
	for name, fields := range map[string]map[string]any{
		"not sent":     {"body": "a"},
		"sent as true": {"body": "b", "notify_customer": true},
		"sent as null": {"body": "c", "notify_customer": nil},
	} {
		res = h.doAsUser(t, http.MethodPost, path, fields)
		b = readAll(t, res)
		require.Equal(t, http.StatusCreated, res.StatusCode, name+": "+string(b))
		require.NotContains(t, keysOfBody(t, b), "warnings", name)
	}

	// the door says the same to a requester over MCP
	ans, err := h.srv.AddReply(context.Background(), h.viewerOfRole(viewer.Requester, viewer.ViaMCP), tk,
		ticket.ReplyRequest{Body: "via the door", Format: ticket.TextFormatPlain, NotifyCustomer: boolPtr(false)})
	require.NoError(t, err)
	require.Equal(t, []ticket.Warning{{Field: "notify_customer", Reason: ticket.ReasonNotOffered}}, ans.Warnings)

	// staff: theirs to choose, said nothing of, honoured
	res = h.do(t, http.MethodPost, path, map[string]any{"body": "quietly", "notify_customer": false})
	b = readAll(t, res)
	require.Equal(t, http.StatusCreated, res.StatusCode, string(b))
	require.NotContains(t, keysOfBody(t, b), "warnings")
	var last ticket.Reply
	for _, r := range repliesOf(t, h, tk.ID) {
		if r.Body == "quietly" {
			last = r
		}
	}
	require.False(t, last.NotifyCustomer, "a staff member's silent reply is silent")
}

func boolPtr(b bool) *bool { return &b }

// A requester's internal note stays refused with the words it always had, and
// before the body is looked at: authorisation comes before validation.
func TestAddReply_RequesterInternalNoteWords(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	tk := openTicketOf(t, h)
	path := "/api/v1/tickets/" + tk.ID.String() + "/replies"

	for _, body := range []string{"a note", ""} {
		res := h.doAsUser(t, http.MethodPost, path, map[string]any{"body": body, "internal": true})
		b := readAll(t, res)
		require.Equal(t, http.StatusForbidden, res.StatusCode, string(b))
		require.Equal(t, "only staff can post internal notes", messageOf(t, b))
		require.Equal(t, "forbidden", errCode(t, b))
	}
	require.Empty(t, repliesOf(t, h, tk.ID))
}

// A guest's replies, listed and posted, are the one shape (ticket.RepliesFor and
// ReplyFor with the Guest viewer): no author, no ids, from_you.
func TestGuestReplies_OneShapeListedAndPosted(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	tk, token := seedGuestTicket(t, h)
	ctx := context.Background()
	_, err := h.ticketSvc.AddReply(ctx, ticket.ReplyInput{
		TicketID:             tk.ID,
		Body:                 "from support",
		Format:               ticket.TextFormatPlain,
		Actor:                ticket.Actor{UserID: &h.staffID, Role: "staff"},
		ReopenWindowDays:     7,
		ReopenTargetStatusID: uuid.New(),
	})
	require.NoError(t, err)
	_, err = h.ticketSvc.AddReply(ctx, ticket.ReplyInput{
		TicketID:             tk.ID,
		Body:                 "a staff note",
		Format:               ticket.TextFormatPlain,
		Internal:             true,
		Actor:                ticket.Actor{UserID: &h.staffID, Role: "staff"},
		ReopenWindowDays:     7,
		ReopenTargetStatusID: uuid.New(),
	})
	require.NoError(t, err)

	res := h.doGuest(t, http.MethodPost, "/api/v1/guest/replies", token, map[string]any{"body": "thanks", "internal": true})
	posted := readAll(t, res)
	require.Equal(t, http.StatusCreated, res.StatusCode, string(posted))
	require.ElementsMatch(t, []string{"id", "body", "body_format", "created_at", "from_you", "side"}, rawKeys(keysOfBody(t, posted)), string(posted))
	require.JSONEq(t, "true", string(keysOfBody(t, posted)["from_you"]))
	require.JSONEq(t, `"plain"`, string(keysOfBody(t, posted)["body_format"]))

	res = h.doGuest(t, http.MethodGet, "/api/v1/guest/ticket", token, nil)
	read := readAll(t, res)
	require.Equal(t, http.StatusOK, res.StatusCode, string(read))
	var page struct {
		Replies []map[string]json.RawMessage `json:"replies"`
	}
	require.NoError(t, json.Unmarshal(read, &page))
	require.Len(t, page.Replies, 2, "the internal note is not shown, the guest's own reply is")
	for _, r := range page.Replies {
		require.ElementsMatch(t, []string{"id", "body", "body_format", "created_at", "from_you", "side"}, rawKeys(r))
	}
	require.JSONEq(t, "false", string(page.Replies[0]["from_you"]))
	require.JSONEq(t, "true", string(page.Replies[1]["from_you"]))

	// no replies at all is a list, not null
	empty, etoken := seedGuestTicketFor(t, h, "empty@test.local")
	_ = empty
	res = h.doGuest(t, http.MethodGet, "/api/v1/guest/ticket", etoken, nil)
	require.Contains(t, string(readAll(t, res)), `"replies":[]`)
}

var volatileFollowUp = regexp.MustCompile(`"(id|tracking_number|created_at|updated_at|source_channel|pending_since)":"[^"]*",?`)

// The follow-up is one door. What REST answers a staff member, what the door
// answers a staff viewer that came by MCP, and what MCP's own tool gives today
// are the same ticket (ids, tracking numbers, timestamps and the channel aside:
// the channel is how each arrived, and that is the point of it).
//
// MCP's tool is still its own path until F1 puts it on the door; when it does,
// the third answer is the door's by construction and this test keeps holding the
// REST side to it.
func TestFollowUp_DoorSameForRESTAndMCP(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	// routed, so the read-back is part of what the three answers must agree on
	routeEverythingTo(t, h)

	norm := func(s string) string {
		return strings.TrimSpace(strings.ReplaceAll(volatileFollowUp.ReplaceAllString(s, ""), ",}", "}"))
	}
	// each follow-up is of its own closed ticket (one per ticket for a requester;
	// staff could do more, but the three must start from the same state)
	mk := func() ticket.Ticket { return reporterClosedTicket(t, h) }

	restRes := h.do(t, http.MethodPost, "/api/v1/tickets/"+mk().ID.String()+"/follow-up", nil)
	rest := readAll(t, restRes)
	require.Equal(t, http.StatusCreated, restRes.StatusCode, string(rest))

	door, err := h.srv.CreateFollowUp(ctx, h.viewerOfRole(viewer.Staff, viewer.ViaMCP), mk())
	require.NoError(t, err)
	doorJSON, err := json.Marshal(door)
	require.NoError(t, err)

	c := openMCP(t, h, h.apiKey)
	defer c.closeBody()
	out := c.call(t, "create_follow_up", map[string]any{"ticket_id": mk().ID.String()})
	require.NotContains(t, out, `"isError":true`, out)

	// and the ticket is the one routing left, read back
	require.Contains(t, string(rest), `"assignee_group_id"`)

	// the three agree on every key (the values are compared with the volatile
	// ones taken out)
	keys := func(raw string) []string {
		var m map[string]json.RawMessage
		require.NoError(t, json.Unmarshal([]byte(raw), &m), raw)
		return rawKeys(m)
	}
	mcpText, isErr := mcpToolText(t, out)
	require.False(t, isErr, out)
	require.ElementsMatch(t, keys(string(rest)), keys(string(doorJSON)), "REST and the door")
	require.ElementsMatch(t, keys(string(rest)), keys(mcpText), "REST and MCP")
	require.Equal(t, norm(string(rest)), norm(string(doorJSON)), "REST and the door, value for value")
	require.Equal(t, norm(string(rest)), norm(mcpText), "REST and MCP, value for value")

	// the channel is how each came in
	chOf := func(raw string) string {
		var m struct {
			C string `json:"source_channel"`
		}
		require.NoError(t, json.Unmarshal([]byte(raw), &m))
		return m.C
	}
	require.Equal(t, "api", chOf(string(rest)))
	require.Equal(t, "mcp", chOf(string(doorJSON)))
	require.Equal(t, "mcp", chOf(mcpText))

	// and the ticket is the one routing left, whichever way it was asked for: the
	// service returns it routed, so the door reads nothing back
	require.Contains(t, string(doorJSON), `"assignee_group_id"`)
	require.Contains(t, mcpText, `"assignee_group_id"`)
}

// The requester's leg of the same: what REST answers the requester and what the
// door answers a Requester viewer that came by MCP are the same ticket, and each
// is stored as arrived by its own way (the requester's answer has no channel on
// it: it is not on their list).
func TestFollowUp_DoorSameForRESTAndMCP_Requester(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	routeEverythingTo(t, h)

	norm := func(s string) string {
		return strings.TrimSpace(strings.ReplaceAll(volatileFollowUp.ReplaceAllString(s, ""), ",}", "}"))
	}
	restRes := h.doAsUser(t, http.MethodPost, "/api/v1/tickets/"+reporterClosedTicket(t, h).ID.String()+"/follow-up", nil)
	rest := readAll(t, restRes)
	require.Equal(t, http.StatusCreated, restRes.StatusCode, string(rest))

	rv, err := h.srv.ViewerOf(ctx, actorOf(user.RoleUser, h.userID))
	require.NoError(t, err)
	require.Equal(t, viewer.Requester, rv.Kind)
	rv.Via, rv.Machine = viewer.ViaMCP, true
	door, err := h.srv.CreateFollowUp(ctx, rv, reporterClosedTicket(t, h))
	require.NoError(t, err)
	doorJSON, err := json.Marshal(door)
	require.NoError(t, err)

	require.ElementsMatch(t, rawKeys(keysOfBody(t, rest)), rawKeys(keysOfBody(t, doorJSON)), "REST and the door")
	require.NotContains(t, keysOfBody(t, doorJSON), "source_channel")
	require.Equal(t, norm(string(rest)), norm(string(doorJSON)), "REST and the door, value for value")

	channelOf := func(raw []byte) ticket.SourceChannel {
		var m struct {
			ID uuid.UUID `json:"id"`
		}
		require.NoError(t, json.Unmarshal(raw, &m))
		tk, err := h.ticketSvc.GetByID(ctx, m.ID)
		require.NoError(t, err)
		return tk.SourceChannel
	}
	require.Equal(t, ticket.ChannelWeb, channelOf(rest))
	require.Equal(t, ticket.ChannelMCP, channelOf(doorJSON))
}

// The follow-up door's refusals are the handler's, word for word: a requester's
// own closed ticket opens a follow-up (once), another's is refused, and a
// ticket that is not closed is the state refusal.
func TestFollowUp_DoorRefusalsAndRequesterBranch(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	// Not the default priority, so the branch is told apart by what it copies: a
	// requester's follow-up takes the create defaults (medium), a staff member's
	// copies the original's.
	high := func() ticket.Ticket {
		tk, err := h.ticketSvc.Create(ctx, ticket.CreateInput{DescriptionFormat: ticket.TextFormatPlain, SourceChannel: ticket.ChannelWeb,
			Subject: "Laptop will not boot", Description: "black screen", CategoryID: h.catID, Priority: ticket.PriorityHigh,
			ReporterUserID: &h.userID})
		require.NoError(t, err)
		require.NoError(t, h.ticketSvc.Close(ctx, tk.ID, ticket.Actor{UserID: &h.adminID, Role: user.RoleAdmin}))
		return tk
	}
	closed := high()
	path := "/api/v1/tickets/" + closed.ID.String() + "/follow-up"

	res := h.doAsUser(t, http.MethodPost, path, nil)
	b := readAll(t, res)
	require.Equal(t, http.StatusCreated, res.StatusCode, string(b))
	var got struct {
		ID       string `json:"id"`
		Priority string `json:"priority"`
	}
	require.NoError(t, json.Unmarshal(b, &got))
	require.Equal(t, "medium", got.Priority, "the requester's branch: the create's default, not the original's")
	require.NotContains(t, keysOfBody(t, b), "source_channel", "a requester's answer is the allowed list")

	res = h.do(t, http.MethodPost, "/api/v1/tickets/"+high().ID.String()+"/follow-up", nil)
	b = readAll(t, res)
	require.Equal(t, http.StatusCreated, res.StatusCode, string(b))
	require.NoError(t, json.Unmarshal(b, &got))
	require.Equal(t, "high", got.Priority, "the staff branch copies the original's")

	res = h.doAsUser(t, http.MethodPost, path, nil)
	b = readAll(t, res)
	require.Equal(t, http.StatusConflict, res.StatusCode, string(b))
	require.Equal(t, "follow_up_exists", errCode(t, b))

	open := openTicketOf(t, h)
	res = h.doAsUser(t, http.MethodPost, "/api/v1/tickets/"+open.ID.String()+"/follow-up", nil)
	b = readAll(t, res)
	require.Equal(t, http.StatusConflict, res.StatusCode, string(b))
	require.Equal(t, "ticket_not_closed", errCode(t, b))

	// a credential with no person behind it
	_, err := h.srv.CreateFollowUp(ctx, viewer.Viewer{Kind: viewer.Staff, Via: viewer.ViaAPI, Machine: true}, closed)
	require.ErrorIs(t, err, server.ErrNoUserIdentity)
	// the object check is first: a viewer that cannot open the ticket learns nothing
	_, err = h.srv.CreateFollowUp(ctx, viewer.Viewer{Kind: viewer.Anonymous, UserID: h.userID}, closed)
	require.ErrorIs(t, err, ticket.ErrNotFound)
}

// A copy recipient may not follow up the ticket it is copied on, and the door
// answers it "not found" (the object check), the same as before the capability
// table read the copy's own column. The table says Refused for the copy; the
// door's order keeps the answer a 404 and not a 403.
func TestCreateFollowUp_ACopyIsNotFound(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	require.NoError(t, h.adminSvc.SetBool(ctx, admin.KeyTicketCCEnabled, true))
	closed := ticketFor(t, h, "Copied requester", h.staffID)
	require.NoError(t, h.ticketSvc.Close(ctx, closed.ID, ticket.Actor{UserID: &h.adminID, Role: user.RoleAdmin}))
	_, err := h.ticketStore.InsertCC(ctx, ticketstore.CC{
		ID: uuid.New(), TicketID: closed.ID, Email: "copied-requester@example.test",
		UserID:  uuid.NullUUID{UUID: h.userID, Valid: true},
		AddedBy: "requester", CanReply: true,
	})
	require.NoError(t, err)

	v := viewer.Viewer{Kind: viewer.Requester, UserID: h.userID, CopyReach: viewer.CopyReachAll}
	acc, err := h.ticketSvc.Access(ctx, v, closed)
	require.NoError(t, err)
	require.Equal(t, capability.CC, acc.Persona, "the viewer reaches the ticket as a copy")
	cp := h.ticketSvc.CopyViewer(ctx, v, acc)
	require.NotNil(t, cp.CC)

	_, err = h.srv.CreateFollowUp(ctx, cp, closed)
	require.ErrorIs(t, err, ticket.ErrNotFound)
	links, err := h.ticketSvc.ListLinks(ctx, closed.ID)
	require.NoError(t, err)
	require.Empty(t, links, "no follow-up was made")
}

// A requester's follow-up of a ticket whose category was retired is the 400 the
// handler always answered, from the door.
func TestFollowUp_ValidationIs400(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	closed := reporterClosedTicket(t, h)
	cat, err := h.categorySvc.GetCategory(ctx, h.catID)
	require.NoError(t, err)
	cat.Active = false
	require.NoError(t, h.categorySvc.UpdateCategory(ctx, cat, nil))

	res := h.doAsUser(t, http.MethodPost, "/api/v1/tickets/"+closed.ID.String()+"/follow-up", nil)
	b := readAll(t, res)
	require.Equal(t, http.StatusBadRequest, res.StatusCode, string(b))
	require.Equal(t, "bad_request", errCode(t, b))
}

// GET /tickets/{id} is the view door: the ticket with what the viewer may see
// around it, cut to the allowed list for a requester. With a thread (what MCP's
// get_ticket asks) the door adds the conversation, the links and the held
// custom field values, each shaped for the viewer.
func TestTicketView_DoorShapesForTheViewer(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	tk := openTicketOf(t, h)
	staff := ticket.Actor{UserID: &h.staffID, Role: "staff"}
	_, err := h.ticketSvc.AddReply(ctx, ticket.ReplyInput{
		TicketID:             tk.ID,
		Body:                 "public",
		Format:               ticket.TextFormatPlain,
		Actor:                staff,
		ReopenWindowDays:     7,
		ReopenTargetStatusID: uuid.New(),
	})
	require.NoError(t, err)
	_, err = h.ticketSvc.AddReply(ctx, ticket.ReplyInput{
		TicketID:             tk.ID,
		Body:                 "internal",
		Format:               ticket.TextFormatPlain,
		Internal:             true,
		Actor:                staff,
		ReopenWindowDays:     7,
		ReopenTargetStatusID: uuid.New(),
	})
	require.NoError(t, err)
	other := openTicketOf(t, h)
	err = addLinkAs(h.ticketSvc, ctx, tk.ID, other.ID, ticket.LinkRelatedTo, staff)
	require.NoError(t, err)
	tk, err = h.ticketSvc.GetByID(ctx, tk.ID)
	require.NoError(t, err)

	view := func(v viewer.Viewer, thread bool) map[string]json.RawMessage {
		out, err := h.srv.TicketView(ctx, v, tk, thread)
		require.NoError(t, err)
		b, err := json.Marshal(out)
		require.NoError(t, err)
		return keysOfBody(t, b)
	}
	repliesIn := func(m map[string]json.RawMessage) []map[string]json.RawMessage {
		var rs []map[string]json.RawMessage
		require.NoError(t, json.Unmarshal(m["replies"], &rs))
		return rs
	}

	// no thread: neither a conversation nor links, for anybody
	for _, v := range []viewer.Viewer{h.viewerOfRole(viewer.Staff, viewer.ViaWeb), h.viewerOfRole(viewer.Requester, viewer.ViaWeb)} {
		m := view(v, false)
		require.NotContains(t, m, "replies", v.Kind.String())
		require.NotContains(t, m, "links", v.Kind.String())
	}

	// staff: the staff view, with the whole thread and the links
	sm := view(h.viewerOfRole(viewer.Staff, viewer.ViaMCP), true)
	require.Contains(t, sm, "can_reopen")
	require.Contains(t, sm, "requester")
	require.Len(t, repliesIn(sm), 2, "staff see the internal note")
	require.Contains(t, sm, "links")
	require.Contains(t, sm, "reporter_user_id")

	// staff in scope see only the links whose other end they may open
	scoped := h.viewerOfRole(viewer.Staff, viewer.ViaMCP)
	scoped.Scope = viewer.Scope{Enforced: true}
	require.NotContains(t, view(scoped, true), "links", "the other end is out of their scope")

	// requester: the allowed list, the public thread in the requester's keys, no links
	rm := view(h.viewerOfRole(viewer.Requester, viewer.ViaMCP), true)
	require.NotContains(t, rm, "reporter_user_id")
	require.NotContains(t, rm, "requester")
	require.NotContains(t, rm, "links", "links are staff data")
	rs := repliesIn(rm)
	require.Len(t, rs, 1, "no internal note")
	require.ElementsMatch(t, []string{"id", "body", "body_format", "created_at", "author_name", "copy_recipient"}, rawKeys(rs[0]))
}

// The reply and follow-up doors take the ticket their caller resolved and
// authorised, and still refuse one the viewer may not open: the gate in front of
// REST and MCP is not the only thing that says so. Without the refusal a scoped
// staff member could reply into any ticket, and open a follow-up of any closed one
// and read its subject and description off the answer.
func TestDoors_RefuseATicketTheViewerMayNotOpen(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	open, closed := openTicketOf(t, h), reporterClosedTicket(t, h)

	scoped := h.viewerOfRole(viewer.Staff, viewer.ViaMCP)
	scoped.Scope = viewer.Scope{Enforced: true} // no group, no rule: nothing is theirs
	allTickets := func() int {
		all, err := h.ticketSvc.ListFiltered(ctx, ticket.Filter{Visibility: ticket.VisibilityAll, Limit: 200})
		require.NoError(t, err)
		return len(all)
	}
	before := allTickets()

	t.Run("reply", func(t *testing.T) {
		_, err := h.srv.AddReply(ctx, scoped, open, ticket.ReplyRequest{Body: "x", Format: ticket.TextFormatPlain, Internal: true})
		require.ErrorIs(t, err, ticket.ErrNotFound)
		require.EqualError(t, err, ticketstore.TicketNotFoundError(open.ID.String()).Error(), "the gate's own words")
		require.Empty(t, repliesOf(t, h, open.ID))
	})
	t.Run("follow-up", func(t *testing.T) {
		out, err := h.srv.CreateFollowUp(ctx, scoped, closed)
		require.ErrorIs(t, err, ticket.ErrNotFound)
		require.Nil(t, out, "nothing of the original is read off the answer")
		require.Equal(t, before, allTickets(), "no ticket was opened")
	})

	// the control: a scope that covers the ticket is let through, by the same doors
	inScope := scoped
	inScope.Scope = viewer.Scope{Enforced: true, Scopes: []viewer.ScopeRule{{CategoryID: h.catID}}}
	t.Run("in scope: both go through", func(t *testing.T) {
		_, err := h.srv.AddReply(ctx, inScope, open, ticket.ReplyRequest{Body: "x", Format: ticket.TextFormatPlain})
		require.NoError(t, err)
		_, err = h.srv.CreateFollowUp(ctx, inScope, closed)
		require.NoError(t, err)
	})
}

// A staff member who reaches a ticket only as a copy is a copy at the door even
// when the caller hands over a viewer nothing has shaped (CopyViewer not run).
// The door reads the copy row itself, so a surface that forgets the shaping gets
// the copy's refusals and writes the copy's reply, never a staff note.
func TestDoors_ACopyReachedUnshapedIsStillACopy(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	tk := copiedStaffTicket(t, h)
	unshaped := h.viewerOfRole(viewer.Staff, viewer.ViaMCP)
	unshaped.Scope = viewer.Scope{Enforced: true}
	unshaped.CopyReach = viewer.CopyReachAll

	t.Run("an internal note is refused and nothing is written", func(t *testing.T) {
		_, err := h.srv.AddReply(ctx, unshaped, tk, ticket.ReplyRequest{Body: "PROBE-NOTE", Format: ticket.TextFormatPlain, Internal: true})
		require.ErrorIs(t, err, capability.ErrForbidden)
		require.Empty(t, repliesOf(t, h, tk.ID), "nothing was written")
	})
	t.Run("a public reply is written by the copy", func(t *testing.T) {
		_, err := h.srv.AddReply(ctx, unshaped, tk, ticket.ReplyRequest{Body: "hello", Format: ticket.TextFormatPlain})
		require.NoError(t, err)
		rs := repliesOf(t, h, tk.ID)
		require.Len(t, rs, 1)
		require.True(t, rs[0].ByCC, "the reply is on the copy's side")
		require.NotNil(t, rs[0].CCID, "the reply names the copy row")
		require.False(t, rs[0].Internal)
	})
}

// A guest link has its own routes (/guest/replies, /guest/follow-up) and is not a
// caller of these doors. A Guest viewer that reaches one is told the ticket is not
// there for it, and not that its credential lacks a user: it has no ticket here
// whoever it is.
func TestDoors_AGuestViewerIsNotToldItHasNoUserIdentity(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	gt, _ := seedGuestTicket(t, h)
	closedGuest, _ := seedGuestTicketFor(t, h, "closed-guest@test.local")
	closeGuestTicket(t, h, closedGuest)
	guestOf := func(id uuid.UUID) viewer.Viewer {
		return viewer.Viewer{Kind: viewer.Guest, Via: viewer.ViaGuest, GuestTicketID: id}
	}

	_, err := h.srv.AddReply(ctx, guestOf(gt.ID), gt, ticket.ReplyRequest{Body: "hello", Format: ticket.TextFormatPlain})
	require.ErrorIs(t, err, ticket.ErrNotFound)
	require.NotContains(t, err.Error(), "identity")
	require.Empty(t, repliesOf(t, h, gt.ID), "nothing was written")

	_, err = h.srv.CreateFollowUp(ctx, guestOf(closedGuest.ID), closedGuest)
	require.ErrorIs(t, err, ticket.ErrNotFound)
	require.NotContains(t, err.Error(), "identity")
}

// A reply is written by somebody: a credential with no person behind it is told so
// once it has said something worth writing, and a reply with nothing to say is
// still a 400 for it, so what it learns does not depend on what it sent.
func TestAddReply_DoorIdentityStep(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	tk := openTicketOf(t, h)
	nobody := viewer.Viewer{Kind: viewer.Staff, Via: viewer.ViaAPI, Machine: true} // a key with no account

	_, err := h.srv.AddReply(ctx, nobody, tk, ticket.ReplyRequest{Body: "hello", Format: ticket.TextFormatPlain})
	require.ErrorIs(t, err, server.ErrNoUserIdentity)

	_, err = h.srv.AddReply(ctx, nobody, tk, ticket.ReplyRequest{Body: "  ", Format: ticket.TextFormatPlain})
	require.ErrorIs(t, err, ticket.ErrValidation)
	require.EqualError(t, err, "body is required")
	require.NotErrorIs(t, err, server.ErrNoUserIdentity)

	require.Empty(t, repliesOf(t, h, tk.ID), "nothing was written")
}
