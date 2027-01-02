package server_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/capability"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/capability/captest"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/customfield"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/group"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

// The parity matrix's harness (DESIGN, the route parity matrix). The matrix
// sends every caller every route the capability table names, in the profile that
// flips the settings the route is gated on, and records the class of the answer
// and the keys of the body in a golden; a leak guard then holds the golden to the
// table. This file is the core: the caller table, the fixture and its canaries,
// the savepoint runner and the profile switch. The classifier, the key extractor
// and the golden's file format are parity_golden_test.go; the request each route
// is sent is parity_bodies_test.go.
//
// Everything runs on one shared transaction (newHarness). Each row is run
// between SAVEPOINT and ROLLBACK TO SAVEPOINT on it, so a route that writes
// cannot change what the next row sees, and a statement that fails inside one
// cannot poison the rows after it.

// The canaries the fixture plants. A caller that may not see one must not be
// sent it, by any key of any body (TestParityMatrix_NoCanaryInForbiddenBody,
// step 2d). The out-of-scope ticket's id is the sixth, and is the fixture's.
const (
	canaryHidden = "CANARY-HIDDEN-7f3" // a value on a field only the item level supplies
	canaryNote   = "CANARY-NOTE-91a"   // an internal note
	canaryPerson = "Canary Otherperson"
	canaryItem   = "CANARY-ITEM-2c" // an item's name, seen only where Items is on
	canaryHook   = "CANARY-HOOK-5d" // a webhook URL's path, read only by a session
	// The names of two custom fields, which are canaries too (R.21, S4): the field only the
	// item level supplies is named for the level a requester sees it at, and the field the
	// new-ticket form does not show is named for the staff who may list it.
	canaryItemField  = "CANARY-ITEMFIELD-3e1"
	canaryFormHidden = "CANARY-FORMHIDDEN-8b4"
	// A staff-only field (#603, B1): its name and the value it holds on the in-scope ticket.
	// Staff and administrators read both; a requester, a copy and a guest read neither.
	canaryStaffOnlyName  = "CANARY-STAFFONLY-NAME-4f9"
	canaryStaffOnlyValue = "CANARY-STAFFONLY-VALUE-1d2"
)

// ---- The callers ------------------------------------------------------------

// parityCaller is one column of the matrix: who sends the request, as which
// persona the capability table reads it, and how its credential is made.
type parityCaller struct {
	ID string
	// Persona is the column of the capability table the caller's cells are read
	// from; Machine says it is an API key or an OAuth token (a session is not).
	Persona capability.Persona
	Machine bool
	// Kind says how the credential is made (parityEnv.mint): none, guest, session,
	// stale_session, half_session, key, oauth, disabled_key, demoted_key, connection,
	// demoted_connection, cc_account, cc_link, staff_copy, demoted_admin_key.
	Kind string
	// Role is the account a key or an OAuth client acts as; Scopes what it holds.
	Role   user.Role
	Scopes []string
	// Out sends the caller to the ticket it cannot open: the out-of-scope ticket (staff@out,
	// out of reach only while scope is enforced) and the ticket another requester reported
	// (req@other, out of reach in every profile).
	Out bool
	// How is the line the callers' documentation prints.
	How string
}

