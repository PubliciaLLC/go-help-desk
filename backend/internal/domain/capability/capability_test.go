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
var pendingGates = map[string]string{
	"mcp_enabled": "H4 F3 adds KeyMCPEnabled and its settingPolicy row",
}

func reachable(c capability.Cell) bool {
	switch c {
	case capability.Allowed, capability.Own, capability.InScope, capability.SessionOnly, capability.Gated:
		return true
	}
	return false
}

func TestCapability_TableIsTotal(t *testing.T) {
	require.NotEmpty(t, capability.Table)

	for c, rules := range capability.Table {
		require.Regexp(t, `^[a-z_]+(\.[a-z_]+)*$`, string(c), "a cap is a lower-case, dotted name")
		require.Len(t, rules, len(personas), "%s: one rule per persona", c)

		for i, p := range personas {
			r := rules[i]
			at := fmt.Sprintf("%s / %s", c, p)

			require.True(t, r.Cell >= capability.Refused && r.Cell <= capability.NoSuchDoor, "%s: a real cell, got %d", at, r.Cell)

			// Gate: one settings key, exactly when the cell is Gated.
			if r.Cell == capability.Gated {
				require.NotEmpty(t, r.Gate, "%s: Gated names its setting", at)
				_, known := admin.Policy(r.Gate)
				if why, pending := pendingGates[r.Gate]; pending {
					require.False(t, known, "%s: %q now exists (%s); drop it from pendingGates", at, r.Gate, why)
				} else {
					require.True(t, known, "%s: gate %q is not a setting", at, r.Gate)
				}
			} else {
				require.Empty(t, r.Gate, "%s: only a Gated cell has a gate", at)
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
			needsWhy = needsWhy || r.Cell == capability.Gated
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
	for c := range capability.Table {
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
		for _, rules := range capability.Table {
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
		{"staff who is also copied stays staff", viewer.Viewer{Kind: viewer.Staff}, capability.PartyCC, capability.Staff},
		{"admin", viewer.Viewer{Kind: viewer.Admin}, capability.PartyNone, capability.Admin},
		{"a guest is not promoted by a party", viewer.Viewer{Kind: viewer.Guest}, capability.PartyCC, capability.Guest},
		{"unknown kind", viewer.Viewer{Kind: viewer.Kind(99)}, capability.PartyNone, capability.Anonymous},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, capability.PersonaOf(tc.v, tc.party))
		})
	}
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
		// Allowed, Own and InScope pass: the object check decides.
		{"allowed", staff, capability.TicketCannedResponses, nil, ""},
		{"own", requester, capability.TicketRead, nil, ""},
		{"in scope", staff, capability.TicketAssign, nil, ""},
		{"allowed to a machine", machine(staff), capability.TicketCannedResponses, nil, ""},
		// Gated passes: the caller's own setting reader decides.
		{"gated", staff, capability.TicketReopenClosed, nil, ""},
		{"gated, mcp switch", requester, capability.MCPUse, nil, ""},
		// Refused and NoSuchDoor are refusals.
		{"refused", requester, capability.TicketAssign, capability.ErrForbidden, ""},
		{"staff may file on behalf", staff, capability.TicketCreateOnBehalf, nil, ""},
		{"requester may not file on behalf", requester, capability.TicketCreateOnBehalf, capability.ErrForbidden, ""},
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
		{"session-only is still refused to who may not", machine(requester), capability.AccountAPIKeysCreate, capability.ErrForbidden, ""},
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
	for c, rules := range capability.Table {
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
