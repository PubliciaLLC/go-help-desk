package capability_test

import (
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/capability"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/viewer"
)

var personas = []capability.Persona{
	capability.Anonymous, capability.Guest, capability.Requester,
	capability.CC, capability.Staff, capability.Admin,
}

// The eleven MCP tools, plus the two pseudo-entries the table uses for the
// switch and for tools/list.
var mcpNames = map[string]bool{
	"list_categories": true, "list_ticket_fields": true, "get_ticket": true,
	"create_ticket": true, "add_reply": true, "list_attachments": true,
	"create_follow_up": true, "assign_ticket": true, "update_ticket_status": true,
	"list_tickets": true, "list_statuses": true,
	"all": true, "tools/list": true,
}

// Gates the table names that the settings table does not have yet. Each is
// listed with who adds it; the test fails when the key appears, so the entry is
// removed rather than left to rot.
var pendingGates = map[string]string{}

func reachable(c capability.Cell) bool {
	switch c {
	case capability.Yes, capability.Own, capability.InScope, capability.SessionOnly, capability.Gated:
		return true
	}
	return false
}

func TestCapability_TableIsTotal(t *testing.T) {
	require.NotEmpty(t, capability.Rows())

	for c, rules := range capability.Rows() {
		require.Regexp(t, `^[a-z_]+(\.[a-z_]+)*$`, string(c), "a cap is a lower-case, dotted name")
		require.Len(t, rules, len(personas), "%s: one rule per persona", c)

		for i, p := range personas {
			r := rules[i]
			at := fmt.Sprintf("%s / %s", c, p)

			require.True(t, r.Cell >= capability.Refused && r.Cell <= capability.NoSuchDoor, "%s: a real cell, got %d", at, r.Cell)

			// Gate: one settings key. A Gated cell always has one; X			// InScope cell may (a staff cell that is open while a setting is on, and
			// still a session's or still the object check's); no other cell does.
			switch r.Cell {
			case capability.Gated:
				require.NotEmpty(t, r.Gate, "%s: Gated names its setting", at)
			case capability.SessionOnly, capability.InScope, capability.Own:
			default:
				require.Empty(t, r.Gate, "%s: a %s cell has no gate", at, r.Cell)
			}
			if r.Gate != "" {
				_, known := admin.Policy(r.Gate)
				if why, pending := pendingGates[r.Gate]; pending {
					require.False(t, known, "%s: %q now exists (%s); drop it from pendingGates", at, r.Gate, why)
				} else {
					require.True(t, known, "%s: gate %q is not a setting", at, r.Gate)
				}
			}

			// MCP: a tool name, only where the persona can reach the capability at
			// all, and never for the two personas that cannot hold an MCP session.
			if r.MCP != "" {
				require.True(t, mcpNames[r.MCP], "%s: %q is not a tool", at, r.MCP)
				require.True(t, reachable(r.Cell), "%s: a tool on a cell that refuses", at)
				require.GreaterOrEqual(t, i, int(capability.Requester), "%s: anonymous and guest callers have no MCP session", at)
			}

			// Why: staff and admin refusals and session-only cells, every gate,
			// and every capability a persona can reach without a tool.
			needsWhy := (r.Cell == capability.Refused || r.Cell == capability.SessionOnly) && (p == capability.Staff || p == capability.Admin)
			needsWhy = needsWhy || r.Cell == capability.Gated || r.Gate != ""
			needsWhy = needsWhy || (r.MCP == "" && reachable(r.Cell) && i >= int(capability.Requester))
			if needsWhy {
				require.NotEmpty(t, strings.TrimSpace(r.Why), "%s: says why", at)
			}

			// Msg are words for a refusal; nothing else has any.
			if r.Msg != "" {
				require.Contains(t, []capability.Cell{capability.Refused, capability.SessionOnly}, r.Cell, "%s: Msg on a cell that does not refuse", at)
			}
		}

		// Anonymous has no account, so none of the account-shaped cells.
		anon := rules[capability.Anonymous]
		require.NotContains(t, []capability.Cell{capability.Own, capability.InScope, capability.SessionOnly}, anon.Cell, "%s: anonymous", c)
	}
}