// parityCallers is the 53 callers, in a fixed order (DESIGN H5.3).
//
// A caller that gets golden rows is added HERE, and nowhere else. The route-policy
// check mints a few callers of its own (rp:user_read, rp:oauth_groups,
// rp:users_write, rp:settings_write, rp:redeliver, parity_routepolicy_test.go)
// straight into e.cred, by design: they hold scopes no caller of the matrix may
// have, and must not get rows. The MCP connection callers are not like them.
//
// req_oauth (a connection token) goes here: `req_oauth/read`, `req_oauth/write`
// and the staff, admin and demoted sub-profiles, each with Persona Requester (or
// the persona the grant is of), Machine true and a Kind that parityEnv.mint
// learns to make from a connection token, and bumps the
// count TestParityCallers_AreWhoTheTableDeclares pins. mint refuses a Kind it does not
// know, so a caller added without a way to make it fails at once, not as a row
// that answers 401.
func parityCallers() []parityCaller {
	cs := []parityCaller{
		{ID: "anon", Persona: capability.Anonymous, Kind: "none", How: "no credential"},
		{ID: "guest", Persona: capability.Guest, Kind: "guest", How: "the Authorization: Guest header of the fixture's guest ticket"},
		{ID: "req", Persona: capability.Requester, Kind: "session", Role: user.RoleUser, How: "a session of the seeded requester (h.asRequester)"},
		{ID: "req@other", Persona: capability.Requester, Kind: "session", Role: user.RoleUser, Out: true,
			How: "a session of the seeded requester, sent the ticket another requester reported: a requester who is neither its reporter nor a CC is not found for it in any profile (R.21, S1)"},
		{ID: "oauth_user_role", Persona: capability.Requester, Machine: true, Kind: "oauth", Role: user.RoleUser,
			Scopes: []string{"tickets:read", "tickets:write"}, How: "an OAuth client whose service user has the user role"},

		{ID: "staff", Persona: capability.Staff, Kind: "session", Role: user.RoleStaff, How: "a session of the seeded staff member, who is in the in-scope group"},
		{ID: "staff@out", Persona: capability.Staff, Kind: "session", Role: user.RoleStaff, Out: true, How: "the staff session, sent to the out-of-scope ticket"},
	}
	for _, s := range []string{"tickets:read", "tickets:write", "groups:read", "requester_search:read"} {
		cs = append(cs, parityCaller{ID: "staff_key:" + s, Persona: capability.Staff, Machine: true, Kind: "key", Role: user.RoleStaff,
			Scopes: []string{s}, How: "a staff member's API key holding only " + s})
	}
	cs = append(cs,
		parityCaller{ID: "staff_key:none", Persona: capability.Staff, Machine: true, Kind: "key", Role: user.RoleStaff,
			Scopes: []string{}, How: "a staff member's API key holding no scope (written to the store directly: creation refuses it)"},
		parityCaller{ID: "staff_key:wildcard", Persona: capability.Staff, Machine: true, Kind: "key", Role: user.RoleStaff,
			Scopes: []string{"*"}, How: `a staff member's API key holding {"*"}, which is no scope`},
		parityCaller{ID: "staff_key:malformed", Persona: capability.Staff, Machine: true, Kind: "key", Role: user.RoleStaff,
			Scopes: []string{"tickets", "tickets:", ":read", "tickets:*"}, How: "a staff member's API key whose scopes are not scopes"},

		parityCaller{ID: "oauth", Persona: capability.Staff, Machine: true, Kind: "oauth", Role: user.RoleStaff,
			Scopes: []string{"tickets:read", "tickets:write", "groups:read", "requester_search:read"},
			How:    "an OAuth client whose service user is staff, in the in-scope group (h.oauthToken)"},

		parityCaller{ID: "admin", Persona: capability.Admin, Kind: "session", Role: user.RoleAdmin, How: "a session of the seeded administrator"},
	)
	for _, s := range auth.All() {
		cs = append(cs, parityCaller{ID: "admin_key:" + s.String(), Persona: capability.Admin, Machine: true, Kind: "key", Role: user.RoleAdmin,
			Scopes: []string{s.String()}, How: "the administrator's API key holding only " + s.String()})
	}
	cs = append(cs,
		parityCaller{ID: "admin_key:none", Persona: capability.Admin, Machine: true, Kind: "key", Role: user.RoleAdmin,
			Scopes: []string{}, How: "the administrator's API key holding no scope"},
		parityCaller{ID: "admin_stale", Persona: capability.Admin, Kind: "stale_session", Role: user.RoleAdmin,
			How: "an administrator's session whose proof is twenty minutes old (h.staleSessionFor)"},

		parityCaller{ID: "half", Persona: capability.Requester, Kind: "half_session", Role: user.RoleAdmin,
			How: "an administrator's session that owes the second factor (MFAPassed false)"},
		parityCaller{ID: "disabled_owner_key", Persona: capability.Staff, Machine: true, Kind: "disabled_key", Role: user.RoleStaff,
			Scopes: []string{"tickets:read"}, How: "a staff key whose owner was disabled with userSvc.Disable: the key is deleted with it, so 401"},
		parityCaller{ID: "demoted_owner_key", Persona: capability.Staff, Machine: true, Kind: "demoted_key", Role: user.RoleStaff,
			Scopes: []string{"tickets:read"}, How: "a staff key whose owner was demoted to the user role with userSvc.SetRole: deleted, so 401"},
		parityCaller{ID: "demoted_admin_key", Persona: capability.Staff, Machine: true, Kind: "demoted_admin_key", Role: user.RoleAdmin,
			Scopes: []string{"tickets:read"}, How: "an administrator's tickets:read key after SetRole(staff): it survives and answers as staff (DC12)"},

		// MCP connection tokens (DESIGN, MCP connections). A connection token is a
		// credential of /mcp and of nothing else: every REST route answers it as it
		// answers a caller with no credential, so these callers' REST rows are the
		// base profile's only. On MCP they are served only while connections are on
		// (profile connections_on): in the base they are 401, with no challenge.
		parityCaller{ID: "req_oauth/read", Persona: capability.Requester, Machine: true, Kind: "connection", Role: user.RoleUser,
			Scopes: []string{"tickets:read"}, How: "a connection token of the seeded requester holding tickets:read (mintConnection)"},
		parityCaller{ID: "req_oauth/write", Persona: capability.Requester, Machine: true, Kind: "connection", Role: user.RoleUser,
			Scopes: []string{"tickets:read", "tickets:write"}, How: "a connection token of the seeded requester holding tickets:read and tickets:write"},
		parityCaller{ID: "req_oauth/staff", Persona: capability.Staff, Machine: true, Kind: "connection", Role: user.RoleStaff,
			Scopes: []string{"tickets:read", "tickets:write"}, How: "a connection token of the seeded staff member holding both scopes"},
		parityCaller{ID: "req_oauth/admin", Persona: capability.Admin, Machine: true, Kind: "connection", Role: user.RoleAdmin,
			Scopes: []string{"tickets:read", "tickets:write"}, How: "a connection token of the seeded administrator holding both scopes"},
		parityCaller{ID: "req_oauth/demoted", Persona: capability.Staff, Machine: true, Kind: "demoted_connection", Role: user.RoleStaff,
			Scopes: []string{"tickets:read"}, How: "a staff member's connection token after userSvc.SetRole(user): the connection is deleted with the role, so 401 in every profile"},

		// The copy recipients (DESIGN §5). Persona is the column they are read as where the
		// ticket is not object-checked; PersonaFor says the rest by profile.
		parityCaller{ID: "cc", Persona: capability.Requester, Kind: "cc_account", Role: user.RoleUser,
			How: "a signed-in account copied on the requester's ticket (tier 1), with no second factor (fx.cc.account)"},
		parityCaller{ID: "cc_link", Persona: capability.Guest, Kind: "cc_link",
			How: "a copy's own link on the requester's ticket (tier 1: email-only, added by the requester)"},
		parityCaller{ID: "cc_link_ro", Persona: capability.Guest, Kind: "cc_link",
			How: "a copy's own link on the requester's ticket, read-only (tier 3: email-only, added by staff)"},
		parityCaller{ID: "staff@cc", Persona: capability.Staff, Kind: "staff_copy", Role: user.RoleStaff, Out: true,
			How: "the out-of-scope staff member, copied on the out-of-scope ticket by staff (tier 2, linked); a CC only where scope is enforced and copies are on"},
	)
	return cs
}

