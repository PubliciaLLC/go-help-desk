package capability_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/capability"
)

func isRow(c capability.Cap) bool {
	_, ok := capability.Rows()[c]
	return ok
}

// Every route names at least one capability, every capability a route or a tool
// names is a row of the table, and the tools' two maps name the same tools. The
// half that walks the router is in package server (capability_routes_test.go).
func TestCapability_EveryRouteAndToolHasACap(t *testing.T) {
	require.NotEmpty(t, capability.RouteCaps)
	for key, caps := range capability.RouteCaps {
		require.NotEmpty(t, caps, "%s names no capability", key)
		seen := map[capability.Cap]bool{}
		for _, c := range caps {
			require.True(t, isRow(c), "%s names %q, which is not a row of the table", key, c)
			require.False(t, seen[c], "%s names %s twice", key, c)
			seen[c] = true
		}
	}

	require.NotEmpty(t, capability.ToolCaps)
	for tool, c := range capability.ToolCaps {
		require.True(t, isRow(c), "tool %s names %q, which is not a row of the table", tool, c)
		_, ok := capability.ToolScopes[tool]
		require.True(t, ok, "tool %s has a capability and no scope", tool)
	}
	for tool := range capability.ToolScopes {
		_, ok := capability.ToolCaps[tool]
		require.True(t, ok, "tool %s has a scope and no capability", tool)
	}

	// The table's MCP column and ToolCaps name the same tools: a tool the table
	// mentions has a capability, and a tool with a capability is in some row.
	inTable := map[string]bool{}
	for _, rules := range capability.Rows() {
		for _, r := range rules {
			if r.MCP != "" && r.MCP != "all" && r.MCP != "tools/list" {
				inTable[r.MCP] = true
			}
		}
	}
	for tool := range inTable {
		_, ok := capability.ToolCaps[tool]
		require.True(t, ok, "the table names the tool %s, which has no ToolCaps entry", tool)
	}
	for tool := range capability.ToolCaps {
		require.True(t, inTable[tool], "ToolCaps has %s, which no row of the table names", tool)
	}
}

// A variant is a route called a particular way, spelled "key#name". It has the
// route it varies, and a name.
func TestCapability_VariantsHaveTheirRoute(t *testing.T) {
	variants := 0
	for key := range capability.RouteCaps {
		route, variant, isVariant := strings.Cut(key, "#")
		if !isVariant {
			continue
		}
		variants++
		require.NotEmpty(t, variant, "%s: a variant has a name", key)
		_, ok := capability.RouteCaps[route]
		require.True(t, ok, "%s: the route %s has no entry of its own", key, route)
		require.NotContains(t, variant, "#", "%s", key)
	}
	require.Positive(t, variants)
}

// A capability no route and no tool names is a row nobody reads. These three
// are named by something else, and each says what; the list must stay true.
var noDoor = map[capability.Cap]string{
	capability.MCPUse:        "served by /mcp, which is not under /api/v1: the switch is mcp_enabled",
	capability.MCPToolsList:  "the MCP tools/list answer: counted by the tool filter, not a route",
	capability.ListRelation:  "the picker's relation= variant: WP-12 adds its route",
	capability.AccountCCLink: "POST /me/cc-link: WP-19 adds its route",
}

func TestCapability_NoOrphanRows(t *testing.T) {
	used := map[capability.Cap]bool{}
	for _, caps := range capability.RouteCaps {
		for _, c := range caps {
			used[c] = true
		}
	}
	for _, c := range capability.ToolCaps {
		used[c] = true
	}
	for _, c := range capability.Caps() {
		if why, exempt := noDoor[c]; exempt {
			require.False(t, used[c], "%s is named by a route or a tool now; drop it from noDoor (%s)", c, why)
			continue
		}
		require.True(t, used[c], "%s is a row of the table that no route and no tool names", c)
	}
}