// Every Cap constant is a row and every row is a constant, so a capability
// cannot be added to the table without a name the route and tool maps can use.
func TestCapability_EveryConstantIsARow(t *testing.T) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "caps.go", nil, 0)
	require.NoError(t, err)

	var declared []string
	for _, d := range f.Decls {
		gd, ok := d.(*ast.GenDecl)
		if !ok || gd.Tok != token.CONST {
			continue
		}
		for _, spec := range gd.Specs {
			vs := spec.(*ast.ValueSpec)
			for _, v := range vs.Values {
				lit, ok := v.(*ast.BasicLit)
				require.True(t, ok, "caps.go holds string constants only")
				s, err := strconv.Unquote(lit.Value)
				require.NoError(t, err)
				declared = append(declared, s)
			}
		}
	}
	var rows []string
	for c := range capability.Rows() {
		rows = append(rows, string(c))
	}
	sort.Strings(declared)
	sort.Strings(rows)
	require.Equal(t, rows, declared)
}

// Requesters and staff see the tool counts DESIGN states: 9 and 11.
func TestCapability_ToolsPerPersona(t *testing.T) {
	tools := func(p capability.Persona) []string {
		seen := map[string]bool{}
		for _, rules := range capability.Rows() {
			if m := rules[p].MCP; m != "" && m != "all" && m != "tools/list" {
				seen[m] = true
			}
		}
		var out []string
		for m := range seen {
			out = append(out, m)
		}
		sort.Strings(out)
		return out
	}
	require.Len(t, tools(capability.Requester), 9, "%v", tools(capability.Requester))
	require.Len(t, tools(capability.Staff), 11, "%v", tools(capability.Staff))
	require.Equal(t, tools(capability.Staff), tools(capability.Admin))
	require.NotContains(t, tools(capability.Requester), "assign_ticket")
	require.NotContains(t, tools(capability.Requester), "update_ticket_status")
}

func TestPersonaOf(t *testing.T) {
	cases := []struct {
		name  string
		v     viewer.Viewer
		party capability.Party
		want  capability.Persona
	}{
		{"zero viewer", viewer.Viewer{}, capability.PartyNone, capability.Anonymous},
		{"guest", viewer.Viewer{Kind: viewer.Guest}, capability.PartyNone, capability.Guest},
		{"requester", viewer.Viewer{Kind: viewer.Requester}, capability.PartyNone, capability.Requester},
		{"requester machine", viewer.Viewer{Kind: viewer.Requester, Machine: true}, capability.PartyNone, capability.Requester},
		{"requester copied", viewer.Viewer{Kind: viewer.Requester}, capability.PartyCC, capability.CC},
		{"staff", viewer.Viewer{Kind: viewer.Staff}, capability.PartyNone, capability.Staff},
		// M4, a deliberate flip: a staff viewer copied on this ticket reads the CC
		// column. Access passes PartyCC only when the staff member is out of scope.
		{"staff copied reads the CC column", viewer.Viewer{Kind: viewer.Staff}, capability.PartyCC, capability.CC},
		{"admin", viewer.Viewer{Kind: viewer.Admin}, capability.PartyNone, capability.Admin},
		{"admin copied stays admin", viewer.Viewer{Kind: viewer.Admin}, capability.PartyCC, capability.Admin},
		{"a guest is not promoted by a party", viewer.Viewer{Kind: viewer.Guest}, capability.PartyCC, capability.Guest},
		{"unknown kind", viewer.Viewer{Kind: viewer.Kind(99)}, capability.PartyNone, capability.Anonymous},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, capability.PersonaOf(tc.v, tc.party))
		})
	}
}