// parityOnlyOnMCP is whether the caller's credential is a connection token, which
// no REST authenticator accepts.
func parityOnlyOnMCP(c parityCaller) bool {
	return c.Kind == "connection" || c.Kind == "demoted_connection"
}

// parityNoRESTCredential is whether the caller is, on REST, a caller with no
// credential that works: a key whose owner was disabled or demoted, and every
// connection token.
func parityNoRESTCredential(c parityCaller) bool {
	return c.Kind == "disabled_key" || c.Kind == "demoted_key" || parityOnlyOnMCP(c)
}

// parityMCPDead is whether the caller's credential is refused on /mcp in the
// profile: a dead key, a demoted connection, and a connection token while
// connections are off (every profile but connections_on).
func parityMCPDead(c parityCaller, profile string) bool {
	switch c.Kind {
	case "none", "guest", "cc_link", "disabled_key", "demoted_key", "demoted_connection":
		return true
	case "connection":
		return !captest.GateOpen(profile, "mcp_connections_enabled", c.Persona)
	}
	return false
}

// parityCallerOrPanic is a caller by id, for a table that is written once and must
// not name a caller that is not there; parityCallerT (the self-tests) is the one
// that fails a test.
func parityCallerOrPanic(id string) parityCaller {
	c, ok := parityCallerByID(id)
	if !ok {
		panic("no caller " + id)
	}
	return c
}

// parityCaller is found by its id.
func parityCallerByID(id string) (parityCaller, bool) {
	for _, c := range parityCallers() {
		if c.ID == id {
			return c, true
		}
	}
	return parityCaller{}, false
}

// ---- The fixture ------------------------------------------------------------

// parityFixture is what the requests are about. It is built once, on the harness
// transaction, before any row runs; a row that deletes any of it is rolled back.
type parityFixture struct {
	tree choiceTree // Hardware > Laptop > the canary item; Software; retired entries

	g1, g2    uuid.UUID // g1: the staff member and the staff OAuth client, covering Hardware; g2: nobody
	otherUser user.User // Canary Otherperson, a requester who reported the out-of-scope ticket

	// The tickets: in scope (reported by the seeded requester, Hardware), out of
	// scope (Software-less General, reported by otherUser), closed (the reopen
	// and follow-up rows), and one to link to.
	tkIn, tkOut, tkClosed, tkLink uuid.UUID
	// The requester-role OAuth client is its own account: the tickets it reported
	// (an open one and a closed one), since it is not the seeded requester.
	tkSvc, tkSvcClosed uuid.UUID

	guestTicket uuid.UUID
	guestToken  string

	attach                              uuid.UUID // an attachment on tkIn
	itemField, typeField, catFld, spare customfield.FieldDef
	catAssign, typAssign, itmAssign     uuid.UUID // the three assignments of the fields above
	hook                                uuid.UUID // a webhook whose URL carries canaryHook
	tag, canned, sla, status            uuid.UUID
	keyID                               uuid.UUID // an API key the administrator may revoke
	clientRow                           uuid.UUID // an OAuth client row
	statusNext                          uuid.UUID // a status the in-scope ticket may move to
	template                            string    // the name of an email template
	reqID, staffID, adminID             uuid.UUID // the seeded accounts
	clientID                            string    // the client_id of the staff OAuth client (the wrong-secret request names it)
	// statusTotals is the tickets each caller is counted for in GET /statuses, read from the
	// database once the fixture is built, so that the count a requester or a staff member is
	// told is held to the tickets it may be counted for (R.21, S4: M07 and M08).
	statusTotals map[string]int

	cc parityCopies // the copy rows the copy callers are (parity_copies_test.go)

	parityExtras // what the requests of step 2 need that step 1's fixture did not hold (parity_bodies_test.go)
}

func parityID(id uuid.UUID) string { return id.String() }

// file files a ticket for a reporter and returns its id.
func (fx *parityFixture) file(t *testing.T, h *harness, subject string, reporter uuid.UUID, cat uuid.UUID, typ, item *uuid.UUID) uuid.UUID {
	t.Helper()
	tk, err := h.ticketSvc.Create(context.Background(), ticket.CreateInput{
		DescriptionFormat: ticket.TextFormatPlain, SourceChannel: ticket.ChannelWeb,
		Subject: subject, Description: "parity fixture", CategoryID: cat, TypeID: typ, ItemID: item,
		ReporterUserID: &reporter,
	})
	require.NoError(t, err)
	return tk.ID
}