func TestReachOf(t *testing.T) {
	cases := []struct {
		key  string
		want capability.Reach
	}{
		// A route anybody may call, with or without a credential.
		{"GET /api/v1/site", capability.Reach{Anonymous: true, Guest: true, Session: true, Machine: true}},
		// Machine routes: the door cap says staff may, by object check.
		{"GET /api/v1/tickets/{id}", capability.Reach{Guest: true, Session: true, Machine: true}},
		// Session-only: a session reaches it, a machine credential does not.
		{"PUT /api/v1/tickets/{id}/follow", capability.Reach{Session: true}},
		// The second factor is the half-signed-in session's.
		{"POST /api/v1/auth/local/mfa/verify", capability.Reach{Session: true}},
		// Admin only, machine allowed.
		{"GET /api/v1/admin/audit", capability.Reach{Session: true, Machine: true}},
		// A variant is read by its own door cap: a phone filing is a human channel, so
		// the cell is session-only (a machine credential is answered 400 bad_request, a
		// declared Exception) although its route takes machines.
		{"POST /api/v1/tickets#phone", capability.Reach{Session: true}},
		// A variant is no wider than its route: catalogue.items lets a guest and a
		// caller with no credential in, and GET /tickets answers both 401.
		{"GET /api/v1/tickets#?item_id=", capability.Reach{Session: true, Machine: true}},
		// The guest form is called with no credential and read as the guest.
		{"GET /api/v1/guest/fields", capability.Reach{Anonymous: true, Guest: true, Session: true, Machine: true}},
	}
	for _, tc := range cases {
		got, ok := capability.ReachOf(tc.key)
		require.True(t, ok, tc.key)
		require.Equal(t, tc.want, got, tc.key)
	}
	_, ok := capability.ReachOf("GET /api/v1/no/such/route")
	require.False(t, ok)
}

// AnonymousAs names the routes called with no credential whose door cap is
// written for the guest, not for the nobody the first column is.
func TestCapability_AnonymousAsNamesRealPublicRoutes(t *testing.T) {
	require.NotEmpty(t, capability.AnonymousAs)
	for key, p := range capability.AnonymousAs {
		caps, ok := capability.RouteCaps[key]
		require.True(t, ok, "%s is not a route", key)
		require.Equal(t, capability.Guest, p, "%s", key)
		r, _ := capability.Lookup(caps[0], capability.Anonymous)
		require.False(t, reachableCell(r.Cell), "%s: the anonymous cell of %s already answers; the entry is not needed", key, caps[0])
	}
}

func reachableCell(c capability.Cell) bool {
	switch c {
	case capability.Yes, capability.Own, capability.InScope, capability.Gated:
		return true
	}
	return false
}

// A declared exception names a real key, a capability that key exercises and a
// persona; it says what the door answers, why, and when. The "when" is a state
// some run of the matrix is in: a condition no profile and no base run satisfies
// is an exception nobody can exercise.
func TestCapability_ExceptionsNameRealCells(t *testing.T) {
	require.NotEmpty(t, capability.Exceptions)
	runs := []string{capability.BaseProfile}
	for _, p := range capability.Profiles {
		runs = append(runs, p.Name)
	}
	seen := map[string]bool{}
	for _, e := range capability.Exceptions {
		at := e.Route + " / " + string(e.Cap)
		caps, ok := capability.RouteCaps[e.Route]
		require.True(t, ok, "%s: not a route key", at)
		require.Contains(t, caps, e.Cap, "%s: the key does not exercise that capability", at)
		require.True(t, e.Persona == capability.EveryPersona || (e.Persona >= capability.Anonymous && e.Persona <= capability.Admin), "%s: persona", at)
		require.NotEmpty(t, e.Answer, at)
		require.Regexp(t, `^(2xx|[1-5][0-9][0-9](:[a-z_]+)?)$`, e.Answer, "%s: the golden's class spelling", at)
		require.NotEmpty(t, strings.TrimSpace(e.Why), "%s: says why", at)
		id := fmt.Sprintf("%s / %s / %s / machine=%v / %+v / %s", e.Route, e.Cap, e.Persona, e.Machine, e.When, e.Answer)
		require.False(t, seen[id], "%s declared twice", id)
		seen[id] = true

		// Some run puts some persona it is about in the state it names.
		held := false
		for _, run := range runs {
			for p := capability.Anonymous; p <= capability.Admin; p++ {
				held = held || e.Holds(run, p)
			}
		}
		require.True(t, held, "%s: no run is in the state %+v; nothing can exercise this exception", at, e.When)
	}
	for _, q := range capability.Quirks {
		caps, ok := capability.RouteCaps[q.Route]
		require.True(t, ok, "quirk %s: not a route key", q.Route)
		require.Contains(t, caps, q.Cap, "quirk %s: the key does not exercise %s", q.Route, q.Cap)
		require.NotEmpty(t, strings.TrimSpace(q.Why), "quirk %s says why", q.Route)
	}
}