// Off a ticket a CC is a requester (design §0): on these ten rows the CC column
// is the requester's cell, whole, so the CC reads what the requester reads.
func TestCapability_CCEqualsRequesterOffTicket(t *testing.T) {
	caps := []capability.Cap{
		capability.FieldsForm,
		capability.FieldsValuesAtCreate,
		capability.TicketCreate,
		capability.TicketCreateType,
		capability.TicketCreateItem,
		capability.TicketCreatePriority,
		capability.TicketCreateOnBehalf,
		capability.TicketCreatePhone,
		capability.TicketReopenClosed,
		capability.AccountAPIKeysListRevoke,
	}
	for _, c := range caps {
		req, ok := capability.Lookup(c, capability.Requester)
		require.True(t, ok, string(c))
		cc, ok := capability.Lookup(c, capability.CC)
		require.True(t, ok, string(c))
		require.Equal(t, req, cc, string(c))
	}
}

// On a ticket's own keys the CC column is the requester's cell or narrower. The
// three differences the design keeps on purpose are pinned by name: a CC may not
// follow up a Closed ticket, and may reply and attach where a requester may do
// so only as the reporter. Any other difference fails, so a wrong cell cannot go
// live unnoticed when the CC persona starts to read the table.
func TestCapability_CCColumnOnTicketKeysIsTheRequestersOrNarrower(t *testing.T) {
	intended := map[capability.Cap]capability.Cell{
		capability.TicketFollowUp:    capability.Refused,
		capability.TicketAttach:      capability.Yes,
		capability.TicketReplyPublic: capability.Yes,
	}
	checked := 0
	for _, c := range capability.Caps() {
		name := string(c)
		if !strings.HasPrefix(name, "ticket.") && !strings.HasPrefix(name, "fields.values.") {
			continue
		}
		checked++
		req, ok := capability.Lookup(c, capability.Requester)
		require.True(t, ok, name)
		cc, ok := capability.Lookup(c, capability.CC)
		require.True(t, ok, name)
		if want, ok := intended[c]; ok {
			require.Equal(t, capability.Own, req.Cell, name+": the requester is the reporter only")
			require.Equal(t, want, cc.Cell, name)
			continue
		}
		if cc == req {
			continue
		}
		require.Contains(t, []capability.Cell{capability.Refused, capability.NoSuchDoor}, cc.Cell,
			name+": the CC column is wider than the requester's on a ticket key")
	}
	require.Len(t, intended, 3)
	require.GreaterOrEqual(t, checked, 30, "the ticket keys were found")
}