func newParityFixture(t *testing.T, h *harness) *parityFixture {
	t.Helper()
	ctx := context.Background()
	fx := &parityFixture{tree: buildChoiceTree(t, h), reqID: h.userID, staffID: h.staffID, adminID: h.adminID}
	tree := fx.tree

	// The item's name is the canary; the field only it supplies holds another.
	item, err := h.categorySvc.GetItem(ctx, tree.item)
	require.NoError(t, err)
	item.Name = canaryItem
	require.NoError(t, h.categorySvc.UpdateItem(ctx, item, nil))

	g1, err := h.groupSvc.Create(ctx, "Parity in scope", "")
	require.NoError(t, err)
	require.NoError(t, h.groupSvc.AddMember(ctx, g1.ID, h.staffID))
	require.NoError(t, h.groupSvc.AddScope(ctx, group.GroupScope{GroupID: g1.ID, CategoryID: tree.cat}))
	g2, err := h.groupSvc.Create(ctx, "Parity out of scope", "")
	require.NoError(t, err)
	fx.g1, fx.g2 = g1.ID, g2.ID

	fx.otherUser, err = h.userSvc.Create(ctx, user.CreateUserInput{
		Email: "otherperson@test.local", DisplayName: canaryPerson, Role: user.RoleUser, Password: "password",
	})
	require.NoError(t, err)

	file := func(subject string, reporter uuid.UUID, cat uuid.UUID, typ, item *uuid.UUID) uuid.UUID {
		return fx.file(t, h, subject, reporter, cat, typ, item)
	}
	fx.tkIn = file("Dock dead", h.userID, tree.cat, idp(tree.typ), idp(tree.item))
	fx.tkOut = file("Not the staff member's business", fx.otherUser.ID, h.catID, nil, nil)
	fx.tkClosed = file("Closed already", h.userID, tree.cat, idp(tree.typ), nil)
	fx.tkLink = file("A ticket to link to", h.userID, tree.cat, idp(tree.typ), nil)
	require.NoError(t, h.ticketSvc.Close(ctx, fx.tkClosed, ticket.Actor{UserID: &h.adminID, Role: user.RoleAdmin}))

	staff := ticket.Actor{UserID: &h.staffID, Role: user.RoleStaff}
	_, err = h.ticketSvc.AddReply(ctx, ticket.ReplyInput{
		TicketID: fx.tkIn,
		Body:     canaryNote,
		Format:   ticket.TextFormatPlain,
		Internal: true,
		Actor:    staff,
	})
	require.NoError(t, err)
	parityAddCopies(t, h, fx)

	// The field only the item level supplies holds the hidden canary: a requester
	// with Items off is not to read its name or its value (#711).
	fx.catFld = h.mkField(t, "Parity category field", customfield.FieldTypeText, nil, 1)
	fx.typeField = h.mkField(t, "Parity type field", customfield.FieldTypeText, nil, 2)
	fx.itemField = h.mkField(t, canaryItemField, customfield.FieldTypeText, nil, 3)
	fx.spare = h.mkField(t, "Parity spare field", customfield.FieldTypeText, nil, 4) // attached to nothing: the routes that attach one use it
	mkAssign := func(def customfield.FieldDef, scope customfield.ScopeType, id uuid.UUID) uuid.UUID {
		a, err := h.customFieldSvc.CreateAssignment(ctx, def.ID, scope, id, 1, true, false, nil)
		require.NoError(t, err)
		return a.ID
	}
	fx.catAssign = mkAssign(fx.catFld, customfield.CategoryScope, tree.cat)
	fx.typAssign = mkAssign(fx.typeField, customfield.TypeScope, tree.typ)
	fx.itmAssign = mkAssign(fx.itemField, customfield.ItemScope, tree.item)
	require.NoError(t, h.customFieldSvc.WriteValues(ctx, fx.tkIn, map[uuid.UUID]string{
		fx.itemField.ID: canaryHidden, fx.typeField.ID: "T-1",
	}))

	up := uploadAttachmentAs(t, h, h.apiKey, parityID(fx.tkIn), "notes.txt", []byte("parity attachment"))
	var att struct {
		ID uuid.UUID `json:"id"`
	}
	require.Equal(t, http.StatusCreated, up.StatusCode)
	require.NoError(t, json.NewDecoder(up.Body).Decode(&att))
	up.Body.Close()
	fx.attach = att.ID

	// The ticket to link to is the staff member's own, so that their default list
	// (the tickets assigned to them) has a row whose keys the golden can show.
	res := h.doAsAdmin(t, http.MethodPatch, "/api/v1/tickets/"+parityID(fx.tkLink), map[string]any{"assignee_user_id": parityID(h.staffID)})
	res.Body.Close()
	require.Less(t, res.StatusCode, 300)

	// A link, so that deleting one has something to delete, and a second to the ticket out of
	// the staff member's scope: staff in scope_on are not told the other end of it (the
	// out-of-scope ticket's id is a canary, and LinksFor's scoping is what keeps it out of
	// GET /links; R.21 S4, M03 and M04).
	for _, target := range []uuid.UUID{fx.tkLink, fx.tkOut} {
		res = h.doAsAdmin(t, http.MethodPost, "/api/v1/tickets/"+parityID(fx.tkIn)+"/links",
			map[string]any{"target_id": parityID(target), "link_type": "related_to"})
		res.Body.Close()
		require.Less(t, res.StatusCode, 300)
	}

	guestEmail := "guest@test.local"
	gt, err := h.ticketSvc.Create(ctx, ticket.CreateInput{
		DescriptionFormat: ticket.TextFormatPlain, SourceChannel: ticket.ChannelWeb,
		Subject: "Printer jammed", Description: "again", CategoryID: h.catID,
		GuestEmail: &guestEmail, GuestName: "Ada",
	})
	require.NoError(t, err)
	fx.guestTicket = gt.ID
	fx.guestToken, err = h.ticketSvc.IssueGuestToken(ctx, gt.ID)
	require.NoError(t, err)

	fx.hook = h.seedHookWithURL(t, "https://8.8.8.8/"+canaryHook, nil)

	// What the admin routes name, made through the API as the administrator does.
	create := func(path string, body any) uuid.UUID {
		res := h.doSession(t, h.session(t, asAdmin), http.MethodPost, path, body)
		defer res.Body.Close()
		raw, _ := io.ReadAll(res.Body)
		require.Less(t, res.StatusCode, 300, "%s: %s", path, raw)
		var out struct {
			ID uuid.UUID `json:"id"`
		}
		require.NoError(t, json.Unmarshal(raw, &out), string(raw))
		return out.ID
	}
	fx.tag = create("/api/v1/admin/tags", map[string]any{"name": "parity-tag"})
	fx.canned = create("/api/v1/admin/canned-responses", map[string]any{"name": "Parity reply", "body": "Hello"})
	fx.sla = create("/api/v1/admin/sla/policies", map[string]any{"name": "Parity SLA", "response_target_min": 60, "resolution_target_min": 480})
	fx.status = create("/api/v1/admin/statuses", map[string]any{"name": "Parity status", "color": "#112233"})

	// A logo and an icon, so that the routes that serve and change them have
	// something to serve and change.
	for _, up := range []struct{ path, field string }{{"/api/v1/admin/settings/logo", "logo"}, {"/api/v1/admin/settings/icon", "icon"}} {
		pb := parityFileAs(up.field, up.field+".png")
		req := httptest.NewRequest(http.MethodPost, up.path, bytes.NewReader(pb.Raw))
		req.Header.Set("Content-Type", pb.ContentType)
		req.Header.Set("Cookie", h.session(t, asAdmin))
		rr := httptest.NewRecorder()
		h.srv.ServeHTTP(rr, req)
		require.Less(t, rr.Code, 300, "%s: %s", up.path, rr.Body.String())
	}

	key, err := h.authStore.GetByHash(ctx, auth.HashToken(h.apiKey))
	require.NoError(t, err)
	fx.keyID = key.ID

	// A status the open ticket may move to: the first that is neither the one it
	// is in nor a closing one, in the order the API lists them.
	res = h.doAsAdmin(t, http.MethodGet, "/api/v1/statuses", nil)
	var statuses []struct {
		ID   uuid.UUID `json:"id"`
		Name string    `json:"name"`
	}
	require.NoError(t, json.NewDecoder(res.Body).Decode(&statuses))
	res.Body.Close()
	for _, s := range statuses {
		if n := strings.ToLower(s.Name); strings.Contains(n, "progress") {
			fx.statusNext = s.ID
		}
	}
	require.NotEqual(t, uuid.Nil, fx.statusNext, "no in-progress status among %v", statuses)

	res = h.doSession(t, h.session(t, asAdmin), http.MethodGet, "/api/v1/admin/email-templates", nil)
	var templates struct {
		Templates []struct {
			Name string `json:"name"`
		} `json:"templates"`
	}
	raw, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if json.Unmarshal(raw, &templates) != nil || len(templates.Templates) == 0 {
		var flat []struct {
			Name string `json:"name"`
		}
		require.NoError(t, json.Unmarshal(raw, &flat), string(raw))
		require.NotEmpty(t, flat)
		fx.template = flat[0].Name
	} else {
		fx.template = templates.Templates[0].Name
	}
	return fx
}

