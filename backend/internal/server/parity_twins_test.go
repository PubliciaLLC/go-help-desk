package server_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/capability"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/capability/captest"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/customfield"
)

// The twins (DESIGN H5.4, captest.Twins): every MCP tool has a REST route that
// answers the same question, and the two must not disagree about who may see what.
// For each tool call of the MCP matrix and each caller, the tool's answer is held
// to its twin's: the same decision (a tool answers when the route does and refuses
// when it refuses), and, when both answer, the same values. A value that differs
// is allowed only where the Twin declares the difference (Twin.Differs, with its
// Why) and only where this file says which paths that difference is: nothing else.
//
// The two sides run from the same state (each in a savepoint of its own), as the
// same caller, with the arguments the REST variant's body gives; a thing a write
// makes (an id, a tracking number, a time) is not a value to compare, and is
// normalised on both sides.

// ---- A view of an answer, flattened --------------------------------------------

// twinFlatten is a JSON answer as path -> value, for comparing two answers by
// value. An object's members are named; a list's elements are named by their
// identity (id, field_def_id, or the pair source_id/target_id), else by position.
// Null, an empty list and an empty object are not values: an answer that omits an
// empty collection and one that spells it [] say the same thing.
func twinFlatten(raw []byte) (map[string]string, error) {
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil, err
	}
	out := map[string]string{}
	twinWalk(v, "", out)
	return out, nil
}

func twinWalk(v any, path string, out map[string]string) {
	switch x := v.(type) {
	case nil:
	case map[string]any:
		for k, val := range x {
			twinWalk(val, twinJoin(path, k), out)
		}
	case []any:
		for i, el := range x {
			name := fmt.Sprintf("%d", i)
			if m, ok := el.(map[string]any); ok {
				if id := twinIdentity(m); id != "" {
					name = id
				}
			}
			twinWalk(el, path+"["+name+"]", out)
		}
	default:
		raw, _ := json.Marshal(x)
		out[path] = string(raw)
	}
}

func twinJoin(path, k string) string {
	if path == "" {
		return k
	}
	return path + "." + k
}

// twinIdentity is what names a list element.
func twinIdentity(m map[string]any) string {
	for _, k := range []string{"id", "field_def_id"} {
		if s, ok := m[k].(string); ok {
			return s
		}
	}
	if s, ok := m["source_id"].(string); ok {
		if t, ok := m["target_id"].(string); ok {
			return s + ">" + t
		}
	}
	return ""
}

// twinDiff is every path on which the two answers differ, by what is on each side.
type twinDiff struct {
	Path       string
	Tool, REST string // "" for absent
}

func (d twinDiff) String() string {
	switch {
	case d.Tool == "":
		return fmt.Sprintf("%s: only in REST (%s)", d.Path, d.REST)
	case d.REST == "":
		return fmt.Sprintf("%s: only in the tool (%s)", d.Path, d.Tool)
	}
	return fmt.Sprintf("%s: tool %s, REST %s", d.Path, d.Tool, d.REST)
}

