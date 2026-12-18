package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sort"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/ticketstore"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// The copy routes of a ticket and of a guest link (WP-11, design §4). Each
// caller is answered in the shape its persona may see; a machine credential is
// refused on every write; a requester may not set the "Can reply" box; and
// with copy recipients off, a signed-in caller is told so in words.

// ccReply is one answer of the copy routes: its status, its raw body and the
// decoded body.
type ccReply struct {
	status int
	raw    []byte
	v      map[string]any
}

func ccRead(t *testing.T, res *http.Response) ccReply {
	t.Helper()
	b, err := io.ReadAll(res.Body)
	require.NoError(t, err)
	res.Body.Close()
	var v map[string]any
	if len(b) > 0 {
		require.NoError(t, json.Unmarshal(b, &v), string(b))
	}
	return ccReply{status: res.StatusCode, raw: b, v: v}
}

// ccRowList is the list in a copy answer.
func ccRowList(t *testing.T, v map[string]any) []map[string]any {
	t.Helper()
	raw, ok := v["ccs"].([]any)
	require.True(t, ok, "no ccs list in %v", v)
	out := make([]map[string]any, 0, len(raw))
	for _, r := range raw {
		out = append(out, r.(map[string]any))
	}
	return out
}

// ccRowFor is the row of one address in a list.
func ccRowFor(t *testing.T, rows []map[string]any, email string) map[string]any {
	t.Helper()
	for _, r := range rows {
		if r["email"] == email {
			return r
		}
	}
	require.Failf(t, "no row for the address", "%s in %v", email, rows)
	return nil
}