// ---- The environment --------------------------------------------------------

// parityTiming is what the runner spent, for the spike and for the PR.
type parityTiming struct {
	Rows      int
	Requests  time.Duration // inside h.srv.ServeHTTP
	Savepoint time.Duration // the three statements around a row
}

// parityEnv is a harness with its fixture and one minted credential per caller.
type parityEnv struct {
	t     *testing.T
	h     *harness
	fx    *parityFixture
	cred  map[string]func(*http.Request)
	owner map[string]uuid.UUID // the account a caller's credential is of
	spent parityTiming
	disk  *parityDisk
	// diskRows is every row that changed the attachments directory, and was put
	// back: the rows whose effects a savepoint cannot take back (R.15 lists them).
	diskRows []string
	// minted is when the credentials were made. A session's proof of identity
	// is fresh for auth.RecentAuthWindow and no longer (a proof dated ahead
	// counts as now), so a run slower than that would read reauth_required
	// where the row's answer belongs: savepointed stops it first, saying why.
	minted time.Time
}

// parityProofLife is how long into a run the minted sessions' proofs are
// still fresh, with a margin for the row in flight.
const parityProofLife = auth.RecentAuthWindow - 30*time.Second

// newParityEnv builds the harness, the fixture and the 53 credentials. It is the
// one place the matrix pays for setup.
func newParityEnv(t *testing.T) (*parityEnv, func()) {
	t.Helper()
	// Reply search answers "not searched" until two indexes exist that no migration
	// builds; every test that searches replies readies them first, and it must be
	// before the transaction opens (the index build waits for every open one). A
	// matrix run on a fresh database, or by -run, would otherwise write 16 rows of
	// mcp.golden as [] (and the next full run would fail the diff).
	testutil.EnsureReplySearchReady(t)
	h, cleanup := newHarness(t)
	// A failure while the fixture is built ends the test before the caller has
	// the cleanup to defer, and the harness's transaction would stay open and
	// block the next test's inserts for good: put it back here.
	built := false
	prev := slog.Default()
	defer func() {
		if !built {
			slog.SetDefault(prev)
			cleanup()
		}
	}()
	// Every row comes from one address, and a rate-limit answer is not a row:
	// the consent page's per-address budget is off here, as ActorLimit is
	// (TestConsent_RequestAndDenyAreLimitedPerAddress holds it).
	h.srv.ConnectPageLimitOffForTest()
	// The request log is a line a row: ten thousand lines say nothing.
	slog.SetDefault(slog.New(slog.NewTextHandler(io.Discard, nil)))
	e := &parityEnv{t: t, h: h, cred: map[string]func(*http.Request){}, owner: map[string]uuid.UUID{}}
	e.fx = newParityFixture(t, h)
	e.minted = time.Now()
	for _, c := range parityCallers() {
		e.cred[c.ID] = e.mint(c)
	}
	// mintConnection leaves the switch on. The base profile is an instance that
	// never turned connections on, where the setting is absent (a token is then
	// 401 on /mcp with no challenge, and the settings dump has no such key), and
	// connections_on is the profile that turns them on.
	e.exec("DELETE FROM settings WHERE key = '" + admin.KeyMCPConnectionsEnabled + "'")
	e.disk = snapshotParityDisk(t, h.attachDir)
	parityAddExtras(e)
	leakSeed(e)
	e.fx.statusTotals = parityStatusTotals(e)
	built = true
	return e, func() { slog.SetDefault(prev); cleanup() }
}