func twinCompare(tool, rest map[string]string) []twinDiff {
	var out []twinDiff
	for p, tv := range tool {
		if rv, ok := rest[p]; !ok {
			out = append(out, twinDiff{Path: p, Tool: tv})
		} else if rv != tv {
			out = append(out, twinDiff{Path: p, Tool: tv, REST: rv})
		}
	}
	for p, rv := range rest {
		if _, ok := tool[p]; !ok {
			out = append(out, twinDiff{Path: p, REST: rv})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out
}

// ---- The two sides --------------------------------------------------------------

// twinRun runs a call on each surface as the caller.
type twinRun struct {
	e *parityEnv
	m *parityMCP
}

// twinREST is what the REST twin of a call answers, as one view in the tool's own
// shape, with the class it answered. A part of a call that is several routes (the
// thread, the links) that REST refuses is left out of the view, so the tool's
// answer having it is a difference.
type twinREST struct {
	Class   string
	Message string // the error envelope's message, "" when the answer is not an error
	View    []byte // JSON, the tool's shape
	// Dropped is how many entries the view cut to the tool's declared narrowing.
	Dropped int
}

func (tw *twinRun) get(c parityCaller, path string) parityResult {
	var res parityResult
	tw.e.savepointed(func() {
		res = tw.e.send(c, parityReq{Method: http.MethodGet, Path: path})
	})
	return res
}

// restRow sends the key's REST request as the caller (the request the REST matrix
// sends), in a savepoint.
func (tw *twinRun) restRow(c parityCaller, key string) parityResult {
	pr, ok := parityRequest(key, c, tw.e.fx)
	if !ok {
		panic("twin key is skipped: " + key)
	}
	var res parityResult
	tw.e.savepointed(func() { res = tw.e.send(c, pr) })
	return res
}

func twinClass(res parityResult) (class, msg string) {
	class, _ = parityClassify(res.Status, res.Body)
	var env struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	_ = json.Unmarshal(res.Body, &env)
	return class, env.Error.Message
}

// restFor is the REST twin of the key's call, as the caller, in the tool's shape.
func (tw *twinRun) restFor(c parityCaller, k mcpKey) twinREST {
	fx := tw.e.fx
	one := func(res parityResult) twinREST {
		class, msg := twinClass(res)
		return twinREST{Class: class, Message: msg, View: res.Body}
	}
	switch k.Tool {
	case "get_ticket":
		top := tw.restRow(c, "GET /api/v1/tickets/{id}")
		out := one(top)
		if out.Class != "2xx" {
			return out
		}
		var view map[string]json.RawMessage
		if err := json.Unmarshal(top.Body, &view); err != nil {
			panic(err)
		}
		parts := []struct{ name, key string }{{"custom_fields", "GET /api/v1/tickets/{id}/custom-fields"}}
		if k.Key == "get_ticket" {
			parts = append(parts, struct{ name, key string }{"replies", "GET /api/v1/tickets/{id}/replies"},
				struct{ name, key string }{"links", "GET /api/v1/tickets/{id}/links"})
		}
		for _, p := range parts {
			res := tw.restRow(c, p.key)
			if class, _ := twinClass(res); class != "2xx" {
				continue
			}
			view[p.name] = res.Body
		}
		out.View, _ = json.Marshal(view)
		return out
	case "list_categories":
		return tw.categoriesView(c, k)
	case "list_ticket_fields":
		res := tw.get(c, "/api/v1/tickets/fields?category_id="+parityID(fx.tree.cat)+"&type_id="+parityID(fx.tree.typ)+"&item_id="+parityID(fx.tree.item))
		out := one(res)
		if out.Class != "2xx" {
			return out
		}
		var rows []struct {
			FieldDef struct {
				ID     string `json:"id"`
				Name   string `json:"name"`
				Type   string `json:"field_type"`
				Active bool   `json:"active"`
				Max    int    `json:"effective_max_length"`
			} `json:"field_def"`
			Scope    string `json:"scope_type"`
			Visible  bool   `json:"visible_on_new"`
			Required bool   `json:"required_on_new"`
		}
		if err := json.Unmarshal(res.Body, &rows); err != nil {
			panic(err)
		}
		// The tool's list is the form's: a field hidden from the new-ticket form or
		// deactivated is not offered (the declared narrowing, "shape").
		var view []map[string]any
		for _, r := range rows {
			if !r.Visible || !r.FieldDef.Active {
				out.Dropped++
				continue
			}
			view = append(view, map[string]any{"id": r.FieldDef.ID, "name": r.FieldDef.Name, "field_type": r.FieldDef.Type,
				"required": r.Required, "max_length": r.FieldDef.Max, "level": r.Scope})
		}
		out.View, _ = json.Marshal(view)
		return out
	}
	pr, ok := parityRequest(k.Twin, c, fx)
	if !ok {
		panic("twin key is skipped: " + k.Twin)
	}
	switch k.Key {
	case "create_follow_up#not_closed":
		// The follow-up of a ticket that is not Closed: the same route, sent the open ticket.
		pr.Path = strings.Replace(pr.Path, mcpTicketOf(c, fx, true), mcpTicketOf(c, fx, false), 1)
	}
	if k.Key == "list_tickets#reply_search" {
		pr.Path += "&q=" + canaryNote + "&search_replies=true"
	}
	if k.Tool == "list_tickets" {
		// The tool's default scope is visible and REST's is mine (declared, "default
		// scope"): REST is asked for visible, so that the rows are the same rows.
		if strings.Contains(pr.Path, "?") && !strings.Contains(pr.Path, "scope=") {
			pr.Path += "&scope=visible"
		}
	}
	var res parityResult
	tw.e.savepointed(func() { res = tw.e.send(c, pr) })
	return one(res)
}

// categoriesView is the three catalogue routes as the tool's nested tree, reduced
// to what every level carries: its id and whether it is active.
func (tw *twinRun) categoriesView(c parityCaller, k mcpKey) twinREST {
	type node struct {
		ID     string  `json:"id"`
		Active bool    `json:"active"`
		Types  []*node `json:"types,omitempty"`
		Items  []*node `json:"items,omitempty"`
	}
	list := func(path string) ([]*node, twinREST, bool) {
		res := tw.get(c, path)
		class, msg := twinClass(res)
		if class != "2xx" {
			return nil, twinREST{Class: class, Message: msg, View: res.Body}, false
		}
		var ns []*node
		if err := json.Unmarshal(res.Body, &ns); err != nil {
			panic(err)
		}
		return ns, twinREST{}, true
	}
	cats, bad, ok := list("/api/v1/categories")
	if !ok {
		return bad
	}
	for _, cat := range cats {
		types, bad, ok := list("/api/v1/categories/" + cat.ID + "/types")
		if !ok {
			return bad
		}
		cat.Types = types
		for _, ty := range types {
			items, bad, ok := list("/api/v1/categories/" + cat.ID + "/types/" + ty.ID + "/items")
			if !ok {
				return bad
			}
			ty.Items = items
		}
	}
	out := twinREST{Class: "2xx"}
	// Without include_inactive the tool gives the active entries only: REST's answer
	// to staff has the retired ones too (the declared difference), so they are cut,
	// and counted so that the test can see the difference was there to declare.
	if k.Key != "list_categories#include_inactive" {
		var prune func(ns []*node) []*node
		prune = func(ns []*node) []*node {
			var kept []*node
			for _, n := range ns {
				if !n.Active {
					out.Dropped++
					continue
				}
				n.Types, n.Items = prune(n.Types), prune(n.Items)
				kept = append(kept, n)
			}
			return kept
		}
		cats = prune(cats)
	}
	out.View, _ = json.Marshal(cats)
	return out
}

// toolTree reduces the tool's catalogue answer to the same tree.
func twinToolTree(raw string) []byte {
	var reduce func(v any) any
	reduce = func(v any) any {
		switch x := v.(type) {
		case []any:
			out := make([]any, 0, len(x))
			for _, el := range x {
				out = append(out, reduce(el))
			}
			return out
		case map[string]any:
			m := map[string]any{"id": x["id"], "active": x["active"]}
			if t, ok := x["types"]; ok {
				m["types"] = reduce(t)
			}
			if t, ok := x["items"]; ok {
				m["items"] = reduce(t)
			}
			return m
		}
		return v
	}
	var v any
	if err := json.Unmarshal([]byte(raw), &v); err != nil {
		panic(err)
	}
	out, _ := json.Marshal(reduce(v))
	return out
}

// ---- What REST answers, in the tool's classes -----------------------------------

// twinTools is the classes a tool may answer for a REST class: the same decision.
// A REST class that is not here has no tool equivalent and is a finding.
func twinTools(rest string) []string {
	switch {
	case rest == "2xx":
		return []string{"ok"}
	case rest == "403:insufficient_scope":
		return []string{"refused:scope"}
	case rest == "403:forbidden":
		return []string{"refused:forbidden"}
	case rest == "404:not_found":
		return []string{"refused:not_found"}
	case strings.HasPrefix(rest, "409:"):
		return []string{"refused:state"}
	case strings.HasPrefix(rest, "400:"), strings.HasPrefix(rest, "422:"):
		return []string{"refused:invalid_argument", "refused:validation", "refused:on_behalf", "refused:field_value"}
	}
	return nil
}

// ---- The declared differences, and the paths they cover --------------------------

// twinAllow is one declared difference of a Twin (its What), and where in the two
// answers it shows. Nothing else may differ.
type twinAllow struct {
	Tool string
	What string // a Difference.What of the tool's Twin
	// Keys limits it to the MCP keys that match, nil for every key of the tool.
	Keys *regexp.Regexp
	Path *regexp.Regexp
	// Side: "rest" is a path only the REST answer has, "tool" one only the tool's,
	// "value" one both have with different values.
	Side string
}

var twinAllows = []twinAllow{
	// list_tickets: a summary has no description unless asked, and its rows are the
	// FilterForViewer rows, without the REST list's sla, can_reopen and quarantine marker.
	{"list_tickets", "description", regexp.MustCompile(`^list_tickets(#(scope_all|scope_unassigned|limit_1000|reply_search))?$`), regexp.MustCompile(`^\[[^\]]*\]\.description$`), "rest"},
	{"list_tickets", "row keys", nil, regexp.MustCompile(`^\[[^\]]*\]\.(sla|can_reopen|has_quarantined_attachment)\b`), "rest"},
	// create_ticket and add_reply: Markdown by default over MCP, plain over REST; the
	// ticket's channel is mcp where REST's is web.
	{"create_ticket", "text format", regexp.MustCompile(`^create_ticket(#(priority|item|on_behalf_id|on_behalf_email|hidden_field))?$`), regexp.MustCompile(`^description_format$`), "value"},
	{"create_ticket", "source_channel", nil, regexp.MustCompile(`^source_channel$`), "value"},
	{"add_reply", "text format", regexp.MustCompile(`^add_reply#(public|internal)$`), regexp.MustCompile(`^body_format$`), "value"},
	// create_follow_up: the new ticket's channel is mcp.
	{"create_follow_up", "source_channel", nil, regexp.MustCompile(`^source_channel$`), "value"},
}

// twinHandled is every declared difference that is not a path in the answers an
// allowance can name, and how the matrix holds it instead (or why it holds none).
var twinHandled = map[string]string{
	"get_ticket/include_replies":         "by construction: the tool without replies is held to REST's ticket and custom fields, and the tool with them to the ticket, /replies, /links and /custom-fields together (a part REST refuses must be absent from the tool's answer)",
	"list_tickets/default scope":         "TestParityTwins_ToolAndRESTTwinAgree/ListTicketsDefaultScope: the tool's default list is REST's scope=visible, and REST's own default (mine) is a different list; the twin of a call is REST asked for scope=visible",
	"list_tickets/paging":                "TestListPaging_SurfaceMaxima and TestListPaging_SameRefusalsOnBothSurfaces (205 tickets: REST 100/200, MCP 20/100); the fixture has too few tickets to page",
	"list_tickets/reply_match":           "list_tickets#reply_search: both surfaces are asked the same reply search and the rows are compared by value",
	"list_attachments/reputation":        "NOT EXERCISED: the fixture's attachment has no reputation on either side (the harness has no lookup service), so REST's value is null too; the difference cannot show here",
	"list_categories/include_inactive":   "exercised: list_categories (no include_inactive) is held to REST's tree less its retired entries, and the retired entries have to be there to be cut (TestParityTwins_ToolAndRESTTwinAgree/TheNarrowingsAreThere)",
	"list_categories/shape":              "by construction: REST's three levels are walked into the tool's nested tree and both are reduced to id and active",
	"list_ticket_fields/shape":           "by construction: REST's assignments are reduced to the tool's fields (id, name, field_type, required, max_length, level), those hidden from the new-ticket form or deactivated cut, and the cut has to be there (TestParityTwins_ToolAndRESTTwinAgree/TheNarrowingsAreThere)",
	"assign_ticket/refusal order":        twinOrderWhy,
	"add_reply/refusal order":            twinOrderWhy,
	"update_ticket_status/refusal order": twinOrderWhy,
	"update_ticket_status/refusal words": "TestParityTwins_ToolAndRESTTwinAgree/TheWordsOfUpdateTicketStatus: the decision is the same and the words of POST /close and /reopen differ from the tool's generic sentence, as declared",
}

// twinOrderWhy is how the refusal order is held: compare accepts exactly the one pair of
// answers (REST not_found, the tool forbidden) for a requester sent a ticket that is
// not theirs, on the three tools whose capability a requester's cell refuses, and
// TestParityTwins_ToolAndRESTTwinAgree fails if no row ever showed it.
const twinOrderWhy = "compare: a requester sent another requester's ticket (req@other) is REST 404:not_found and the tool refused:forbidden, and that pair is accepted on these tools and no other; the test counts the rows that showed it"

// twinRefusalOrder is whether a pair of answers is the declared difference of refusal
// order: a requester out of reach of the ticket, REST's 404 and the tool's forbidden, on
// a tool whose cell refuses the requester.
func twinRefusalOrder(c parityCaller, profile string, k mcpKey, restClass, toolClass string) bool {
	switch k.Tool {
	case "assign_ticket", "update_ticket_status", "add_reply":
	default:
		return false
	}
	return parityOutOfReach(c, profile) && c.Persona == capability.Requester && restClass == "404:not_found" && toolClass == "refused:forbidden"
}

// twinDecisionAllows are the calls whose decision is declared to differ: the tool
// refuses an argument as unknown where REST takes it.
var twinDecisionAllows = map[string]string{
	"create_ticket#source_channel": "source_channel",
	"add_reply#notify_customer":    "notify_customer",
}

// twinWrites is the tools whose answer is a thing the call made, so that its id,
// tracking number and times are not values to compare.
var twinVolatile = regexp.MustCompile(`^(id|tracking_number|created_at|updated_at|closed_at|resolved_at)$`)

func twinIsWrite(k mcpKey) bool { return !k.Reads }

// twinCallers is who the twins are compared for: every caller the chain admits,
// signed in and whole.
func twinCaller(c parityCaller) bool {
	switch c.Kind {
	case "none", "guest", "cc_link", "disabled_key", "demoted_key", "half_session":
		return false
	case "connection", "demoted_connection":
		// REST answers a connection token 401, so there is no REST answer to hold the
		// tool's to; the tool's own rows are the MCP matrix's.
		return false
	}
	return true
}

// twinResult is what one comparison found.
type twinResult struct {
	Findings []string
	// Used is the allowances that excused a difference.
	Used map[int]bool
	// Compared is whether two answers were held to each other by value.
	Compared bool
	// Order is whether the pair of answers was the declared difference of refusal order.
	Order   bool
	Dropped int
}

// compare holds one tool call to its REST twin.
func (tw *twinRun) compare(c parityCaller, k mcpKey, profile string) twinResult {
	res := twinResult{Used: map[int]bool{}}
	say := func(format string, args ...any) {
		res.Findings = append(res.Findings, fmt.Sprintf("%s %s %s: ", k.Key, c.ID, profile)+fmt.Sprintf(format, args...))
	}
	rest := tw.restFor(c, k)
	res.Dropped = rest.Dropped
	args := k.Args(c, tw.e.fx, tw.m)
	if k.Key == "update_ticket_status#reopen" && rest.Class == "2xx" {
		// POST /reopen puts the ticket in the status the help desk reopens into; the
		// tool puts it in the one it is told (it moves a ticket to any status the
		// caller's role may). Told the same one, the two answers are the same.
		var to struct {
			Status string `json:"status_id"`
		}
		_ = json.Unmarshal(rest.View, &to)
		args["status_id"] = to.Status
	}
	tool := tw.m.callWith(c, k, args)
	if tool.Fault != "" {
		say("the tool's answer is a fault: %s", tool.Fault)
		return res
	}

	if what, declared := twinDecisionAllows[k.Key]; declared {
		// A key without the scope is refused for it first (scoped asks the scope, then the arguments).
		if tool.Class != "refused:unknown_argument" && tool.Class != "refused:scope" {
			say("declared (%s) to be refused as an unknown argument and was %s", what, tool.Class)
		}
		return res
	}
	want := twinTools(rest.Class)
	if len(want) == 0 {
		say("REST answered %s, which has no tool equivalent (the tool: %s)", rest.Class, tool.Class)
		return res
	}
	if !mcpIn(want, tool.Class) {
		if twinRefusalOrder(c, profile, k, rest.Class, tool.Class) {
			res.Order = true
			return res
		}
		say("REST answered %s and the tool %s (want one of %v)", rest.Class, tool.Class, want)
		return res
	}
	if tool.Class != "ok" {
		// The table's own words are the same words on both surfaces.
		if tool.Class == "refused:forbidden" && k.Tool != "update_ticket_status" && tool.Texts[0] != rest.Message {
			// Words of the router's role gate (insufficient permissions) are REST's alone.
			if rest.Message != "insufficient permissions" {
				say("both refuse as forbidden and say different words: the tool %q, REST %q", tool.Texts[0], rest.Message)
			}
		}
		return res
	}

	// Both answered: by value.
	toolRaw := []byte(tool.Answer)
	if k.Tool == "list_categories" {
		toolRaw = twinToolTree(tool.Answer)
	}
	tf, err := twinFlatten(toolRaw)
	if err != nil {
		say("the tool's answer is not JSON: %v", err)
		return res
	}
	rf, err := twinFlatten(rest.View)
	if err != nil {
		say("REST's answer is not JSON: %v", err)
		return res
	}
	if twinIsWrite(k) {
		for _, f := range []map[string]string{tf, rf} {
			for p := range f {
				if twinVolatile.MatchString(p) {
					f[p] = "<made by the call>"
				}
			}
		}
	}
	res.Compared = true
	for _, d := range twinCompare(tf, rf) {
		side := "value"
		switch {
		case d.Tool == "":
			side = "rest"
		case d.REST == "":
			side = "tool"
		}
		if i := twinExcuse(k, d.Path, side); i >= 0 {
			res.Used[i] = true
			continue
		}
		say("%s", d)
	}
	return res
}

// twinExcuse is the index of the declared difference that covers a diff, or -1.
func twinExcuse(k mcpKey, path, side string) int {
	for i, a := range twinAllows {
		if a.Tool == k.Tool && a.Side == side && (a.Keys == nil || a.Keys.MatchString(k.Key)) && a.Path.MatchString(path) {
			return i
		}
	}
	return -1
}

// ---- The tests -------------------------------------------------------------------

// twinProfiles are the runs the twins are compared in: the base, and the profiles
// whose setting changes what either side answers.
func twinProfiles() []string {
	out := []string{captest.BaseProfile}
	for _, p := range captest.Profiles {
		if p.Name != "mcp_off" {
			out = append(out, p.Name)
		}
	}
	return out
}

func TestParityTwins_ToolAndRESTTwinAgree(t *testing.T) {
	e, cleanup := newParityEnv(t)
	defer cleanup()
	tw := &twinRun{e: e, m: newParityMCP(e)}
	used := map[int]bool{}
	compared, dropped, ordered := 0, 0, 0
	orderedBy := map[string]int{} // the refusal-order rows, per tool
	for _, profile := range twinProfiles() {
		run := func() {
			for _, cell := range mcpCells(profile) {
				if !twinCaller(cell.Caller) {
					continue
				}
				r := tw.compare(cell.Caller, cell.Key, profile)
				for _, f := range r.Findings {
					t.Error(f)
				}
				for i := range r.Used {
					used[i] = true
				}
				if r.Compared {
					compared++
				}
				if r.Order {
					ordered++
					orderedBy[cell.Key.Tool]++
				}
				dropped += r.Dropped
			}
		}
		if profile == captest.BaseProfile {
			run()
		} else {
			e.withProfile(profile, run)
		}
	}
	t.Logf("%d answers held to their twin's by value", compared)
	require.Positive(t, compared)
	require.Positive(t, ordered, "the declared difference of refusal order never happened: req@other is not sent the tools it is refused")
	// Each tool that declares the difference must show it: a total across the tools
	// lets one tool's row carry a declaration that another tool no longer keeps.
	for _, tool := range []string{"assign_ticket", "update_ticket_status", "add_reply"} {
		require.Positive(t, orderedBy[tool], "%s declares the refusal order difference and never showed it: its req@other answer is no longer the declared pair", tool)
	}
	for i, a := range twinAllows {
		if !used[i] {
			t.Errorf("the declared difference %s/%q (%s) excused nothing: take it out, or the difference is gone", a.Tool, a.What, a.Path)
		}
	}

	// The three that look at a few rows each run on this environment: each was a test
	// of its own and so built its own (the harness, the fixture and 53 credentials: a
	// second of a race run apiece, to send a handful of requests). None leaves anything
	// behind: they send inside savepoints, and the profiles above are put back.
	t.Run("TheNarrowingsAreThere", func(t *testing.T) { twinNarrowingsAreThere(t, e) })
	t.Run("ListTicketsDefaultScope", func(t *testing.T) { twinListTicketsDefaultScope(t, e) })
	t.Run("TheWordsOfUpdateTicketStatus", func(t *testing.T) { twinWordsOfUpdateTicketStatus(t, e) })
}

// ---- The accounting of what the Twins declare -------------------------------------

func TestParityTwins_EveryDeclaredDifferenceIsAccountedFor(t *testing.T) {
	declared := map[string]bool{}
	for _, tw := range captest.Twins {
		for _, d := range tw.Differs {
			if d.What == captest.UntrustedText.What {
				continue // every answer is unwrapped before it is compared, and TestMCPResultKeys_* holds the wrapper
			}
			require.NotEmpty(t, d.Why, "%s/%s", tw.Tool, d.What)
			id := tw.Tool + "/" + d.What
			declared[id] = true
			n := 0
			for _, a := range twinAllows {
				if a.Tool == tw.Tool && a.What == d.What {
					n++
				}
			}
			if _, ok := twinHandled[id]; ok {
				n++
			}
			for _, k := range mcpKeys() {
				if what, ok := twinDecisionAllows[k.Key]; ok && k.Tool == tw.Tool && what == d.What {
					n++
				}
			}
			require.Positive(t, n, "%s is declared by the Twin and the matrix has nothing for it: allow it, handle it, or it is a difference nobody checks", id)
		}
	}
	for _, a := range twinAllows {
		require.True(t, declared[a.Tool+"/"+a.What], "%s/%s is allowed here and no Twin declares it", a.Tool, a.What)
	}
	for id := range twinHandled {
		require.True(t, declared[id], "%s is handled here and no Twin declares it", id)
	}
	for key, what := range twinDecisionAllows {
		k, ok := mcpKeyByKey(key)
		require.True(t, ok, key)
		require.True(t, declared[k.Tool+"/"+what], "%s/%s is allowed here and no Twin declares it", k.Tool, what)
	}
}

// ---- The declared differences are there to be declared ------------------------------

// twinExtras puts a field on the new-ticket form's category that the form does not
// show, so that list_ticket_fields has something to leave out that REST lists. It
// is undone when fn returns.
func twinExtras(e *parityEnv, fn func()) {
	e.exec("SAVEPOINT twin_extras")
	defer func() {
		e.exec("ROLLBACK TO SAVEPOINT twin_extras")
		e.exec("RELEASE SAVEPOINT twin_extras")
	}()
	_, err := e.h.customFieldSvc.CreateAssignment(context.Background(), e.fx.spare.ID, customfield.CategoryScope, e.fx.tree.cat, 9, false, false, nil)
	require.NoError(e.t, err)
	fn()
}

func twinNarrowingsAreThere(t *testing.T, e *parityEnv) {
	tw := &twinRun{e: e, m: newParityMCP(e)}

	// include_inactive: REST gives staff and the administrator the retired entries
	// the tool leaves out unless asked; a requester has none to leave out.
	for id, wantCut := range map[string]bool{"staff": true, "admin": true, "req": false} {
		k, _ := mcpKeyByKey("list_categories")
		r := tw.restFor(parityCallerOrPanic(id), k)
		require.Equal(t, "2xx", r.Class, id)
		require.Equal(t, wantCut, r.Dropped > 0, "%s: %d retired entries cut", id, r.Dropped)
	}

	// shape: a field the form does not show is in REST's list and not the tool's.
	twinExtras(e, func() {
		k, _ := mcpKeyByKey("list_ticket_fields")
		for _, id := range []string{"staff", "admin", "req"} {
			c := parityCallerOrPanic(id)
			r := tw.restFor(c, k)
			require.Equal(t, "2xx", r.Class, id)
			if id != "req" { // a requester is never listed it
				require.Positive(t, r.Dropped, "%s: no hidden field to leave out", id)
			}
			res := tw.compare(c, k, "base")
			require.Empty(t, res.Findings, id)
			require.True(t, res.Compared, id)
		}
	})

	// reply_match: a reply search finds the internal note for staff, with the match,
	// and finds nothing for a requester, who may not search internal notes.
	k, _ := mcpKeyByKey("list_tickets#reply_search")
	staff := tw.m.call(parityCallerOrPanic("staff"), k)
	require.Equal(t, "ok", staff.Class)
	require.Contains(t, staff.Keys, "[].reply_match", "the search found the note, with its match")
	req := tw.m.call(parityCallerOrPanic("req"), k)
	require.Equal(t, "ok", req.Class)
	require.NotContains(t, req.Answer, canaryNote)
	require.NotContains(t, req.Keys, "reply_match")
}

func twinListTicketsDefaultScope(t *testing.T, e *parityEnv) {
	tw := &twinRun{e: e, m: newParityMCP(e)}
	staff := parityCallerOrPanic("staff")
	k, _ := mcpKeyByKey("list_tickets")
	tool := tw.m.call(staff, k)
	rest := tw.get(staff, "/api/v1/tickets")
	toolIDs, restIDs := twinIDs(t, []byte(tool.Answer)), twinIDs(t, rest.Body)
	require.NotEmpty(t, restIDs, "the staff member has a ticket assigned (the fixture's)")
	require.Greater(t, len(toolIDs), len(restIDs), "the tool's default is every ticket staff may see, REST's the ones assigned to them")
	for id := range restIDs {
		require.True(t, toolIDs[id], "what REST lists by default, the tool lists")
	}
	// And with the scope named the two are the same list.
	same := tw.compare(staff, k, "base")
	require.Empty(t, same.Findings)
	require.True(t, same.Compared)
}

func twinIDs(t *testing.T, raw []byte) map[string]bool {
	t.Helper()
	var rows []struct {
		ID string `json:"id"`
	}
	require.NoError(t, json.Unmarshal(raw, &rows), string(raw))
	out := map[string]bool{}
	for _, r := range rows {
		out[r.ID] = true
	}
	return out
}

// twinWordsOfUpdateTicketStatus (a subtest of TestParityTwins_ToolAndRESTTwinAgree):
// the tool and POST /close refuse the same callers, in different words (declared,
// "refusal words").
func twinWordsOfUpdateTicketStatus(t *testing.T, e *parityEnv) {
	tw := &twinRun{e: e, m: newParityMCP(e)}
	k, _ := mcpKeyByKey("update_ticket_status#closed")
	for _, id := range []string{"staff", "req"} {
		c := parityCallerOrPanic(id)
		tool := tw.m.call(c, k)
		rest := tw.restFor(c, k)
		require.Equal(t, "refused:forbidden", tool.Class, id)
		require.Equal(t, "403:forbidden", rest.Class, id)
		require.NotEqual(t, rest.Message, tool.Texts[0], "%s: the words are declared to differ", id)
		require.Equal(t, "you do not have permission to perform this action", tool.Texts[0], id)
	}
	// An administrator is let through by both.
	admin := parityCallerOrPanic("admin")
	require.Equal(t, "ok", tw.m.call(admin, k).Class)
	require.Equal(t, "2xx", tw.restFor(admin, k).Class)
}

// ---- The comparison, held to what it says (no database) ------------------------------

func TestTwinFlatten(t *testing.T) {
	flat := func(s string) map[string]string {
		m, err := twinFlatten([]byte(s))
		require.NoError(t, err)
		return m
	}
	require.Equal(t, map[string]string{"a": `1`, "b.c": `"x"`}, flat(`{"a":1,"b":{"c":"x"}}`))
	// A list's elements are named by identity, so order does not matter.
	require.Equal(t, flat(`[{"id":"a","v":1},{"id":"b","v":2}]`), flat(`[{"id":"b","v":2},{"id":"a","v":1}]`))
	require.Equal(t, map[string]string{"[a].id": `"a"`, "[a].v": `1`}, flat(`[{"id":"a","v":1}]`))
	require.Equal(t, map[string]string{"[f1].field_def_id": `"f1"`, "[f1].v": `1`}, flat(`[{"field_def_id":"f1","v":1}]`))
	require.Equal(t, map[string]string{"[a>b].source_id": `"a"`, "[a>b].target_id": `"b"`, "[a>b].link_type": `"x"`}, flat(`[{"source_id":"a","target_id":"b","link_type":"x"}]`))
	// Without an identity, by position.
	require.Equal(t, map[string]string{"[0]": `1`, "[1]": `2`}, flat(`[1,2]`))
	// Null, an empty list and an empty object say nothing: an omitted collection is [].
	require.Equal(t, flat(`{"a":1}`), flat(`{"a":1,"b":null,"c":[],"d":{}}`))
	// Same text, different value, is different.
	require.NotEqual(t, flat(`{"a":"1"}`), flat(`{"a":1}`))
	_, err := twinFlatten([]byte(`nope`))
	require.Error(t, err)
}

func TestTwinCompare(t *testing.T) {
	tool := map[string]string{"same": "1", "differs": "1", "tool_only": "1"}
	rest := map[string]string{"same": "1", "differs": "2", "rest_only": "1"}
	got := twinCompare(tool, rest)
	require.Equal(t, []twinDiff{
		{Path: "differs", Tool: "1", REST: "2"},
		{Path: "rest_only", REST: "1"},
		{Path: "tool_only", Tool: "1"},
	}, got)
	require.Empty(t, twinCompare(rest, rest))
	require.Contains(t, got[0].String(), "tool 1, REST 2")
	require.Contains(t, got[1].String(), "only in REST")
	require.Contains(t, got[2].String(), "only in the tool")
}

func TestTwinTools(t *testing.T) {
	cases := map[string][]string{
		"2xx":                    {"ok"},
		"403:insufficient_scope": {"refused:scope"},
		"403:forbidden":          {"refused:forbidden"},
		"404:not_found":          {"refused:not_found"},
		"409:ticket_closed":      {"refused:state"},
		"409:ticket_not_closed":  {"refused:state"},
		"400:invalid_limit":      {"refused:invalid_argument", "refused:validation", "refused:on_behalf", "refused:field_value"},
		"401":                    nil,
		"403:session_required":   nil,
		"5xx":                    nil,
	}
	for rest, want := range cases {
		require.Equal(t, want, twinTools(rest), rest)
	}
}

func TestTwinExcuse(t *testing.T) {
	k := func(key string) mcpKey { m, ok := mcpKeyByKey(key); require.True(t, ok, key); return m }
	require.GreaterOrEqual(t, twinExcuse(k("list_tickets"), "[x].description", "rest"), 0, "a summary has no description")
	require.Equal(t, -1, twinExcuse(k("list_tickets#include_description"), "[x].description", "rest"), "unless it was asked for")
	require.Equal(t, -1, twinExcuse(k("list_tickets"), "[x].description", "value"), "and a description that differs is not that")
	require.Equal(t, -1, twinExcuse(k("list_tickets"), "[x].subject", "rest"))
	require.GreaterOrEqual(t, twinExcuse(k("create_ticket"), "description_format", "value"), 0)
	require.Equal(t, -1, twinExcuse(k("create_ticket#plain"), "description_format", "value"), "an explicit plain is plain on both")
	require.Equal(t, -1, twinExcuse(k("add_reply#public"), "source_channel", "value"))
	require.GreaterOrEqual(t, twinExcuse(k("add_reply#public"), "body_format", "value"), 0)
}