func TestRequire_Semantics(t *testing.T) {
	staff := viewer.Viewer{Kind: viewer.Staff}
	admin := viewer.Viewer{Kind: viewer.Admin}
	requester := viewer.Viewer{Kind: viewer.Requester}
	machine := func(v viewer.Viewer) viewer.Viewer { v.Machine = true; return v }

	cases := []struct {
		name    string
		v       viewer.Viewer
		c       capability.Cap
		want    error // nil, or the sentinel the refusal wraps
		wantMsg string
	}{
		// Yes, Own and InScope pass: the object check decides.
		{"allowed", staff, capability.TicketCannedResponses, nil, ""},
		{"own", requester, capability.TicketRead, nil, ""},
		{"in scope", staff, capability.TicketAssign, nil, ""},
		{"allowed to a machine", machine(staff), capability.TicketCannedResponses, nil, ""},
		// Gated passes: the caller's own setting reader decides.
		{"gated", staff, capability.TicketReopenClosed, nil, ""},
		{"gated, mcp switch", requester, capability.MCPUse, nil, ""},
		// Refused and NoSuchDoor are refusals.
		{"refused", requester, capability.TicketAssign, capability.ErrForbidden, "you do not have permission to perform this action"},
		{"staff may file on behalf", staff, capability.TicketCreateOnBehalf, nil, ""},
		{"requester may not file on behalf", requester, capability.TicketCreateOnBehalf, capability.ErrForbidden, "only staff can file a ticket for someone else"},
		{"no such door: anonymous has no create", viewer.Viewer{}, capability.TicketCreate, capability.ErrForbidden, ""},
		{"no such door: a guest has no own list", viewer.Viewer{Kind: viewer.Guest}, capability.ListOwn, capability.ErrForbidden, ""},
		{"zero viewer is refused", viewer.Viewer{}, capability.TicketRead, capability.ErrForbidden, ""},
		{"refusal keeps the table's words (close)", staff, capability.TicketClose, capability.ErrForbidden, "only admins can close tickets"},
		{"refusal keeps the table's words (reopen)", requester, capability.TicketReopenClosed, capability.ErrForbidden, "users cannot directly reopen tickets"},
		{"admin may close", admin, capability.TicketClose, nil, ""},
		{"unknown capability is refused", admin, capability.Cap("no.such.cap"), capability.ErrForbidden, ""},
		// SessionOnly: a session passes, a machine credential is told to use one.
		{"session-only, session", staff, capability.TicketFollow, nil, ""},
		{"session-only, machine", machine(staff), capability.TicketFollow, capability.ErrSessionRequired, ""},
		{"session-only, admin machine", machine(admin), capability.AdminSettingsWrite, capability.ErrSessionRequired, ""},
		{"session-only, admin session", admin, capability.AdminSettingsWrite, nil, ""},
		{"a refused cell stays refused to a machine (requester, api key create)", machine(requester), capability.AccountAPIKeysCreate, capability.ErrForbidden, ""},
		// A requester through OAuth gets the requester cell.
		{"requester machine reads", machine(requester), capability.TicketRead, nil, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := capability.Require(tc.v, tc.c)
			if tc.want == nil {
				require.NoError(t, err)
				return
			}
			require.Error(t, err)
			require.ErrorIs(t, err, tc.want)
			other := capability.ErrSessionRequired
			if tc.want == capability.ErrSessionRequired {
				other = capability.ErrForbidden
			}
			require.False(t, errors.Is(err, other), "wraps only its own sentinel")

			var ref capability.Refusal
			require.True(t, errors.As(err, &ref), "a Refusal, so handleError can read its words")
			require.Equal(t, tc.c, ref.Cap)
			require.Equal(t, tc.wantMsg, ref.Msg)
		})
	}
}

// Whatever the cell, the table is read for the viewer's persona: staff and
// admin differ on the same capability.
func TestRequire_TheCellIsThePersonas(t *testing.T) {
	for c, rules := range capability.Rows() {
		for _, p := range []capability.Persona{capability.Anonymous, capability.Guest, capability.Requester, capability.Staff, capability.Admin} {
			v := viewer.Viewer{Kind: map[capability.Persona]viewer.Kind{
				capability.Anonymous: viewer.Anonymous, capability.Guest: viewer.Guest, capability.Requester: viewer.Requester,
				capability.Staff: viewer.Staff, capability.Admin: viewer.Admin,
			}[p]}
			session := capability.Require(v, c)
			v.Machine = true
			machine := capability.Require(v, c)

			switch rules[p].Cell {
			case capability.Refused, capability.NoSuchDoor:
				require.ErrorIs(t, session, capability.ErrForbidden, "%s/%s", c, p)
				require.ErrorIs(t, machine, capability.ErrForbidden, "%s/%s", c, p)
			case capability.SessionOnly:
				require.NoError(t, session, "%s/%s", c, p)
				require.ErrorIs(t, machine, capability.ErrSessionRequired, "%s/%s", c, p)
			default:
				require.NoError(t, session, "%s/%s", c, p)
				require.NoError(t, machine, "%s/%s", c, p)
			}
		}
	}
}