// parityStatusTotals is the tickets each caller of GET /statuses is counted for, read
// from the tables by the rule DESIGN gives (an administrator every ticket; staff the
// tickets assigned to them or to a group they are in; a requester the tickets they
// reported), in the words of SQL and not of the service that is held to it.
func parityStatusTotals(e *parityEnv) map[string]int {
	n := func(query string, args ...any) int {
		var c int
		require.NoError(e.t, e.h.tx.QueryRowContext(context.Background(), query, args...).Scan(&c), query)
		return c
	}
	return map[string]int{
		"admin":           n(`SELECT count(*) FROM tickets`),
		"staff":           n(`SELECT count(*) FROM tickets WHERE assignee_user_id = $1 OR assignee_group_id IN (SELECT group_id FROM group_members WHERE user_id = $1)`, e.h.staffID),
		"req":             n(`SELECT count(*) FROM tickets WHERE reporter_user_id = $1`, e.h.userID),
		"oauth_user_role": n(`SELECT count(*) FROM tickets WHERE reporter_user_id = $1`, e.owner["oauth_user_role"]),
	}
}

func (e *parityEnv) keyFor(owner uuid.UUID, role user.Role, scopes []string) string {
	e.t.Helper()
	raw, hashed, err := auth.GenerateToken()
	require.NoError(e.t, err)
	require.NoError(e.t, e.h.authStore.CreateAPIKey(context.Background(), auth.APIKey{
		ID: uuid.New(), Name: "parity", HashedToken: hashed, UserID: owner, Scopes: scopes, CreatedAt: time.Now(),
	}, role))
	return raw
}

func (e *parityEnv) account(email string, role user.Role) user.User {
	e.t.Helper()
	u, err := e.h.userSvc.Create(context.Background(), user.CreateUserInput{Email: email, DisplayName: email, Role: role, Password: "password"})
	require.NoError(e.t, err)
	return u
}

// mint makes a caller's credential and returns what puts it on a request.
func (e *parityEnv) mint(c parityCaller) func(*http.Request) {
	t, h, ctx := e.t, e.h, context.Background()
	sessionOf := func(id uuid.UUID, role user.Role, sd auth.SessionData) func(*http.Request) {
		sd.UserID, sd.Role = id, role
		cookie := h.sessionCookieFor(t, sd)
		return func(r *http.Request) { r.Header.Set("Cookie", cookie) }
	}
	bearer := func(tok string) func(*http.Request) {
		return func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+tok) }
	}
	apiKey := func(raw string) func(*http.Request) {
		return func(r *http.Request) { r.Header.Set("Authorization", "ApiKey "+raw) }
	}
	owner := map[user.Role]uuid.UUID{user.RoleStaff: h.staffID, user.RoleAdmin: h.adminID, user.RoleUser: h.userID}[c.Role]
	e.owner[c.ID] = owner
	switch c.Kind {
	case "none":
		return func(*http.Request) {}
	case "guest":
		return func(r *http.Request) { r.Header.Set("Authorization", "Guest "+e.fx.guestToken) }
	case "session":
		return sessionOf(owner, c.Role, auth.SessionData{MFAPassed: true})
	case "stale_session":
		return sessionOf(owner, c.Role, auth.SessionData{MFAPassed: true, ProvedAt: staleProof()})
	case "half_session":
		// A day out, not auth.PendingDeadline's five minutes: the half-signed-in
		// session must stay half signed in, not expire, for the whole run.
		return sessionOf(owner, c.Role, auth.SessionData{MFAPassed: false, PendingUntil: time.Now().Add(24 * time.Hour)})
	case "key":
		return apiKey(e.keyFor(owner, c.Role, c.Scopes))
	case "oauth":
		sc := h.newServiceClient(t, "parity "+c.ID, c.Scopes...)
		e.owner[c.ID] = sc.UserID
		if c.Role == user.RoleUser {
			require.NoError(t, h.userSvc.SetRole(ctx, sc.UserID, user.RoleUser, nil))
			e.fx.tkSvc = e.fx.file(t, h, "Reported by the client", sc.UserID, e.fx.tree.cat, idp(e.fx.tree.typ), nil)
			e.fx.tkSvcClosed = e.fx.file(t, h, "Reported by the client, closed", sc.UserID, e.fx.tree.cat, idp(e.fx.tree.typ), nil)
			require.NoError(t, h.ticketSvc.Close(ctx, e.fx.tkSvcClosed, ticket.Actor{UserID: &h.adminID, Role: user.RoleAdmin}))
		} else {
			require.NoError(t, h.groupSvc.AddMember(ctx, e.fx.g1, sc.UserID))
			e.fx.clientRow = sc.ID
			e.fx.clientID = sc.ClientID
		}
		return bearer(sc.Token)
	case "disabled_key":
		u := e.account("disabled-owner@test.local", user.RoleStaff)
		raw := e.keyFor(u.ID, user.RoleStaff, c.Scopes)
		require.NoError(t, h.userSvc.Disable(ctx, u.ID, &h.adminID))
		e.owner[c.ID] = u.ID
		return apiKey(raw)
	case "demoted_key":
		u := e.account("demoted-owner@test.local", user.RoleStaff)
		raw := e.keyFor(u.ID, user.RoleStaff, c.Scopes)
		require.NoError(t, h.userSvc.SetRole(ctx, u.ID, user.RoleUser, &h.adminID))
		e.owner[c.ID] = u.ID
		return apiKey(raw)
	case "connection":
		return bearer(mintConnection(t, h, owner, c.Role, c.Scopes...).Access)
	case "demoted_connection":
		u := e.account("demoted-connection-owner@test.local", user.RoleStaff)
		tok := mintConnection(t, h, u.ID, user.RoleStaff, c.Scopes...)
		require.NoError(t, h.userSvc.SetRole(ctx, u.ID, user.RoleUser, &h.adminID))
		e.owner[c.ID] = u.ID
		return bearer(tok.Access)
	case "cc_account":
		e.owner[c.ID] = e.fx.cc.account.ID
		return sessionOf(e.fx.cc.account.ID, user.RoleUser, auth.SessionData{MFAPassed: true})
	case "cc_link":
		return e.copyLinkCred(c)
	case "staff_copy":
		e.owner[c.ID] = e.fx.cc.staff.ID
		return sessionOf(e.fx.cc.staff.ID, user.RoleStaff, auth.SessionData{MFAPassed: true})
	case "demoted_admin_key":
		u := e.account("demoted-admin@test.local", user.RoleAdmin)
		raw := e.keyFor(u.ID, user.RoleAdmin, c.Scopes)
		require.NoError(t, h.userSvc.SetRole(ctx, u.ID, user.RoleStaff, &h.adminID))
		e.owner[c.ID] = u.ID
		return apiKey(raw)
	}
	require.FailNow(t, "caller "+c.ID+" has a kind the harness cannot mint: "+c.Kind)
	return nil
}