// The profiles are the settings the matrix flips: each flips real settings and
// says why. That every gate a cell carries is seen both open and closed by some
// run is TestGateOpen_EveryGatedCellHasBothStates; that every flip a profile
// makes is one GateOpen reports is TestGateOpen_ReportsEveryFlipAProfileMakes.
func TestCapability_ProfilesFlipRealSettings(t *testing.T) {
	names := map[string]bool{}
	for _, p := range capability.Profiles {
		require.NotEmpty(t, p.Name)
		require.NotEqual(t, capability.BaseProfile, p.Name, "the base is not a profile")
		require.False(t, names[p.Name], "profile %s twice", p.Name)
		names[p.Name] = true
		require.NotEmpty(t, p.Sets, "%s flips something", p.Name)
		require.NotEmpty(t, strings.TrimSpace(p.Why), "%s says why", p.Name)
		for key, value := range p.Sets {
			_, ok := admin.Policy(key)
			require.True(t, ok, "%s flips %q, which is not a setting", p.Name, key)
			require.NotEmpty(t, value, "%s / %s", p.Name, key)
			require.True(t, json.Valid([]byte(value)), "%s / %s: %q is not the JSON PATCH /admin/settings takes", p.Name, key, value)
		}
	}

	// The nine profiles the contract names, the three it forgot (the staff
	// sub-gates) and the admin value of the reopen policy.
	for _, n := range []string{"scope_on", "available_staff", "guests_on", "guests_attach", "guests_types_items", "users_items", "mcp_off", "sla_on", "reopen_staff", "reopen_admin", "history_on", "follow_audit_on", "staff_keys_on"} {
		require.True(t, names[n], "profile %s", n)
	}
}

// An Exception holds for the persona it names (EveryPersona: any) and where its
// gates read as it says, in the run asked about, and nowhere else.
func TestException_HoldsOnlyWhereItsConditionIs(t *testing.T) {
	e := capability.Exception{Persona: capability.Staff, When: capability.Condition{
		Gates: []capability.GateState{{Gate: "closed_reopen_policy", Open: false}}}}
	require.True(t, e.Holds(capability.BaseProfile, capability.Staff))
	require.False(t, e.Holds(capability.BaseProfile, capability.Admin), "another persona")
	require.False(t, e.Holds("reopen_staff", capability.Staff), "the gate is open there")
	require.True(t, e.Holds("reopen_admin", capability.Staff), "an administrators-only policy is closed to staff")

	every := capability.Exception{Persona: capability.EveryPersona, When: capability.Condition{
		Gates: []capability.GateState{{Gate: "mcp_enabled", Open: false}}}}
	require.True(t, every.Holds("mcp_off", capability.Anonymous))
	require.True(t, every.Holds("mcp_off", capability.Admin))
	require.False(t, every.Holds(capability.BaseProfile, capability.Admin))

	require.True(t, capability.Exception{Persona: capability.Guest}.Holds("guests_on", capability.Guest), "no condition holds always")
}