// A cell that carries a gate is closed while the setting is off, whatever kind
// of cell it is: a session-only cell with a gate (staff creating an API key) and
// an in-scope cell with one (the change history) refuse with the setting off,
// and a gate that is on leaves the cell's own answer, which for a session-only
// cell is still "use a session" to a machine.
func TestRequireWith_TheGateOfTheCell(t *testing.T) {
	staff := viewer.Viewer{Kind: viewer.Staff}
	admin := viewer.Viewer{Kind: viewer.Admin}
	requester := viewer.Viewer{Kind: viewer.Requester}
	machine := func(v viewer.Viewer) viewer.Viewer { v.Machine = true; return v }
	on := func(keys ...string) func(string) bool {
		return func(k string) bool {
			for _, want := range keys {
				if k == want {
					return true
				}
			}
			return false
		}
	}

	cases := []struct {
		name string
		v    viewer.Viewer
		c    capability.Cap
		open func(string) bool
		want error
	}{
		{"staff key create, setting off", staff, capability.AccountAPIKeysCreate, on(), capability.ErrForbidden},
		{"staff key create, setting on", staff, capability.AccountAPIKeysCreate, on("staff_can_create_api_keys"), nil},
		{"staff key create, setting on, a machine is told to use a session", machine(staff), capability.AccountAPIKeysCreate, on("staff_can_create_api_keys"), capability.ErrSessionRequired},
		{"staff key create, setting off, a machine is refused outright", machine(staff), capability.AccountAPIKeysCreate, on(), capability.ErrForbidden},
		{"admin key create has no gate", admin, capability.AccountAPIKeysCreate, on(), nil},
		{"requester key create is refused whatever is on", requester, capability.AccountAPIKeysCreate, on("staff_can_create_api_keys"), capability.ErrForbidden},
		{"staff change history, setting off", staff, capability.TicketAuditDiff, on(), capability.ErrForbidden},
		{"staff change history, setting on", staff, capability.TicketAuditDiff, on("staff_can_view_ticket_change_history"), nil},
		{"staff change history, the other setting does not open it", staff, capability.TicketAuditDiff, on("staff_can_view_follow_audit"), capability.ErrForbidden},
		{"admin change history has no gate", admin, capability.TicketAuditDiff, on(), nil},
		{"staff follow audit, setting off", staff, capability.TicketAuditFollow, on(), capability.ErrForbidden},
		{"staff follow audit, setting on", staff, capability.TicketAuditFollow, on("staff_can_view_follow_audit"), nil},
		{"a Gated cell is closed when its setting is off", requester, capability.MCPUse, on(), capability.ErrForbidden},
		{"a Gated cell is open when its setting is on", requester, capability.MCPUse, on("mcp_enabled"), nil},
		{"a cell with no gate never asks", staff, capability.TicketCannedResponses, on(), nil},
		{"nil reader is Require: the caller's own reader decides", staff, capability.AccountAPIKeysCreate, nil, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := capability.RequireWith(tc.v, tc.c, tc.open)
			if tc.want == nil {
				require.NoError(t, err)
				return
			}
			require.ErrorIs(t, err, tc.want)
			var ref capability.Refusal
			require.True(t, errors.As(err, &ref))
			require.Equal(t, tc.c, ref.Cap)
		})
	}
}

// Total over the table: every cell with a gate is closed to its persona while
// the gate is off, and answers as Require does while it is on.
func TestRequireWith_EveryGateIsAsked(t *testing.T) {
	kinds := map[capability.Persona]viewer.Kind{
		capability.Guest: viewer.Guest, capability.Requester: viewer.Requester,
		capability.Staff: viewer.Staff, capability.Admin: viewer.Admin,
	}
	gated := 0
	for c, rules := range capability.Rows() {
		for p, k := range kinds {
			r := rules[p]
			if r.Gate == "" {
				continue
			}
			gated++
			v := viewer.Viewer{Kind: k}
			asked := ""
			err := capability.RequireWith(v, c, func(key string) bool { asked = key; return false })
			require.ErrorIs(t, err, capability.ErrForbidden, "%s/%s: gate off refuses", c, p)
			require.Equal(t, r.Gate, asked, "%s/%s: asks its own key", c, p)
			require.Equal(t, capability.Require(v, c),
				capability.RequireWith(v, c, func(string) bool { return true }), "%s/%s: gate on is Require", c, p)
		}
	}
	require.Greater(t, gated, 4, "the table has gated cells to test")
}