// ---- Rows -------------------------------------------------------------------

// parityResult is what a request answered.
type parityResult struct {
	Status      int
	ContentType string
	Body        []byte
}

// send sends one request as the caller. A request that is nil is not sent.
func (e *parityEnv) send(c parityCaller, pr parityReq) parityResult {
	var rd io.Reader
	switch {
	case pr.Raw != nil:
		rd = strings.NewReader(string(pr.Raw))
	case pr.Body != nil:
		raw, err := json.Marshal(pr.Body)
		require.NoError(e.t, err)
		rd = strings.NewReader(string(raw))
	}
	req := httptest.NewRequest(pr.Method, pr.Path, rd)
	switch {
	case pr.ContentType != "":
		req.Header.Set("Content-Type", pr.ContentType)
	case pr.Body != nil:
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range pr.Header {
		req.Header.Set(k, v)
	}
	e.cred[c.ID](req)
	rr := httptest.NewRecorder()
	start := time.Now()
	e.h.srv.ServeHTTP(rr, req)
	e.spent.Requests += time.Since(start)
	return parityResult{Status: rr.Code, ContentType: rr.Header().Get("Content-Type"), Body: rr.Body.Bytes()}
}

// savepointed runs fn between SAVEPOINT and ROLLBACK TO SAVEPOINT on the harness
// transaction, so nothing fn does to the database is there afterwards (and a
// statement of fn's that failed cannot poison what comes after it).
//
// What it cannot undo is what a route leaves outside the transaction: a file in
// the attachments directory (uploads: the file is orphaned and nothing refers to
// it, and the directory is the test's own and goes with it) and an in-memory
// reservation (the SSE stream count, released when the stream closes; no REST
// route is one). TestParityHarness_NothingEscapesTheSavepoint holds the database
// half to every table.
func (e *parityEnv) savepointed(fn func()) {
	e.t.Helper()
	if age := time.Since(e.minted); age > parityProofLife {
		e.t.Fatalf("the matrix has run %s since its sessions were minted; a session's proof of identity "+
			"is fresh for %s (auth.RecentAuthWindow), so the rows from here on would answer "+
			"403 reauth_required instead of what they answer. The machine is too slow for one run, "+
			"not a route that changed: rerun when it is less loaded, or run fewer tests with -run.",
			age.Round(time.Second), auth.RecentAuthWindow)
	}
	start := time.Now()
	e.exec("SAVEPOINT parity_row")
	e.spent.Savepoint += time.Since(start)
	defer func() {
		start := time.Now()
		e.exec("ROLLBACK TO SAVEPOINT parity_row")
		e.exec("RELEASE SAVEPOINT parity_row")
		e.spent.Savepoint += time.Since(start)
	}()
	fn()
}

// undoDisk puts the attachments directory back as the fixture left it and says
// whether it had to. What a route writes there is not in the transaction: the
// logo is a file, and so is an upload.
func (e *parityEnv) undoDisk() bool { return e.disk.restore(e.t) }

func (e *parityEnv) exec(stmt string) {
	e.t.Helper()
	_, err := e.h.tx.ExecContext(context.Background(), stmt)
	require.NoError(e.t, err, stmt)
}

// row sends the key to the caller's request and records the answer.
func (e *parityEnv) row(c parityCaller, key, profile string) (parityRow, parityResult, bool) {
	e.t.Helper()
	pr, ok := parityRequest(key, c, e.fx)
	if !ok {
		return parityRow{}, parityResult{}, false
	}
	var res parityResult
	e.savepointed(func() { res = e.send(c, pr) })
	if e.undoDisk() {
		e.diskRows = append(e.diskRows, key)
	}
	e.spent.Rows++
	class, _ := parityClassify(res.Status, res.Body)
	return parityRow{Route: key, Caller: c.ID, Profile: profile, Class: class, Keys: parityKeys(res.ContentType, res.Body)}, res, true
}

// withProfile runs fn with the settings of the profile applied through the
// admin service (the way the harness has always set one: PATCH /admin/settings
// is session-only and step-up, and the matrix is not testing it), and puts them
// back afterwards by rolling the transaction back to where it was. BaseProfile
// applies nothing.
func (e *parityEnv) withProfile(name string, fn func()) {
	e.t.Helper()
	sets, ok := paritySets(name)
	require.True(e.t, ok, "no profile called %q", name)
	e.exec("SAVEPOINT parity_profile")
	defer func() {
		e.exec("ROLLBACK TO SAVEPOINT parity_profile")
		e.exec("RELEASE SAVEPOINT parity_profile")
	}()
	for k, v := range sets {
		require.NoError(e.t, e.h.adminSvc.SetRaw(context.Background(), k, []byte(v)), "%s=%s", k, v)
	}
	fn()
}

// paritySets is the settings a profile changes.
func paritySets(name string) (map[string]string, bool) {
	if name == captest.BaseProfile {
		return nil, true
	}
	for _, p := range captest.Profiles {
		if p.Name == name {
			return p.Sets, true
		}
	}
	return nil, false
}

// rowCounts is the number of rows of every table of the public schema, for the
// test that holds the savepoint to leaving nothing.
func (e *parityEnv) rowCounts() map[string]int {
	e.t.Helper()
	ctx := context.Background()
	rows, err := e.h.tx.QueryContext(ctx, `SELECT table_name FROM information_schema.tables WHERE table_schema = 'public' AND table_type = 'BASE TABLE' ORDER BY 1`)
	require.NoError(e.t, err)
	var names []string
	for rows.Next() {
		var n string
		require.NoError(e.t, rows.Scan(&n))
		names = append(names, n)
	}
	require.NoError(e.t, rows.Err())
	require.NoError(e.t, rows.Close())
	out := map[string]int{}
	for _, n := range names {
		var c int
		var row *sql.Row = e.h.tx.QueryRowContext(ctx, `SELECT count(*) FROM "`+n+`"`)
		require.NoError(e.t, row.Scan(&c), n)
		out[n] = c
	}
	return out
}

// ---- The attachments directory ----------------------------------------------

// parityDisk is the attachments directory as the fixture left it: every path with
// its size and modification time, and the bytes of every file, so that what a row
// changes there can be put back. The directory is small (a logo, the fixture's
// attachment), so a walk a row costs about what a statement does.
type parityDisk struct {
	root  string
	state map[string]parityDiskEntry
	bytes map[string][]byte
}

type parityDiskEntry struct {
	dir  bool
	size int64
	mod  int64
}

func snapshotParityDisk(t *testing.T, root string) *parityDisk {
	t.Helper()
	d := &parityDisk{root: root, bytes: map[string][]byte{}}
	d.state = d.read(t)
	for p, ent := range d.state {
		if !ent.dir {
			b, err := os.ReadFile(filepath.Join(root, p))
			require.NoError(t, err)
			d.bytes[p] = b
		}
	}
	return d
}

func (d *parityDisk) read(t *testing.T) map[string]parityDiskEntry {
	t.Helper()
	out := map[string]parityDiskEntry{}
	require.NoError(t, filepath.WalkDir(d.root, func(path string, de fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(d.root, path)
		if err != nil || rel == "." {
			return err
		}
		info, err := de.Info()
		if err != nil {
			return err
		}
		ent := parityDiskEntry{dir: de.IsDir(), size: info.Size(), mod: info.ModTime().UnixNano()}
		if ent.dir {
			ent = parityDiskEntry{dir: true} // a directory's size and time move with what is in it
		}
		out[rel] = ent
		return nil
	}))
	return out
}

// restore undoes any difference from the snapshot and reports whether there was one.
func (d *parityDisk) restore(t *testing.T) bool {
	t.Helper()
	now := d.read(t)
	changed := false
	for p, ent := range now {
		if want, ok := d.state[p]; !ok || want.dir != ent.dir {
			require.NoError(t, os.RemoveAll(filepath.Join(d.root, p)))
			changed = true
		}
	}
	// Directories first, so a file has somewhere to go.
	paths := make([]string, 0, len(d.state))
	for p := range d.state {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	for _, p := range paths {
		want := d.state[p]
		full := filepath.Join(d.root, p)
		if got, ok := now[p]; ok && got == want {
			continue
		}
		changed = true
		if want.dir {
			require.NoError(t, os.MkdirAll(full, 0o755))
			continue
		}
		require.NoError(t, os.MkdirAll(filepath.Dir(full), 0o755))
		require.NoError(t, os.WriteFile(full, d.bytes[p], 0o644))
		when := time.Unix(0, want.mod)
		require.NoError(t, os.Chtimes(full, when, when))
	}
	return changed
}