// ccKeysOf is the sorted keys of one JSON object: the shape a test pins.
func ccKeysOf(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// ccErrCode is the error code an answer carries.
func ccErrCode(v map[string]any) string {
	e, _ := v["error"].(map[string]any)
	code, _ := e["code"].(string)
	return code
}

// ccErrMessage is the words an answer carries.
func ccErrMessage(v map[string]any) string {
	e, _ := v["error"].(map[string]any)
	msg, _ := e["message"].(string)
	return msg
}

// The keys of each answer, sorted as ccKeysOf sorts them.
const (
	requesterShape = "added_by,email,id,removable"
	staffShape     = "access,added_by,added_by_user_id,can_reply,created_at,email,id,staff_grant"
	copyShape      = "access,email,id,self"
)

// ccsPathOf is the copy list of a ticket.
func ccsPathOf(id uuid.UUID) string { return "/api/v1/tickets/" + id.String() + "/ccs" }

func TestCCRoutes_Shapes(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	setTicketCC(t, h, true)
	setGuestPosition(t, h, posCopyOnly)
	tk := ticketFor(t, h, "Account ticket", h.userID)
	path := ccsPathOf(tk.ID)

	// The requester adds an address and is answered in the requester's shape:
	// no tier, no account, and removable on the rows they added.
	res := ccRead(t, h.doAsUser(t, http.MethodPost, path, map[string]any{"emails": []string{"requester-copy@test.local"}}))
	require.Equal(t, http.StatusOK, res.status, string(res.raw))
	rows := ccRowList(t, res.v)
	require.Len(t, rows, 1)
	require.Equal(t, requesterShape, ccJoinKeys(ccKeysOf(rows[0])), "the requester's shape")
	require.Equal(t, "requester", rows[0]["added_by"])
	require.Equal(t, true, rows[0]["removable"])
	require.EqualValues(t, 1, res.v["total"])

	// Staff add an address with the box unticked (a read-only copy) and the
	// staff member's own address, which is an account. Staff see the tier, the
	// two flags and the staff row's identity.
	staff := verifiedSession(t, h, h.staffID, user.RoleStaff)
	staffUser, err := h.userSvc.GetByID(t.Context(), h.staffID)
	require.NoError(t, err)
	sres, sb := staff.send(t, http.MethodPost, path, map[string]any{"emails": []string{"staff-copy@test.local", staffUser.Email}})
	require.Equal(t, http.StatusOK, sres.StatusCode, string(sb))
	var sv map[string]any
	require.NoError(t, json.Unmarshal(sb, &sv))
	srows := ccRowList(t, sv)
	require.Len(t, srows, 3)
	readOnly := ccRowFor(t, srows, "staff-copy@test.local")
	require.Equal(t, staffShape, ccJoinKeys(ccKeysOf(readOnly)), "the staff shape of an email-only row")
	require.Equal(t, "read", readOnly["access"])
	require.Equal(t, false, readOnly["can_reply"])
	require.Equal(t, true, readOnly["staff_grant"])
	require.NotContains(t, readOnly, "removable", "the requester's flag is not a staff row's")

	// A machine credential reads the same list, and no account state with it.
	mres := ccRead(t, h.do(t, http.MethodGet, path, nil))
	require.Equal(t, http.StatusOK, mres.status, string(mres.raw))
	linked := ccRowFor(t, ccRowList(t, mres.v), staffUser.Email)
	require.NotContains(t, linked, "account", "a machine credential gets no account state")
	require.Equal(t, "reply_notes", linked["access"], "a linked staff copy reads internal notes")

	// The session sees the account of the linked row.
	sget, sgb := staff.send(t, http.MethodGet, path, nil)
	require.Equal(t, http.StatusOK, sget.StatusCode, string(sgb))
	var gv map[string]any
	require.NoError(t, json.Unmarshal(sgb, &gv))
	acc, ok := ccRowFor(t, ccRowList(t, gv), staffUser.Email)["account"].(map[string]any)
	require.True(t, ok, "a staff session is shown the account of a linked copy")
	require.ElementsMatch(t, []string{"display_name", "role", "state"}, ccKeysOf(acc))
	require.Equal(t, "staff", acc["role"])

	// The requester's list is the requester's shape for every row, the staff
	// rows included: whether a staff copy reads internal notes is staff
	// information.
	rget := ccRead(t, h.doAsUser(t, http.MethodGet, path, nil))
	require.Equal(t, http.StatusOK, rget.status, string(rget.raw))
	for _, r := range ccRowList(t, rget.v) {
		require.Equal(t, requesterShape, ccJoinKeys(ccKeysOf(r)), "the requester's shape for every row")
	}
}

// ccJoinKeys is a key list as one comparable string.
func ccJoinKeys(keys []string) string {
	out := ""
	for i, k := range keys {
		if i > 0 {
			out += ","
		}
		out += k
	}
	return out
}

func TestCCRoutes_MachineIsSessionRequired(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	setTicketCC(t, h, true)
	setGuestPosition(t, h, posCopyOnly)
	tk := ticketFor(t, h, "Account ticket", h.userID)
	path := ccsPathOf(tk.ID)

	add := ccRead(t, h.do(t, http.MethodPost, path, map[string]any{"emails": []string{"copied@test.local"}}))
	require.Equal(t, http.StatusForbidden, add.status, string(add.raw))
	require.Equal(t, "session_required", ccErrCode(add.v))

	remove := ccRead(t, h.do(t, http.MethodDelete, path+"/"+uuid.New().String(), nil))
	require.Equal(t, http.StatusForbidden, remove.status, string(remove.raw))
	require.Equal(t, "session_required", ccErrCode(remove.v))

	// Reading is the one machine route: tickets:read is enough.
	read := ccRead(t, h.do(t, http.MethodGet, path, nil))
	require.Equal(t, http.StatusOK, read.status, string(read.raw))
}

func TestCCRoutes_OffIs403WithWords(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	setTicketCC(t, h, false)
	setGuestPosition(t, h, posCopyOnly)
	tk := ticketFor(t, h, "Account ticket", h.userID)
	path := ccsPathOf(tk.ID)

	const words = "copy recipients are turned off on this help desk"
	add := ccRead(t, h.doAsUser(t, http.MethodPost, path, map[string]any{"emails": []string{"copied@test.local"}}))
	require.Equal(t, http.StatusForbidden, add.status, string(add.raw))
	require.Equal(t, "forbidden", ccErrCode(add.v))
	require.Equal(t, words, ccErrMessage(add.v))

	read := ccRead(t, h.doAsUser(t, http.MethodGet, path, nil))
	require.Equal(t, http.StatusForbidden, read.status, string(read.raw))
	require.Equal(t, words, ccErrMessage(read.v))

	// Staff still read the list while the switch is off.
	staff := verifiedSession(t, h, h.staffID, user.RoleStaff)
	sres, sb := staff.send(t, http.MethodGet, path, nil)
	require.Equal(t, http.StatusOK, sres.StatusCode, string(sb))
}

// S6, the owner's ruling: in the guest position Off (no guest submission and no
// guest copies) a requester cannot copy at all, on the add or on create, and is
// refused in the words of copy recipients being off, whatever the address: one
// with an account and one without get the same answer, so nothing about
// accounts can be learned. Staff copy in every position.
func TestCCRoutes_OffClosesCopiesToRequestersOnly(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	setTicketCC(t, h, true)
	setGuestPosition(t, h, posOff)
	tk := ticketFor(t, h, "Account ticket", h.userID)
	path := ccsPathOf(tk.ID)
	ctx := context.Background()
	const words = "copy recipients are turned off on this help desk"
	staffU, err := h.userSvc.GetByID(ctx, h.staffID)
	require.NoError(t, err)

	noAccount := ccRead(t, h.doAsUser(t, http.MethodPost, path, map[string]any{"emails": []string{"nobody@test.local"}}))
	withAccount := ccRead(t, h.doAsUser(t, http.MethodPost, path, map[string]any{"emails": []string{staffU.Email}}))
	for _, got := range []ccReply{noAccount, withAccount} {
		require.Equal(t, http.StatusForbidden, got.status, string(got.raw))
		require.Equal(t, "forbidden", ccErrCode(got.v))
		require.Equal(t, words, ccErrMessage(got.v))
	}
	require.Equal(t, string(noAccount.raw), string(withAccount.raw), "an address with an account is answered as one without")

	created := ccRead(t, h.doAsUser(t, http.MethodPost, "/api/v1/tickets", map[string]any{
		"subject": "Printer jammed", "description": "again", "category_id": h.catID,
		"cc": []string{"copied@test.local"},
	}))
	require.Equal(t, http.StatusForbidden, created.status, string(created.raw))
	require.Equal(t, words, ccErrMessage(created.v))

	staff := verifiedSession(t, h, h.staffID, user.RoleStaff)
	sres, sb := staff.send(t, http.MethodPost, path, map[string]any{"emails": []string{staffU.Email}})
	require.Equal(t, http.StatusOK, sres.StatusCode, string(sb))
}

func TestCCRoutes_CanReplyIsStaffOnly(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	setTicketCC(t, h, true)
	setGuestPosition(t, h, posCopyOnly)
	tk := ticketFor(t, h, "Account ticket", h.userID)
	path := ccsPathOf(tk.ID)

	// A requester who sends the box is refused, whatever its value.
	for _, v := range []bool{true, false} {
		res := ccRead(t, h.doAsUser(t, http.MethodPost, path, map[string]any{"emails": []string{"copied@test.local"}, "can_reply": v}))
		require.Equal(t, http.StatusBadRequest, res.status, string(res.raw))
		require.Equal(t, "bad_request", ccErrCode(res.v))
		require.Equal(t, "can_reply is set by staff only", ccErrMessage(res.v))
	}

	// Staff with the box ticked get a copy that can reply.
	staff := verifiedSession(t, h, h.staffID, user.RoleStaff)
	sres, sb := staff.send(t, http.MethodPost, path, map[string]any{"emails": []string{"box@test.local"}, "can_reply": true})
	require.Equal(t, http.StatusOK, sres.StatusCode, string(sb))
	var sv map[string]any
	require.NoError(t, json.Unmarshal(sb, &sv))
	row := ccRowFor(t, ccRowList(t, sv), "box@test.local")
	require.Equal(t, true, row["can_reply"])
	require.Equal(t, "reply", row["access"])
}

// A copy's own link, and the guest's, on a guest's ticket. The copy routes are
// the guest's own: a guest adds, lists and removes the rows it added; a copy's
// link lists only itself, and changes only itself.

func TestGuestCCs_OwnLinkAddsListsAndRemoves(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	setGuestPosition(t, h, posSubmission)
	setTicketCC(t, h, true)
	_, own := guestOwnedTicket(t, h)

	add := ccRead(t, h.doGuest(t, http.MethodPost, "/api/v1/guest/ccs", own, map[string]any{"emails": []string{"copied@test.local"}}))
	require.Equal(t, http.StatusOK, add.status, string(add.raw))
	rows := ccRowList(t, add.v)
	require.Len(t, rows, 1)
	require.Equal(t, requesterShape, ccJoinKeys(ccKeysOf(rows[0])))
	require.Equal(t, "requester", rows[0]["added_by"])
	require.Equal(t, true, rows[0]["removable"])
	id, ok := rows[0]["id"].(string)
	require.True(t, ok)

	list := ccRead(t, h.doGuest(t, http.MethodGet, "/api/v1/guest/ccs", own, nil))
	require.Equal(t, http.StatusOK, list.status, string(list.raw))
	require.Len(t, ccRowList(t, list.v), 1)

	del := h.doGuest(t, http.MethodDelete, "/api/v1/guest/ccs/"+id, own, nil)
	del.Body.Close()
	require.Equal(t, http.StatusNoContent, del.StatusCode)

	after := ccRead(t, h.doGuest(t, http.MethodGet, "/api/v1/guest/ccs", own, nil))
	require.Empty(t, ccRowList(t, after.v), "the removed copy is gone")
	require.EqualValues(t, 0, after.v["total"])
}

func TestGuestCCs_CCLinkSeesItselfAndChangesNothingElse(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	setGuestPosition(t, h, posSubmission)
	setTicketCC(t, h, true)
	tk, _ := guestOwnedTicket(t, h)
	mineID, mine := ccLinkOn(t, h, tk.ID, "copied@test.local")
	otherID, _ := ccLinkOn(t, h, tk.ID, "other@test.local")

	list := ccRead(t, h.doGuest(t, http.MethodGet, "/api/v1/guest/ccs", mine, nil))
	require.Equal(t, http.StatusOK, list.status, string(list.raw))
	rows := ccRowList(t, list.v)
	require.Len(t, rows, 1, "a copy sees its own row only")
	require.Equal(t, copyShape, ccJoinKeys(ccKeysOf(rows[0])), "the copy's shape")
	require.Equal(t, true, rows[0]["self"])
	require.Equal(t, mineID.String(), rows[0]["id"])
	require.EqualValues(t, 1, list.v["total"], "the count does not give away the other copies")

	// A copy may not add, and may not remove another copy: both are the
	// generic 404, the answer a copy's link gets for anything it may not do.
	add := ccRead(t, h.doGuest(t, http.MethodPost, "/api/v1/guest/ccs", mine, map[string]any{"emails": []string{"x@test.local"}}))
	require.Equal(t, http.StatusNotFound, add.status, string(add.raw))
	other := ccRead(t, h.doGuest(t, http.MethodDelete, "/api/v1/guest/ccs/"+otherID.String(), mine, nil))
	require.Equal(t, http.StatusNotFound, other.status, string(other.raw))
	missing := ccRead(t, h.doGuest(t, http.MethodDelete, "/api/v1/guest/ccs/"+uuid.New().String(), mine, nil))
	require.Equal(t, string(missing.raw), string(other.raw), "another copy's row is the same answer as no row")

	// A copy removes itself.
	self := h.doGuest(t, http.MethodDelete, "/api/v1/guest/ccs/"+mineID.String(), mine, nil)
	self.Body.Close()
	require.Equal(t, http.StatusNoContent, self.StatusCode)
}

// TestGuestRemoveCC_AnotherTicketsRowIsTheSame404 pins M2: a guest's link names
// its ticket and nothing else, so a row id that belongs to another ticket is
// answered exactly as a row id that belongs to nothing.
func TestGuestRemoveCC_AnotherTicketsRowIsTheSame404(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	setGuestPosition(t, h, posSubmission)
	setTicketCC(t, h, true)
	mine, own := guestOwnedTicket(t, h)
	theirs, _ := guestOwnedTicket(t, h)
	rowOnTheirs, _ := ccLinkOn(t, h, theirs.ID, "copied@test.local")

	// The guest's own row on its own ticket is removed: the route answers, so
	// the two 404s below are the answer to the row, not to a missing route.
	rowOnMine, _ := ccLinkOn(t, h, mine.ID, "mine@test.local")
	own204 := h.doGuest(t, http.MethodDelete, "/api/v1/guest/ccs/"+rowOnMine.String(), own, nil)
	own204.Body.Close()
	require.Equal(t, http.StatusNoContent, own204.StatusCode)

	cross := ccRead(t, h.doGuest(t, http.MethodDelete, "/api/v1/guest/ccs/"+rowOnTheirs.String(), own, nil))
	missing := ccRead(t, h.doGuest(t, http.MethodDelete, "/api/v1/guest/ccs/"+uuid.New().String(), own, nil))
	require.Equal(t, http.StatusNotFound, cross.status, string(cross.raw))
	require.Equal(t, http.StatusNotFound, missing.status, string(missing.raw))
	require.Equal(t, string(missing.raw), string(cross.raw), "another ticket's row answers the same as no row")
}

// TestGuestRemoveCC_AStaffRowOnTheSameTicketIsTheSame404 pins S12: a guest's
// own link may not remove a row staff added, even on its own ticket. The
// refusal is the generic 404, byte-identical to a row that does not exist, and
// not a 403 that tells the guest the row is there.
func TestGuestRemoveCC_AStaffRowOnTheSameTicketIsTheSame404(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	setGuestPosition(t, h, posSubmission)
	setTicketCC(t, h, true)
	mine, own := guestOwnedTicket(t, h)
	staffRow := uuid.New()
	_, err := h.ticketStore.InsertCC(context.Background(), ticketstore.CC{
		ID: staffRow, TicketID: mine.ID, Email: "staffed@test.local",
		AddedBy: "staff", CanReply: false, StaffGrant: true})
	require.NoError(t, err)

	staff := ccRead(t, h.doGuest(t, http.MethodDelete, "/api/v1/guest/ccs/"+staffRow.String(), own, nil))
	missing := ccRead(t, h.doGuest(t, http.MethodDelete, "/api/v1/guest/ccs/"+uuid.New().String(), own, nil))
	require.Equal(t, http.StatusNotFound, staff.status, string(staff.raw))
	require.Equal(t, string(missing.raw), string(staff.raw), "a staff row on this ticket answers the same as no row")
}

// A requester files a ticket with copies (route #cc): the copies are the
// requester's, and with copy recipients off the create is refused in words
// before anything is read.
func TestCreateTicket_CopiesAreTheRequestersAndOffIs403(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	setTicketCC(t, h, true)
	setGuestPosition(t, h, posCopyOnly)
	body := map[string]any{
		"subject": "Printer jammed", "description": "again", "category_id": h.catID,
		"cc": []string{"copied@test.local"},
	}

	created := ccRead(t, h.doAsUser(t, http.MethodPost, "/api/v1/tickets", body))
	require.Equal(t, http.StatusCreated, created.status, string(created.raw))
	id, ok := created.v["id"].(string)
	require.True(t, ok, "the created ticket carries its id: %s", created.raw)
	list := ccRead(t, h.doAsUser(t, http.MethodGet, ccsPathOf(uuid.MustParse(id)), nil))
	require.Equal(t, http.StatusOK, list.status, string(list.raw))
	rows := ccRowList(t, list.v)
	require.Len(t, rows, 1)
	require.Equal(t, "requester", rows[0]["added_by"], "a requester's copy at creation is the requester's")
	require.Equal(t, true, rows[0]["removable"])

	setTicketCC(t, h, false)
	refused := ccRead(t, h.doAsUser(t, http.MethodPost, "/api/v1/tickets", body))
	require.Equal(t, http.StatusForbidden, refused.status, string(refused.raw))
	require.Equal(t, "forbidden", ccErrCode(refused.v))
	require.Equal(t, "copy recipients are turned off on this help desk", ccErrMessage(refused.v))
}

// A machine credential may not copy a ticket on create, by REST: cc and
// cc_can_reply are answered session_required, the same answer the copy routes
// give it. The ticket is not filed.
func TestCreateTicket_MachineCopiesAreSessionRequired(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	setTicketCC(t, h, true)
	setGuestPosition(t, h, posCopyOnly)
	base := func() map[string]any {
		return map[string]any{"subject": "Printer jammed", "description": "again", "category_id": h.catID}
	}
	withCC := base()
	withCC["cc"] = []string{"copied@test.local"}
	withBox := base()
	withBox["cc"] = []string{"copied@test.local"}
	withBox["cc_can_reply"] = true

	for name, body := range map[string]map[string]any{"cc": withCC, "cc_can_reply": withBox} {
		res := ccRead(t, h.do(t, http.MethodPost, "/api/v1/tickets", body))
		require.Equal(t, http.StatusForbidden, res.status, "%s: %s", name, res.raw)
		require.Equal(t, "session_required", ccErrCode(res.v), name)
	}
	// Nothing was filed: the staff list holds no ticket of this subject.
	admin := verifiedSession(t, h, h.adminID, user.RoleAdmin)
	ares, ab := admin.send(t, http.MethodGet, "/api/v1/tickets?scope=all", nil)
	require.Equal(t, http.StatusOK, ares.StatusCode, string(ab))
	require.NotContains(t, string(ab), "Printer jammed")
}

// A guest's copy adds are counted under the client address as well as the guest
// address (WP-11b addendum 2): many guest tickets from one address cannot add
// more than the per-hour figure between them, since a guest files for free.
func TestGuestCCs_ClientBudgetIsNotMintedByTickets(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	setTicketCC(t, h, true)
	setGuestPosition(t, h, posSubmission)
	require.NoError(t, h.adminSvc.SetInt(ctx, admin.KeyTicketCCAddsPerHour, 2))

	guestTicket := func(i int) string {
		email := fmt.Sprintf("guest%d@test.local", i)
		tk, err := h.ticketSvc.Create(ctx, ticket.CreateInput{DescriptionFormat: ticket.TextFormatPlain,
			SourceChannel: ticket.ChannelWeb, Subject: "Printer jammed", Description: "again",
			CategoryID: h.catID, GuestEmail: &email, GuestName: "Ada"})
		require.NoError(t, err)
		token, err := h.ticketSvc.IssueGuestToken(ctx, tk.ID)
		require.NoError(t, err)
		return token
	}
	add := func(token, client, to string) *http.Response {
		var buf bytes.Buffer
		require.NoError(t, json.NewEncoder(&buf).Encode(map[string]any{"emails": []string{to}}))
		req := httptest.NewRequest(http.MethodPost, "/api/v1/guest/ccs", &buf)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Guest "+token)
		req.RemoteAddr = client + ":4242"
		rr := httptest.NewRecorder()
		h.srv.ServeHTTP(rr, req)
		return rr.Result()
	}

	for i := 0; i < 2; i++ {
		res := add(guestTicket(i), "198.51.100.7", fmt.Sprintf("copy%d@external.test", i))
		require.Equal(t, http.StatusOK, res.StatusCode, "add %d from one address", i)
	}
	res := add(guestTicket(9), "198.51.100.7", "copy9@external.test")
	require.Equal(t, http.StatusTooManyRequests, res.StatusCode, "a third ticket from the same address is over the budget")

	res = add(guestTicket(10), "203.0.113.9", "copy10@external.test")
	require.Equal(t, http.StatusOK, res.StatusCode, "another address has its own budget")
}

// The guest side's day budget is the administrator's setting, not a constant:
// with it at 4, one client's share is a quarter (1), so its second committed
// copy from a second ticket is refused, while another client still gets one.
func TestGuestCCs_GuestDaySettingIsWired(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	setTicketCC(t, h, true)
	setGuestPosition(t, h, posSubmission)
	require.NoError(t, h.adminSvc.SetInt(ctx, admin.KeyTicketCCGuestAddsPerDay, 4))

	guestTicket := func(i int) string {
		email := fmt.Sprintf("guestday%d@test.local", i)
		tk, err := h.ticketSvc.Create(ctx, ticket.CreateInput{DescriptionFormat: ticket.TextFormatPlain,
			SourceChannel: ticket.ChannelWeb, Subject: "Printer jammed", Description: "again",
			CategoryID: h.catID, GuestEmail: &email, GuestName: "Ada"})
		require.NoError(t, err)
		token, err := h.ticketSvc.IssueGuestToken(ctx, tk.ID)
		require.NoError(t, err)
		return token
	}
	add := func(token, client, to string) *http.Response {
		var buf bytes.Buffer
		require.NoError(t, json.NewEncoder(&buf).Encode(map[string]any{"emails": []string{to}}))
		req := httptest.NewRequest(http.MethodPost, "/api/v1/guest/ccs", &buf)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Guest "+token)
		req.RemoteAddr = client + ":4242"
		rr := httptest.NewRecorder()
		h.srv.ServeHTTP(rr, req)
		return rr.Result()
	}

	res := add(guestTicket(0), "192.0.2.50", "day-copy0@external.test")
	require.Equal(t, http.StatusOK, res.StatusCode)
	res = add(guestTicket(1), "192.0.2.50", "day-copy1@external.test")
	require.Equal(t, http.StatusTooManyRequests, res.StatusCode, "one client's share of a day of 4 is 1")

	res = add(guestTicket(2), "192.0.2.51", "day-copy2@external.test")
	require.Equal(t, http.StatusOK, res.StatusCode, "another client still has the day")
}

// A copy recipient who is signed in may not add others, and the answer is the
// copy's, whatever the "Can reply" box says (design section 5: the add door
// refuses a copy first, so the box is not what a copy is told). Staff copied
// outside their scope is the signed-in copy here.
func TestCCRoutes_CopyAddIsRefusedFirstWhateverTheBox(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	tk := copiedStaffTicket(t, h)
	path := ccsPathOf(tk.ID)
	staff := verifiedSession(t, h, h.staffID, user.RoleStaff)

	for name, body := range map[string]map[string]any{
		"without the box": {"emails": []string{"added@test.local"}},
		"with the box":    {"emails": []string{"added@test.local"}, "can_reply": true},
	} {
		sres, sb := staff.send(t, http.MethodPost, path, body)
		require.Equal(t, http.StatusForbidden, sres.StatusCode, "%s: %s", name, sb)
		var v map[string]any
		require.NoError(t, json.Unmarshal(sb, &v))
		require.Equal(t, "forbidden", ccErrCode(v), name)
		require.Equal(t, "copy recipients cannot add others", ccErrMessage(v), name)
	}
}

// A copy's "Remove me" answers on a Closed ticket: a copy is still mailed about
// a reopen, so its link must be able to stop that (S10). The removal is a
// read-side route for this reason, and is recorded as the copy's opt-out.
func TestGuestCCs_ACopyRemovesItselfOnAClosedTicket(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	setGuestPosition(t, h, posCopyOnly)
	setTicketCC(t, h, true)
	tk := ticketFor(t, h, "Account ticket", h.userID)
	id, mine := ccLinkOn(t, h, tk.ID, "copied@test.local")
	closeGuestTicket(t, h, tk)

	del := h.doGuest(t, http.MethodDelete, "/api/v1/guest/ccs/"+id.String(), mine, nil)
	del.Body.Close()
	require.Equal(t, http.StatusNoContent, del.StatusCode, "a copy's remove on a Closed ticket")

	opted, err := h.ticketStore.IsCCOptedOut(context.Background(), tk.ID, "copied@test.local")
	require.NoError(t, err)
	require.True(t, opted, "the copy's removal is recorded as its opt-out")
}

// The guest's own add stays the generic 404 on a Closed ticket: only the
// remove is opened to a closed ticket (S10).
func TestGuestCCs_AddOnAClosedTicketIs404(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	setGuestPosition(t, h, posSubmission)
	setTicketCC(t, h, true)
	tk, own := guestOwnedTicket(t, h)
	closeGuestTicket(t, h, tk)

	add := h.doGuest(t, http.MethodPost, "/api/v1/guest/ccs", own, map[string]any{"emails": []string{"copied@test.local"}})
	add.Body.Close()
	require.Equal(t, http.StatusNotFound, add.StatusCode, "a guest's add on a Closed ticket")
}