func TestAllowed(t *testing.T) {
	staff := viewer.Viewer{Kind: viewer.Staff}
	require.True(t, capability.Allowed(staff, capability.TicketCannedResponses))
	require.False(t, capability.Allowed(viewer.Viewer{Kind: viewer.Requester}, capability.TicketAssign))
	require.False(t, capability.Allowed(viewer.Viewer{}, capability.TicketRead), "the zero viewer is refused")
	require.False(t, capability.Allowed(staff, capability.Cap("no.such.cap")))
	m := staff
	m.Machine = true
	require.False(t, capability.Allowed(m, capability.TicketFollow), "a session-only cell is not allowed to a machine")
	require.True(t, capability.Allowed(staff, capability.TicketFollow))
	// Allowed is Require(v, c) == nil, over the whole table.
	for c := range capability.Rows() {
		for _, k := range []viewer.Kind{viewer.Anonymous, viewer.Guest, viewer.Requester, viewer.Staff, viewer.Admin} {
			v := viewer.Viewer{Kind: k}
			require.Equal(t, capability.Require(v, c) == nil, capability.Allowed(v, c), "%s/%d", c, k)
		}
	}
}

// The table is read through accessors and cannot be written by an importer: a
// copy that is changed leaves the table as it was.
func TestCapability_AccessorsAreReadOnly(t *testing.T) {
	rows := capability.Rows()
	n := len(rows)
	rows[capability.TicketAssign] = [6]capability.Rule{}
	delete(rows, capability.TicketRead)
	cl := rows[capability.TicketClose]
	cl[capability.Admin].Cell = capability.Refused
	rows[capability.TicketClose] = cl
	require.Len(t, capability.Rows(), n)
	require.NoError(t, capability.Require(viewer.Viewer{Kind: viewer.Staff}, capability.TicketAssign))
	require.NoError(t, capability.Require(viewer.Viewer{Kind: viewer.Admin}, capability.TicketClose))

	r, ok := capability.Lookup(capability.TicketAssign, capability.Staff)
	require.True(t, ok)
	require.Equal(t, capability.InScope, r.Cell)
	_, ok = capability.Lookup(capability.Cap("no.such.cap"), capability.Staff)
	require.False(t, ok)
	_, ok = capability.Lookup(capability.TicketAssign, capability.Persona(99))
	require.False(t, ok)

	caps := capability.Caps()
	require.Len(t, caps, n)
	require.True(t, sort.SliceIsSorted(caps, func(i, j int) bool { return caps[i] < caps[j] }), "Caps is sorted, so goldens read the same every run")
}

// The words the close handler has always said to anybody who is not an admin
// live on every non-admin cell, so a door that asks Require keeps the sentence.
func TestCapability_CloseWordsOnEveryRefusedCell(t *testing.T) {
	const words = "only admins can close tickets"
	for _, p := range []capability.Persona{capability.Requester, capability.CC, capability.Staff} {
		r, ok := capability.Lookup(capability.TicketClose, p)
		require.True(t, ok)
		require.Equal(t, capability.Refused, r.Cell, p.String())
		require.Equal(t, words, r.Msg, p.String())
	}
	err := capability.Require(viewer.Viewer{Kind: viewer.Requester}, capability.TicketClose)
	var ref capability.Refusal
	require.True(t, errors.As(err, &ref))
	require.Equal(t, words, ref.Msg)
}

// The words a requester is told when they try to edit a custom field live on the
// cell too: the table is where the matrix reads them, and respond.go writes the
// cell's words for a refusal it is handed untouched.
func TestCapability_FieldEditWordsOnTheRequesterAndCCCells(t *testing.T) {
	const words = "only staff can edit custom fields"
	for _, p := range []capability.Persona{capability.Requester, capability.CC} {
		r, ok := capability.Lookup(capability.FieldsValuesWrite, p)
		require.True(t, ok)
		require.Equal(t, capability.Refused, r.Cell, p.String())
		require.Equal(t, words, r.Msg, p.String())
	}
	err := capability.Require(viewer.Viewer{Kind: viewer.Requester}, capability.FieldsValuesWrite)
	var ref capability.Refusal
	require.True(t, errors.As(err, &ref))
	require.Equal(t, words, ref.Msg)
}

// The sub-gates the DESIGN row names live on the cell, not only in its prose.
func TestCapability_GatesOnTheCell(t *testing.T) {
	cases := []struct {
		c    capability.Cap
		p    capability.Persona
		cell capability.Cell
		gate string
	}{
		{capability.AccountAPIKeysCreate, capability.Staff, capability.SessionOnly, "staff_can_create_api_keys"},
		// What the audit feed carries, not who may open it: the doors (ticket.history,
		// ticket.audit) have no gate (TestRouteCaps_TheDoorsTheReviewsFound).
		{capability.TicketAuditDiff, capability.Staff, capability.Gated, "staff_can_view_ticket_change_history"},
		{capability.TicketAuditFollow, capability.Staff, capability.Gated, "staff_can_view_follow_audit"},
	}
	for _, tc := range cases {
		r, ok := capability.Lookup(tc.c, tc.p)
		require.True(t, ok)
		require.Equal(t, tc.cell, r.Cell, "%s/%s", tc.c, tc.p)
		require.Equal(t, tc.gate, r.Gate, "%s/%s", tc.c, tc.p)
	}
}

// The words a refusal is said in are the table's. A door that asks Require
// hands the cell's words on untouched, so the matrix and the MCP tool filter
// read the same sentences the REST doors say. The four sentences the doors used
// to keep are gone from them; this does not say that no copy of any sentence is
// left in the code: "only staff can edit custom fields" is still in
// customfield/viewer_rules.go (onlyStaffEdit), and the generic sentence is typed
// in server/respond.go (twice), mcp/server.go (forbiddenMessage) and table.go
// (genericWords), for the cells and refusals that carry no words of their own.
func TestCapability_RefusalWordsOnTheCells(t *testing.T) {
	const generic = "you do not have permission to perform this action"
	cases := []struct {
		c     capability.Cap
		who   []capability.Persona
		words string
	}{
		{capability.TicketReplyInternal, []capability.Persona{capability.Guest, capability.Requester, capability.CC}, "only staff can post internal notes"},
		{capability.TicketCreateOnBehalf, []capability.Persona{capability.Guest, capability.Requester}, "only staff can file a ticket for someone else"},
		{capability.TicketReclassify, []capability.Persona{capability.Guest, capability.Requester, capability.CC}, "only staff can reclassify tickets"},
		{capability.TicketAssign, []capability.Persona{capability.Guest, capability.Requester, capability.CC}, generic},
		{capability.TicketStatus, []capability.Persona{capability.Guest, capability.Requester, capability.CC}, generic},
	}
	kinds := map[capability.Persona]viewer.Kind{
		capability.Guest: viewer.Guest, capability.Requester: viewer.Requester,
	}
	for _, tc := range cases {
		for _, p := range tc.who {
			r, ok := capability.Lookup(tc.c, p)
			require.True(t, ok)
			require.Equal(t, capability.Refused, r.Cell, "%s/%s", tc.c, p)
			require.Equal(t, tc.words, r.Msg, "%s/%s", tc.c, p)
			if k, ok := kinds[p]; ok {
				var ref capability.Refusal
				require.True(t, errors.As(capability.Require(viewer.Viewer{Kind: k}, tc.c), &ref), "%s/%s", tc.c, p)
				require.Equal(t, tc.words, ref.Msg, "%s/%s", tc.c, p)
			}
		}
	}
}

// Linking is staff's, and a staff member out of scope never reaches the route:
// requireTicketAccess answers 404 first. So the staff cell is the object check's
// (InScope), not a plain yes the matrix would hold to a 2xx.
func TestCapability_LinksWriteIsInScopeForStaff(t *testing.T) {
	for _, p := range []capability.Persona{capability.Staff} {
		r, ok := capability.Lookup(capability.TicketLinksWrite, p)
		require.True(t, ok)
		require.Equal(t, capability.InScope, r.Cell, p.String())
	}
	r, _ := capability.Lookup(capability.TicketLinksWrite, capability.Admin)
	require.Equal(t, capability.Yes, r.Cell, "an administrator is never out of scope")
	for _, p := range []capability.Persona{capability.Anonymous, capability.Guest, capability.Requester, capability.CC} {
		r, _ := capability.Lookup(capability.TicketLinksWrite, p)
		require.Equal(t, capability.Refused, r.Cell, p.String())
	}
}

// The routes that H5.1's first table has no row for (28 of the router's 199) get
// theirs: one capability per kind of route, with the cells the contract gives
// them. A public route does not look at who is calling, so its cells say the
// same for everybody.
func TestCapability_RowsForTheRoutesWithNone(t *testing.T) {
	all := func(c capability.Cell) [6]capability.Cell { return [6]capability.Cell{c, c, c, c, c, c} }
	cases := []struct {
		c     capability.Cap
		cells [6]capability.Cell // anonymous, guest, requester, cc, staff, admin
		gate  string             // on every reachable cell
		why   string             // a word the reason must contain
	}{
		{capability.PublicSite, all(capability.Yes), "", ""},
		{capability.SetupStatus, all(capability.Yes), "", ""},
		{capability.SetupRun, all(capability.Yes), "", "409"},
		{capability.AuthSignIn, all(capability.Yes), "", ""},
		{capability.AuthSignUp, all(capability.Gated), "self_signup_enabled", "signup_disabled"},
		{capability.AuthSignOut, all(capability.Yes), "", ""},
		{capability.AuthSecondFactor, [6]capability.Cell{capability.Refused, capability.Refused, capability.SessionOnly, capability.SessionOnly, capability.SessionOnly, capability.SessionOnly}, "", "half"},
		{capability.AuthOAuthToken, all(capability.Yes), "", ""},
		{capability.GroupsList, [6]capability.Cell{capability.Refused, capability.Refused, capability.Refused, capability.Refused, capability.Yes, capability.Yes}, "", ""},
		{capability.GuestResend, all(capability.Gated), "guest_submission_enabled", "404"},
		{capability.TagsList, [6]capability.Cell{capability.Refused, capability.Refused, capability.Refused, capability.Refused, capability.Yes, capability.Yes}, "", "no ticket"},
		{capability.AdminAudit, [6]capability.Cell{capability.Refused, capability.Refused, capability.Refused, capability.Refused, capability.Refused, capability.Yes}, "", ""},
		{capability.AdminOtherSession, [6]capability.Cell{capability.Refused, capability.Refused, capability.Refused, capability.Refused, capability.Refused, capability.SessionOnly}, "", "machine"},
	}
	for _, tc := range cases {
		for i, p := range personas {
			r, ok := capability.Lookup(tc.c, p)
			require.True(t, ok, "%s is a row", tc.c)
			require.Equal(t, tc.cells[i], r.Cell, "%s / %s", tc.c, p)
			if reachable(r.Cell) {
				require.Equal(t, tc.gate, r.Gate, "%s / %s", tc.c, p)
				require.Empty(t, r.MCP, "%s / %s: none of these has a tool", tc.c, p)
				if i >= int(capability.Requester) || r.Gate != "" {
					require.NotEmpty(t, r.Why, "%s / %s", tc.c, p)
					require.Contains(t, r.Why, tc.why, "%s / %s", tc.c, p)
				}
			}
		}
	}
}
