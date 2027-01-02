package server_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/capability"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/capability/captest"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/mcp"
)

// The MCP half of the parity matrix (DESIGN H5.2, H5.3, H5.4; contract R.17).
//
// Every tool, and every variant of it that the twin's REST variants give, is sent
// to every caller through the real chain (ProtectMCP, then the Streamable HTTP
// handler of the real mcp.Server), in process, one tools/call a row, between a
// savepoint and its rollback as the REST rows are. The class of an answer is
// "ok" or "refused:<class>" (mcpRefusalClass) or, when the chain said no before
// any tool ran, the HTTP answer's own class ("401:unauthorized",
// "403:mfa_required", "404:not_found"). The keys are the answer's, to depth two,
// with the untrusted_text wrapper a leaf (parityKeys does that).
//
// A fault never becomes a row: "internal error", "<op> failed", a 5xx, a JSON-RPC
// error and a sentence mcpRefusalClass does not know fail the matrix, so a new way
// to refuse has to be given a class before the golden will take it.
//
// Streamable HTTP is the matrix's transport: it is stateless, so no stream is held
// and no per-Handler stream count is touched. The SSE transport reaches the same
// handlers through the same scoped wrapper, and the existing transport tests drive
// both.

// parityMcpGolden is the committed golden of the MCP matrix.
var parityMcpGolden = filepath.Join("testdata", "parity", "mcp.golden")

// ---- The transport -----------------------------------------------------------

// parityMCP is an MCP server built the way production builds it, behind the real
// ProtectMCP, called in process.
type parityMCP struct {
	e       *parityEnv
	handler http.Handler
	closed  uuid.UUID // the Closed status
}

func newParityMCP(e *parityEnv) *parityMCP {
	t, h := e.t, e.h
	srv := mcp.New(h.ticketSvc, h.srv, h.categorySvc).WithCustomFields(h.customFieldSvc)
	return &parityMCP{e: e, handler: h.srv.ProtectMCP(srv.Handler()), closed: statusIDNamed(t, h, ticket.StatusNameClosed)}
}

// rpc posts one JSON-RPC request to /mcp as the caller and returns the HTTP answer.
func (m *parityMCP) rpc(c parityCaller, method string, params any) parityResult {
	raw, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params})
	require.NoError(m.e.t, err)
	req := httptest.NewRequest(http.MethodPost, "/mcp", bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	m.e.cred[c.ID](req)
	rr := httptest.NewRecorder()
	start := time.Now()
	m.handler.ServeHTTP(rr, req)
	m.e.spent.Requests += time.Since(start)
	return parityResult{Status: rr.Code, ContentType: rr.Header().Get("Content-Type"), Body: rr.Body.Bytes()}
}

// mcpReply is one answer, read: what class it is, what keys it has, and the text
// of its blocks.
type mcpReply struct {
	Status int
	Class  string
	Keys   string
	// Texts is every content block of a tool answer, block 0 first. Block 0 of an
	// "ok" answer is JSON, as the server sent it (wrapped); Answer is it unwrapped.
	Texts  []string
	Answer string
	Tools  []string // tools/list
	// Fault is why the matrix refuses this answer ("" for none).
	Fault string
}

// mcpHTTPClass is the class of an answer the chain gave before any tool ran: the
// status and the code of the error envelope, as the REST golden spells a 4xx. The
// 401 carries its code here (R.16's ruling for the REST golden, the same one).
func mcpHTTPClass(status int, body []byte) (string, bool) {
	if status == http.StatusOK {
		return "ok", true
	}
	class, ok := parityClassify(status, body)
	return class, ok && class != "5xx" // a 5xx is a fault here, and a class in REST's golden is the same word
}

// readMCP reads what a POST to /mcp answered.
func readMCP(res parityResult, toolsList bool) mcpReply {
	r := mcpReply{Status: res.Status, Class: "ok", Keys: "-"}
	if res.Status != http.StatusOK {
		class, ok := mcpHTTPClass(res.Status, res.Body)
		r.Class = class
		if !ok {
			r.Fault = fmt.Sprintf("the chain answered %d, which is not a class: %s", res.Status, res.Body)
		}
		return r
	}
	var env struct {
		Result *struct {
			Tools []struct {
				Name string `json:"name"`
			} `json:"tools"`
			Content []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
			IsError bool `json:"isError"`
		} `json:"result"`
		Error *struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(res.Body, &env); err != nil {
		r.Class, r.Fault = "rpc_error", "the answer is not JSON-RPC: "+string(res.Body)
		return r
	}
	if env.Error != nil || env.Result == nil {
		r.Class = "rpc_error"
		r.Fault = fmt.Sprintf("a JSON-RPC error (%v): the matrix sends well-formed calls", env.Error)
		return r
	}
	if toolsList {
		names := []string{}
		for _, t := range env.Result.Tools {
			names = append(names, t.Name)
		}
		sort.Strings(names)
		r.Tools = names
		r.Keys = "tools:" + strings.Join(names, ",")
		return r
	}
	for _, c := range env.Result.Content {
		r.Texts = append(r.Texts, c.Text)
	}
	if len(r.Texts) == 0 {
		r.Class, r.Fault = "rpc_error", "a tool answered with no content"
		return r
	}
	if env.Result.IsError {
		class, ok := mcpRefusalClass(r.Texts[0])
		r.Class = "refused:" + class
		if !ok {
			r.Fault = fmt.Sprintf("a refusal with no class, or a fault: %q", r.Texts[0])
		}
		return r
	}
	r.Keys = parityKeys("application/json", []byte(r.Texts[0]))
	return r
}

// ---- The tools and their variants --------------------------------------------

// mcpKey is one row of the tool matrix: a tool and one way to call it.
type mcpKey struct {
	Key  string // tool, or tool#variant
	Tool string
	// Twin is the RouteCaps key whose door and variant this call exercises: the
	// twin's own variant where the tool has the argument, and the tool's twin
	// route where it does not (an argument the tool lacks is refused as unknown).
	Twin string
	// Args is the arguments sent, for the caller.
	Args func(c parityCaller, fx *parityFixture, m *parityMCP) map[string]any
	// Reads is a tool that changes nothing; Tickets is one that reads a ticket or
	// the lists of them (the keys scope enforcement narrows).
	Reads, Tickets bool
	// Closed is a call that names the Closed ticket (every caller is sent one:
	// parityTicket gives staff@out its own, out of scope, Closed ticket).
	Closed bool
}

const mcpRestTickets = "/api/v1/tickets"

// mcpTicketOf is the ticket a caller is sent to: parityTicket, with closed asked
// for by the tools that need a Closed one.
func mcpTicketOf(c parityCaller, fx *parityFixture, closed bool) string {
	route := "GET /x"
	if closed {
		route = "POST /x/follow-up"
	}
	return parityID(parityTicket(route, "", c, fx))
}

func mcpNewTicket(fx *parityFixture, extra map[string]any) map[string]any {
	b := map[string]any{"subject": "Parity new ticket", "description": "Filed by the matrix", "category_id": parityID(fx.tree.cat)}
	for k, v := range extra {
		b[k] = v
	}
	return b
}

// mcpKeys is every tool and variant, in a fixed order.
func mcpKeys() []mcpKey {
	tk := func(extra map[string]any) func(c parityCaller, fx *parityFixture, m *parityMCP) map[string]any {
		return func(c parityCaller, fx *parityFixture, m *parityMCP) map[string]any {
			a := map[string]any{"ticket_id": mcpTicketOf(c, fx, false)}
			for k, v := range extra {
				a[k] = v
			}
			return a
		}
	}
	plain := func(a map[string]any) func(parityCaller, *parityFixture, *parityMCP) map[string]any {
		return func(parityCaller, *parityFixture, *parityMCP) map[string]any { return a }
	}
	create := func(extra func(fx *parityFixture) map[string]any) func(parityCaller, *parityFixture, *parityMCP) map[string]any {
		return func(_ parityCaller, fx *parityFixture, _ *parityMCP) map[string]any {
			return mcpNewTicket(fx, extra(fx))
		}
	}
	none := func(*parityFixture) map[string]any { return nil }
	return []mcpKey{
		{Key: "get_ticket", Tool: "get_ticket", Twin: "GET " + mcpRestTickets + "/{id}", Reads: true, Tickets: true,
			Args: func(c parityCaller, fx *parityFixture, _ *parityMCP) map[string]any {
				return map[string]any{"id": mcpTicketOf(c, fx, false)}
			}},
		{Key: "get_ticket#no_replies", Tool: "get_ticket", Twin: "GET " + mcpRestTickets + "/{id}", Reads: true, Tickets: true,
			Args: func(c parityCaller, fx *parityFixture, _ *parityMCP) map[string]any {
				return map[string]any{"id": mcpTicketOf(c, fx, false), "include_replies": false}
			}},
		{Key: "list_tickets", Tool: "list_tickets", Twin: "GET " + mcpRestTickets + "#?scope=visible", Reads: true, Tickets: true, Args: plain(map[string]any{})},
		{Key: "list_tickets#scope_all", Tool: "list_tickets", Twin: "GET " + mcpRestTickets + "#?scope=all", Reads: true, Tickets: true, Args: plain(map[string]any{"scope": "all"})},
		{Key: "list_tickets#scope_unassigned", Tool: "list_tickets", Twin: "GET " + mcpRestTickets + "#?scope=unassigned", Reads: true, Tickets: true, Args: plain(map[string]any{"scope": "unassigned"})},
		{Key: "list_tickets#include_description", Tool: "list_tickets", Twin: "GET " + mcpRestTickets + "#?scope=visible", Reads: true, Tickets: true, Args: plain(map[string]any{"include_description": true})},
		{Key: "list_tickets#reply_search", Tool: "list_tickets", Twin: "GET " + mcpRestTickets + "#?scope=visible", Reads: true, Tickets: true,
			Args: plain(map[string]any{"q": canaryNote, "search_replies": true})},
		{Key: "list_tickets#limit_zero", Tool: "list_tickets", Twin: "GET " + mcpRestTickets + "#?limit=0", Reads: true, Tickets: true, Args: plain(map[string]any{"limit": 0})},
		{Key: "list_tickets#limit_1000", Tool: "list_tickets", Twin: "GET " + mcpRestTickets + "#?limit=1000", Reads: true, Tickets: true, Args: plain(map[string]any{"limit": 1000})},
		{Key: "list_attachments", Tool: "list_attachments", Twin: "GET " + mcpRestTickets + "/{id}/attachments", Reads: true, Tickets: true, Args: tk(nil)},
		{Key: "list_categories", Tool: "list_categories", Twin: "GET /api/v1/categories", Reads: true, Args: plain(map[string]any{})},
		{Key: "list_categories#include_inactive", Tool: "list_categories", Twin: "GET /api/v1/categories", Reads: true, Args: plain(map[string]any{"include_inactive": true})},
		{Key: "list_statuses", Tool: "list_statuses", Twin: "GET /api/v1/statuses", Reads: true, Tickets: true, Args: plain(map[string]any{})},
		{Key: "list_ticket_fields", Tool: "list_ticket_fields", Twin: "GET " + mcpRestTickets + "/fields", Reads: true,
			Args: func(_ parityCaller, fx *parityFixture, _ *parityMCP) map[string]any {
				return map[string]any{"category_id": parityID(fx.tree.cat), "type_id": parityID(fx.tree.typ), "item_id": parityID(fx.tree.item)}
			}},

		{Key: "create_ticket", Tool: "create_ticket", Twin: "POST " + mcpRestTickets, Args: create(none)},
		{Key: "create_ticket#plain", Tool: "create_ticket", Twin: "POST " + mcpRestTickets + "#plain", Args: create(func(*parityFixture) map[string]any { return map[string]any{"format": "plain"} })},
		{Key: "create_ticket#priority", Tool: "create_ticket", Twin: "POST " + mcpRestTickets + "#priority", Args: create(func(*parityFixture) map[string]any { return map[string]any{"priority": "high"} })},
		{Key: "create_ticket#item", Tool: "create_ticket", Twin: "POST " + mcpRestTickets + "#item", Args: create(func(fx *parityFixture) map[string]any {
			return map[string]any{"type_id": parityID(fx.tree.typ), "item_id": parityID(fx.tree.item)}
		})},
		{Key: "create_ticket#on_behalf_id", Tool: "create_ticket", Twin: "POST " + mcpRestTickets + "#on_behalf_id", Args: create(func(fx *parityFixture) map[string]any {
			return map[string]any{"reporter_user_id": parityID(fx.reqID)}
		})},
		{Key: "create_ticket#on_behalf_email", Tool: "create_ticket", Twin: "POST " + mcpRestTickets + "#on_behalf_email", Args: create(func(*parityFixture) map[string]any {
			return map[string]any{"reporter_email": "otherperson@test.local", "guest_name": canaryPerson}
		})},
		{Key: "create_ticket#hidden_field", Tool: "create_ticket", Twin: "POST " + mcpRestTickets + "#hidden_field", Args: create(func(fx *parityFixture) map[string]any {
			return map[string]any{"custom_fields": map[string]any{parityID(fx.itemField.ID): "x"}}
		})},
		// source_channel is not a property of the tool: it is refused as an unknown
		// argument, for everybody (the twin's #phone is the cap it would have needed).
		{Key: "create_ticket#source_channel", Tool: "create_ticket", Twin: "POST " + mcpRestTickets + "#phone", Args: create(func(fx *parityFixture) map[string]any {
			return map[string]any{"source_channel": "phone", "reporter_user_id": parityID(fx.reqID)}
		})},

		{Key: "add_reply#public", Tool: "add_reply", Twin: "POST " + mcpRestTickets + "/{id}/replies#public", Args: tk(map[string]any{"body": "Parity reply", "internal": false})},
		{Key: "add_reply#internal", Tool: "add_reply", Twin: "POST " + mcpRestTickets + "/{id}/replies#internal", Args: tk(map[string]any{"body": "Parity reply", "internal": true})},
		{Key: "add_reply#notify_customer", Tool: "add_reply", Twin: "POST " + mcpRestTickets + "/{id}/replies#silent", Args: tk(map[string]any{"body": "Parity reply", "notify_customer": false})},

		{Key: "assign_ticket#assignee", Tool: "assign_ticket", Twin: "PATCH " + mcpRestTickets + "/{id}#assignee",
			Args: func(c parityCaller, fx *parityFixture, _ *parityMCP) map[string]any {
				return map[string]any{"ticket_id": mcpTicketOf(c, fx, false), "assignee_user_id": parityID(fx.staffID)}
			}},
		{Key: "assign_ticket#clear_assignee", Tool: "assign_ticket", Twin: "PATCH " + mcpRestTickets + "/{id}#clear_assignee", Args: tk(map[string]any{"clear_assignee": true})},

		{Key: "update_ticket_status#status", Tool: "update_ticket_status", Twin: "PATCH " + mcpRestTickets + "/{id}#status",
			Args: func(c parityCaller, fx *parityFixture, _ *parityMCP) map[string]any {
				return map[string]any{"ticket_id": mcpTicketOf(c, fx, false), "status_id": parityID(fx.statusNext)}
			}},
		{Key: "update_ticket_status#closed", Tool: "update_ticket_status", Twin: "POST " + mcpRestTickets + "/{id}/close",
			Args: func(c parityCaller, fx *parityFixture, m *parityMCP) map[string]any {
				return map[string]any{"ticket_id": mcpTicketOf(c, fx, false), "status_id": parityID(m.closed)}
			}},
		{Key: "update_ticket_status#reopen", Tool: "update_ticket_status", Twin: "POST " + mcpRestTickets + "/{id}/reopen", Closed: true,
			Args: func(c parityCaller, fx *parityFixture, _ *parityMCP) map[string]any {
				return map[string]any{"ticket_id": mcpTicketOf(c, fx, true), "status_id": parityID(fx.statusNext)}
			}},

		{Key: "create_follow_up", Tool: "create_follow_up", Twin: "POST " + mcpRestTickets + "/{id}/follow-up", Closed: true,
			Args: func(c parityCaller, fx *parityFixture, _ *parityMCP) map[string]any {
				return map[string]any{"ticket_id": mcpTicketOf(c, fx, true)}
			}},
		{Key: "create_follow_up#not_closed", Tool: "create_follow_up", Twin: "POST " + mcpRestTickets + "/{id}/follow-up", Args: tk(nil)},
	}
}

// mcpKeyByKey is the key with that name.
func mcpKeyByKey(key string) (mcpKey, bool) {
	for _, k := range mcpKeys() {
		if k.Key == key {
			return k, true
		}
	}
	return mcpKey{}, false
}

// ---- Rows ---------------------------------------------------------------------

// mcpToolsListKey is the golden's name for the tools/list row of a caller.
const mcpToolsListKey = "tools/list"

// call sends the key's tools/call as the caller, in a savepoint.
func (m *parityMCP) call(c parityCaller, k mcpKey) mcpReply {
	return m.callWith(c, k, k.Args(c, m.e.fx, m))
}

// callWith is call with the arguments given.
func (m *parityMCP) callWith(c parityCaller, k mcpKey, args map[string]any) mcpReply {
	if args == nil {
		args = map[string]any{}
	}
	var res parityResult
	m.e.savepointed(func() { res = m.rpc(c, "tools/call", map[string]any{"name": k.Tool, "arguments": args}) })
	m.e.spent.Rows++
	r := readMCP(res, false)
	if r.Class == "ok" {
		r.Answer = unwrapUntrusted(m.e.t, r.Texts[0])
	}
	return r
}

// list sends tools/list as the caller.
func (m *parityMCP) list(c parityCaller) mcpReply {
	var res parityResult
	m.e.savepointed(func() { res = m.rpc(c, "tools/list", map[string]any{}) })
	m.e.spent.Rows++
	return readMCP(res, true)
}

func (r mcpReply) row(key, caller, profile string) parityRow {
	return parityRow{Route: key, Caller: caller, Profile: profile, Class: r.Class, Keys: r.Keys}
}

// mcpSensitive is the keys a profile has something to say about, besides the read
// keys of the requester callers (which every profile runs: the #711 class).
func mcpSensitive(profile string, k mcpKey) bool {
	if parityScopeEnforced(profile) && k.Tickets {
		return true
	}
	switch profile {
	case "available_staff":
		return k.Key == "list_tickets#scope_unassigned"
	case "reopen_staff", "reopen_admin":
		return k.Key == "update_ticket_status#reopen"
	case "sla_on":
		return k.Key == "list_tickets" || k.Key == "list_tickets#scope_all"
	case "users_items", "guests_types_items":
		return k.Key == "list_categories" || k.Key == "list_ticket_fields" || k.Key == "create_ticket#item"
	}
	return false
}

// mcpProfileCallers are the callers a profile's sensitive keys are sent as.
var mcpProfileCallers = []string{"req", "oauth_user_role", "staff", "staff@out", "oauth", "staff_key:tickets:read", "staff_key:tickets:write", "admin", "demoted_admin_key"}

// mcpCopyCallers are the signed-in copy recipients. Where copies are on they are sent
// every ticket tool (mcpCells), because a copy reaches a tool through resolveTicket's
// CopyViewer and only these rows see that.
var mcpCopyCallers = []string{"cc", "staff@cc"}

// mcpRequesterCallers are the callers whose read keys every profile runs.
var mcpRequesterCallers = []string{"anon", "guest", "req", "oauth_user_role"}

// mcpFaults is what the matrix refuses to record.
type mcpFaults []string

func (f *mcpFaults) add(format string, args ...any) { *f = append(*f, fmt.Sprintf(format, args...)) }

// mcpCell is one row of the tool matrix before it is run.
type mcpCell struct {
	Caller parityCaller
	Key    mcpKey
}

// mcpCells is the tool calls a run sends: in the base profile every caller x every
// key; in a profile, the read keys of the requester callers (every profile runs
// them: the #711 class) and the keys the profile has something to say about
// (mcpSensitive) for the callers that can say it. mcp_off sends everything, and
// every row of it is the same 404.
func mcpCells(profile string) []mcpCell {
	var out []mcpCell
	switch profile {
	case captest.BaseProfile, "mcp_off":
		for _, c := range parityCallers() {
			for _, k := range mcpKeys() {
				out = append(out, mcpCell{c, k})
			}
		}
		return out
	}
	for _, id := range mcpRequesterCallers {
		for _, k := range mcpKeys() {
			if k.Reads {
				out = append(out, mcpCell{parityCallerOrPanic(id), k})
			}
		}
	}
	// Where connections are on, every tool is sent to every connection token: this is
	// the only profile in which one is served, so it is where its answers are read.
	if profile == "connections_on" {
		for _, c := range parityCallers() {
			if parityOnlyOnMCP(c) {
				for _, k := range mcpKeys() {
					out = append(out, mcpCell{c, k})
				}
			}
		}
	}
	for _, id := range mcpProfileCallers {
		if mcpIn(mcpRequesterCallers, id) {
			continue
		}
		for _, k := range mcpKeys() {
			if mcpSensitive(profile, k) {
				out = append(out, mcpCell{parityCallerOrPanic(id), k})
			}
		}
	}
	// Where copy recipients are on, the copies are sent every tool that names a ticket
	// (mcpCopyCallers).
	if captest.GateOpen(profile, "ticket_cc_enabled", capability.CC) {
		for _, id := range mcpCopyCallers {
			for _, k := range mcpKeys() {
				if mcpNamesTicket(k) {
					out = append(out, mcpCell{parityCallerOrPanic(id), k})
				}
			}
		}
	}
	// A requester sent another requester's ticket is not found for it in any profile:
	// every tool that names a ticket is called as req@other in all of them (R.21, S1).
	for _, k := range mcpKeys() {
		if mcpNamesTicket(k) {
			out = append(out, mcpCell{parityCallerOrPanic("req@other"), k})
		}
	}
	return out
}

// parityMCPRows runs the MCP matrix: every caller x every key and tools/list in
// the base profile, in mcp_off every key and tools/list for every caller, and in
// the other profiles the cells mcpCells names.
func parityMCPRows(e *parityEnv) (rows []parityRow, faults mcpFaults) {
	m := newParityMCP(e)
	carried := map[string]bool{}
	canaries := leakCanaries()
	record := func(c parityCaller, key, profile string, r mcpReply, args map[string]any) {
		rows = append(rows, r.row(key, c.ID, profile))
		if r.Fault != "" {
			faults.add("%s %s %s: %s", key, c.ID, profile, r.Fault)
		}
		if bad := mcpGuard(c, key, profile, r); len(bad) > 0 {
			faults.add("%s %s %s (%s): %s", key, c.ID, profile, r.Class, strings.Join(bad, "; "))
		}
		for _, bad := range mcpCanaries(canaries, e.fx, c, key, profile, r, args, carried) {
			faults.add("%s %s %s (%s): %s", key, c.ID, profile, r.Class, bad)
		}
	}
	run := func(profile string) {
		for _, cell := range mcpCells(profile) {
			args := cell.Key.Args(cell.Caller, e.fx, m)
			record(cell.Caller, cell.Key.Key, profile, m.callWith(cell.Caller, cell.Key, args), args)
		}
	}
	for _, c := range parityCallers() {
		record(c, mcpToolsListKey, captest.BaseProfile, m.list(c), nil)
	}
	run(captest.BaseProfile)
	for _, p := range captest.Profiles {
		e.withProfile(p.Name, func() {
			if p.Name == "mcp_off" {
				for _, c := range parityCallers() {
					record(c, mcpToolsListKey, p.Name, m.list(c), nil)
				}
			}
			if p.Name == "connections_on" {
				for _, c := range parityCallers() {
					if parityOnlyOnMCP(c) {
						record(c, mcpToolsListKey, p.Name, m.list(c), nil)
					}
				}
			}
			run(p.Name)
		})
	}
	for _, p := range mcpCanaryPins {
		if !carried[p.Canary+" | "+p.Key+" | "+p.Caller+" | "+p.Profile] {
			faults.add("%s %s %s should carry the %s and does not: the canary is not reached, so what the guard says of the others means nothing", p.Key, p.Caller, p.Profile, p.Canary)
		}
	}
	return rows, faults
}

// mcpCanaries holds a tool's answer to the canaries of the REST guard (R.21, S4: the REST
// matrix reads canaries in the bodies it records, and the MCP matrix read none): a value
// planted where only some callers may read it must not be in what the tool answered to
// one who may not, whether the answer is a result or a refusal, and the id of a ticket a
// refusal gives back as the caller named it is not a leak. carried records where each was.
func mcpCanaries(canaries []leakCanary, fx *parityFixture, c parityCaller, key, profile string, r mcpReply, args map[string]any, carried map[string]bool) []string {
	if key == mcpToolsListKey || r.Fault != "" || len(r.Texts) == 0 {
		return nil
	}
	body, status := r.Answer, 200
	if strings.HasPrefix(r.Class, "refused:") {
		body, status = r.Texts[0], 400
	} else if r.Class != "ok" {
		return nil
	}
	sent, _ := json.Marshal(args)
	row := leakResult{C: c, Key: key, Profile: profile, Class: r.Class, Status: status, Sent: string(sent), Body: []byte(body)}
	var bad []string
	for _, cn := range canaries {
		v := cn.Value(fx)
		if !strings.Contains(body, v) {
			continue
		}
		carried[cn.Name+" | "+key+" | "+c.ID+" | "+profile] = true
		if cn.May(row) || leakEcho(row, v) {
			continue
		}
		bad = append(bad, fmt.Sprintf("%s: the answer carries the %s (%q) to a caller who may not read it", c.ID, cn.Name, v))
	}
	return bad
}

// mcpCanaryPin is a call that must carry a canary, the converse of the guard.
type mcpCanaryPin struct{ Canary, Key, Caller, Profile string }

var mcpCanaryPins = []mcpCanaryPin{
	{"internal note", "get_ticket", "staff", "base"},
	{"internal note", "get_ticket", "admin", "base"},
	{"hidden field value", "get_ticket", "staff", "base"},
	{"out-of-scope ticket id", "get_ticket", "admin", "scope_on"},
	{"out-of-scope ticket id", "get_ticket", "staff", "base"},
	{"another requester's name", "get_ticket", "staff@out", "base"},
	{"item name", "list_categories", "staff", "base"},
	{"item name", "list_categories", "req", "users_items"},
	{"item field name", "list_ticket_fields", "staff", "base"},
	// (The tool's field list drops a field the form does not show, for staff too: it carries the
	// form-hidden field's name to nobody, which the canary rule holds for everyone.)
}

func mcpIn(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// ---- The classes of a refusal -------------------------------------------------

// A refusal over MCP is a plain sentence the server wrote (R.9, R.10): the words
// are all there is to read, so the classes are a table of what the server says.
// Every sentence storeErr, resolveTicket, scoped and the doors can answer is one
// of these patterns; TestMCPRefusalClass holds each to its class and
// TestMCPRefusalClass_EveryLiteralOfTheToolsIsClassified holds the literals of
// internal/mcp/server.go to a class too, so a sentence added there fails until it
// has one. A sentence that is none of them is unclassified, and so is a fault.
//
// Classes: scope (the credential lacks the tool's scope), unknown_argument,
// invalid_argument (an argument of the wrong type, missing or out of range),
// validation (the service refused what was sent), field_value (a custom field's
// value), not_found (a ticket the caller may not open, or that is not there: the
// same words), forbidden (the table's words, or the generic sentence), state (the
// ticket's or the status's state forbids it: closed, not closed, a follow-up
// already made, the reopen window, reopen policy, an inactive status), on_behalf
// (filing for someone else), rate_limited, no_identity (a credential with no
// account behind it), session_required, and fault, which is not a refusal at all.
var mcpClassRules = func() []struct {
	class string
	re    *regexp.Regexp
} {
	// The words of the capability table's cells, which a refused cell answers with.
	var cellWords []string
	for _, rules := range capability.Rows() {
		for _, r := range rules {
			if r.Msg != "" {
				cellWords = append(cellWords, regexp.QuoteMeta(r.Msg))
			}
		}
	}
	sort.Strings(cellWords)
	ops := `get ticket|list attachments|add reply|create ticket|create follow-up|update ticket status|assign ticket|list categories|list statuses|list tickets|list ticket fields`
	return []struct {
		class string
		re    *regexp.Regexp
	}{
		// Faults first: they are not refusals, and "failed" must not meet "validation failed".
		{"fault", regexp.MustCompile(`^(` + ops + `) failed$`)},
		{"fault", regexp.MustCompile(`^(internal error|could not encode the ticket|custom fields are not available on this server|category catalogue is not available)$`)},
		{"fault", regexp.MustCompile(`^unauthenticated: this server must be mounted behind ProtectMCP$`)},
		{"fault", regexp.MustCompile(`^the ticket \S+ was filed but its custom field values could not be saved`)},

		{"scope", regexp.MustCompile(`^this credential does not carry the [a-z_]+:[a-z_]+ scope$`)},
		{"unknown_argument", regexp.MustCompile(`^unknown argument: "`)},
		{"not_found", regexp.MustCompile(`^not found: ticket( [A-Za-z0-9]+(-[A-Za-z0-9]+)*)?$`)},
		{"session_required", regexp.MustCompile(`^` + regexp.QuoteMeta("this action requires a signed-in session, not an API key or OAuth client") + `$`)},
		{"no_identity", regexp.MustCompile(`^this credential has no user identity, so it cannot be recorded as having acted on a ticket$`)},
		{"rate_limited", regexp.MustCompile(`^too many tickets filed with reporter_email; please wait and try again$`)},
		{"rate_limited", regexp.MustCompile(`^too many attempts; please wait and try again$`)},

		// The table's own words, the generic sentence, and the listing's refusals of
		// what a caller may not ask for.
		{"forbidden", regexp.MustCompile(`^you do not have permission to perform this action$`)},
		{"forbidden", regexp.MustCompile(`^(` + strings.Join(cellWords, "|") + `)$`)},
		{"forbidden", regexp.MustCompile(`^(only admins can use this scope|you are not a member of that group|(type_id|item_id) is not available to this account|[a-z_]+ is not available to requesters|sort by [a-z]+ is not available to requesters|custom fields are not available to this caller)$`)},

		{"state", regexp.MustCompile(`^ticket is (closed|not closed)\b`)},
		{"state", regexp.MustCompile(`^this ticket already has a follow-up$`)},
		{"state", regexp.MustCompile(`^the reopen window for this ticket has closed$`)},
		{"state", regexp.MustCompile(`^the account that reported this ticket has been deleted: restore the account, or open a new ticket$`)},
		{"state", regexp.MustCompile(`^reopening closed tickets is (disabled|restricted to administrators) on this instance`)},
		{"state", regexp.MustCompile(`(status is inactive|status not found)$`)},

		{"on_behalf", regexp.MustCompile(`^(only one of reporter_user_id and reporter_email may be given|reporter_user_id is not an account a ticket can be filed for|reporter_email: .+|guest_name: name is required with reporter_email|reporter_email has no account, and guest_submission_enabled is off, so the link mailed to it would not open the ticket: turn guest submission on, or file the ticket for an account)$`)},

		// What the service refused in what was sent. Anything with its marker.
		{"validation", regexp.MustCompile(`validation failed`)},
		{"validation", regexp.MustCompile(`^invalid custom field`)},
		{"field_value", regexp.MustCompile(`^(custom field \S+ is required|custom fields are required: .+|field .+ (is deactivated|is listed twice)|value .+ (is a retired option|is not a number|is not a valid option) for field .+|value for field .+ is too long: at most \d+ characters|invalid field_def_id: .+|field_def_id is (listed twice|not a field on this ticket): .+|custom_fields names a field that is not offered to guests)$`)},

		{"invalid_argument", regexp.MustCompile(`^invalid [a-z_]+$`)},
		{"invalid_argument", regexp.MustCompile(`^[a-z_]+ is required$`)},
		{"invalid_argument", regexp.MustCompile(`^(arguments must be an object|reporter_email must be a string|custom_fields must be an object of field id to string value|custom_fields values must be strings)$`)},
		{"invalid_argument", regexp.MustCompile(`^format must be "plain" or "markdown"$`)},
		{"invalid_argument", regexp.MustCompile(`^[a-z_]+ is not a valid id$`)},
		{"invalid_argument", regexp.MustCompile(`^[a-z_]+ must be an id; to take the ticket off whoever has it, pass clear_assignee: true$`)},
		{"invalid_argument", regexp.MustCompile(`^(clear_assignee cannot be combined with an assignee id|give assignee_user_id or assignee_group_id, or clear_assignee: true to take the ticket off whoever has it)$`)},
		{"invalid_argument", regexp.MustCompile(`^(limit|offset) must be a whole number from [01]$`)},
		{"invalid_argument", regexp.MustCompile(`^(unknown scope|SLA tracking is off|requester must be 2 to 254 characters|q must be valid UTF-8 with no NUL character|q must be more than a single letter|requester must be valid UTF-8 with no NUL character|too many [a-z_]+ values \(max \d+\)|[a-z_]+ must be before [a-z_]+)$`)},
	}
}()

// mcpRefusalClass says what kind of refusal a sentence is. ok is false for a
// sentence that is a fault and for one nobody has classified: the matrix fails on
// both, like a 5xx.
func mcpRefusalClass(msg string) (class string, ok bool) {
	for _, r := range mcpClassRules {
		if r.re.MatchString(msg) {
			return r.class, r.class != "fault"
		}
	}
	return "unclassified", false
}

// ---- The guard -----------------------------------------------------------------

// mcpToolScope is the scope a machine credential needs for the key's tool.
func mcpToolScope(k mcpKey) auth.Scope { return capability.ToolScopes[k.Tool] }

// mcpDoor is the capability whose cell a key's answer is read against: the door of
// its REST twin (a variant's own cap where the twin has one), which is the tool's
// own where the variant is only the route called a particular way.
func mcpDoor(k mcpKey) capability.Cap {
	if c, ok := captest.Door(k.Twin); ok {
		return c
	}
	return capability.ToolCaps[k.Tool]
}

// mcpUnknownArgument is whether the key sends an argument its tool does not take.
func mcpUnknownArgument(k mcpKey) bool {
	return k.Key == "create_ticket#source_channel" || k.Key == "add_reply#notify_customer"
}

// mcpNamesTicket is whether the key's call names a ticket: every tool with a ticket
// argument, so that a caller who cannot open the one it is sent is told it is not there.
func mcpNamesTicket(k mcpKey) bool {
	switch k.Tool {
	case "get_ticket", "list_attachments", "add_reply", "assign_ticket", "update_ticket_status", "create_follow_up":
		return true
	}
	return false
}

// mcpGuard is what is wrong with one row, in words; nothing when the row is what
// the capability table, the router and the tool's own order say it may be. It
// reads the table (the key's door cap, the persona's cell, the gate in the run),
// not the golden: the golden is the answer and this is the claim.
//
//   - mcp_off answers 404 not_found to every caller, signed in or not;
//   - a caller with no valid credential is 401 unauthorized, and a half-signed-in
//     session 403 mfa_required: the chain's answers, before any tool;
//   - a machine credential without the tool's scope is refused for the scope
//     first, and an argument the tool does not take is refused next;
//   - then the table: a door whose cell refuses the persona (or whose gate is
//     closed in the run) is never "ok" unless an Exception declares it, and a door
//     whose cell admits the persona is never refused as forbidden, for a caller
//     who can open the ticket.
func mcpGuard(c parityCaller, key, profile string, r mcpReply) []string {
	var bad []string
	say := func(format string, args ...any) { bad = append(bad, fmt.Sprintf(format, args...)) }
	if r.Fault != "" {
		return nil // already reported as a fault
	}
	if profile == "mcp_off" {
		if r.Class != "404:not_found" {
			say("MCP is off and %s answered %s, not 404:not_found", c.ID, r.Class)
		}
		return bad
	}
	switch {
	case parityMCPDead(c, profile):
		if r.Class != "401:unauthorized" {
			say("%s holds no credential the chain accepts and was answered %s, not 401:unauthorized", c.ID, r.Class)
		}
		return bad
	case c.Kind == "half_session":
		if r.Class != "403:mfa_required" {
			say("%s owes the second factor and was answered %s, not 403:mfa_required", c.ID, r.Class)
		}
		return bad
	}
	if strings.Contains(r.Class, ":") && !strings.HasPrefix(r.Class, "refused:") {
		say("the chain answered %s to a caller that is signed in", r.Class)
		return bad
	}
	if key == mcpToolsListKey {
		if r.Class != "ok" {
			say("tools/list answered %s", r.Class)
		}
		return bad
	}
	k, ok := mcpKeyByKey(key)
	if !ok {
		say("no such tool key")
		return bad
	}
	refusal := strings.TrimPrefix(r.Class, "refused:")
	refused := strings.HasPrefix(r.Class, "refused:")

	if c.Machine && !auth.Allows(c.Scopes, mcpToolScope(k)) {
		if r.Class != "refused:scope" {
			say("%s does not hold %s and was answered %s, not refused:scope", c.ID, mcpToolScope(k), r.Class)
		}
		return bad
	}
	if refused && refusal == "scope" {
		say("%s holds %s and was refused for its scope", c.ID, mcpToolScope(k))
		return bad
	}
	if mcpUnknownArgument(k) {
		if r.Class != "refused:unknown_argument" {
			say("%s sends an argument the tool does not take and was answered %s", key, r.Class)
		}
		return bad
	}
	if refused && refusal == "unknown_argument" {
		say("an argument the tool takes was refused as unknown")
		return bad
	}

	persona := c.Persona
	if mcpNamesTicket(k) {
		// A copy is judged as the copy it is on the ticket it names.
		persona = c.PersonaFor("GET /api/v1/tickets/{id}", profile)
	}
	cap := mcpDoor(k)
	rule, found := capability.Lookup(cap, persona)
	if !found {
		say("the door %s has no row", cap)
		return bad
	}
	open := false
	switch rule.Cell {
	case capability.Yes, capability.Own, capability.InScope:
		open = true
	case capability.Gated, capability.SessionOnly:
		open = rule.Gate == "" || captest.GateOpen(profile, rule.Gate, persona)
		if rule.Cell == capability.SessionOnly && c.Machine {
			open = false
		}
	}
	// A caller that cannot open the ticket is told it is not there, whatever the cell
	// admits. A tool whose cell REFUSES the persona (a requester's assign_ticket) is
	// refused as forbidden before any ticket is looked up, whichever ticket is named,
	// so it says nothing of this one: that refusal is read below, as for every caller.
	if parityOutOfReach(c, profile) && mcpNamesTicket(k) && rule.Cell != capability.Refused {
		if r.Class != "refused:not_found" {
			say("%s is out of scope for the ticket and was answered %s, not refused:not_found", c.ID, r.Class)
		}
		return bad
	}
	declared := mcpExceptionAnswers(k, persona, c.Machine, profile)
	if !open {
		if r.Class == "ok" && !declared["ok"] {
			say("the cell of %s refuses a %s (gate %q in %s) and the tool answered ok", cap, persona, rule.Gate, profile)
		}
		return bad
	}
	if refused && (refusal == "forbidden" || refusal == "session_required") && !declared["refused"] {
		say("the cell of %s admits a %s and the tool refused it: %q", cap, persona, r.Texts[0])
	}
	return bad
}

// mcpExceptionAnswers is what the Exceptions declare about a key's twin for a
// persona in a run: "ok" when one permits a 2xx where the cell refuses, and
// "refused" when one permits a 4xx where the cell admits (or names another class).
func mcpExceptionAnswers(k mcpKey, persona capability.Persona, machine bool, profile string) map[string]bool {
	out := map[string]bool{}
	for _, e := range captest.Exceptions {
		if e.Route != k.Twin || (e.Machine && !machine) || !e.Holds(profile, persona) {
			continue
		}
		if e.Answer == "2xx" {
			out["ok"] = true
		} else {
			out["refused"] = true
		}
	}
	return out
}

// ---- The tests -----------------------------------------------------------------

// mcpExpectedList is what tools/list answers each caller in a profile, written out
// here by hand (requester 9, staff and administrator 11, tickets:read 6,
// tickets:write 11, no tickets scope 0; the chain's own answers for the rest) and
// not read from the table or the filter. A connection token is served only while
// connections are on (connections_on) and then by the same rule as any machine
// credential of its owner's role (a requester's read-only one is six, with write
// nine, staff and administrators eleven); in every other profile it is 401, and a
// demoted owner's is 401 in all of them.
func mcpExpectedList(c parityCaller, profile string) (class string, tools int) {
	if parityMCPDead(c, profile) {
		return "401:unauthorized", 0
	}
	switch c.Kind {
	case "half_session":
		return "403:mfa_required", 0
	}
	if !c.Machine {
		if c.Persona == capability.Requester {
			return "ok", 9
		}
		return "ok", 11
	}
	hold := func(s string) bool {
		sc, err := auth.ParseScope(s)
		return err == nil && auth.Allows(c.Scopes, sc)
	}
	switch {
	case !hold("tickets:read"):
		return "ok", 0
	case c.Persona == capability.Requester && hold("tickets:write"):
		return "ok", 9
	case c.Persona == capability.Requester:
		return "ok", 6
	case hold("tickets:write"):
		return "ok", 11
	}
	return "ok", 6
}

func TestParityMatrix_MCPToolsListPerCaller(t *testing.T) {
	e, cleanup := newParityEnv(t)
	defer cleanup()
	m := newParityMCP(e)
	check := func(profile string) {
		for _, c := range parityCallers() {
			wantClass, wantN := mcpExpectedList(c, profile)
			r := m.list(c)
			require.Empty(t, r.Fault, c.ID)
			require.Equal(t, wantClass, r.Class, "%s in %s", c.ID, profile)
			require.Len(t, r.Tools, wantN, "%s in %s lists %v", c.ID, profile, r.Tools)
			if wantClass == "ok" {
				// An empty list is [] on the wire, not null.
				var res parityResult
				e.savepointed(func() { res = m.rpc(c, "tools/list", map[string]any{}) })
				if wantN == 0 {
					require.Contains(t, string(res.Body), `"tools":[]`, c.ID)
				}
			}
		}
	}
	check(captest.BaseProfile)
	// A connection token is served where connections are on: a requester's read
	// token six tools, with write nine, staff and administrators eleven, and a
	// demoted owner's none (401).
	e.withProfile("connections_on", func() { check("connections_on") })
}

func TestParityMatrix_MCPOffIsNotFoundForEveryCaller(t *testing.T) {
	e, cleanup := newParityEnv(t)
	defer cleanup()
	m := newParityMCP(e)
	e.withProfile("mcp_off", func() {
		for _, c := range parityCallers() {
			require.Equal(t, "404:not_found", m.list(c).Class, "tools/list %s", c.ID)
			for _, k := range mcpKeys() {
				require.Equal(t, "404:not_found", m.call(c, k).Class, "%s %s", k.Key, c.ID)
			}
		}
	})
	// And the switch is the setting's: back on, the same caller is served.
	require.Equal(t, "ok", m.list(parityCallerOrPanic("staff")).Class)
}

func TestParityMatrix_MCPGolden(t *testing.T) {
	e, cleanup := newParityEnv(t)
	defer cleanup()
	before := e.rowCounts()

	start := time.Now()
	rows, faults := parityMCPRows(e)
	took := time.Since(start)
	t.Logf("mcp matrix: %d rows in %v (%.0f rows/s); requests %v, savepoints %v", len(rows), took,
		float64(len(rows))/took.Seconds(), e.spent.Requests, e.spent.Savepoint)
	for _, f := range faults {
		t.Error(f)
	}
	require.Equal(t, before, e.rowCounts(), "an MCP row left something behind that a savepoint does not undo")

	if *updateParity {
		require.NoError(t, writeParityGolden(parityMcpGolden, rows))
		return
	}
	want, err := readParityGolden(parityMcpGolden)
	require.NoError(t, err, "no golden: run with -update-parity")
	if diff := diffParityRows(want, rows); len(diff) > 0 {
		t.Errorf("mcp.golden differs from what the server answers (-update-parity to regenerate):\n%s", parityJoinLines(diff))
	}
}

// ---- The classifier, held to the sentences the server says ----------------------

func TestMCPRefusalClass(t *testing.T) {
	cases := []struct {
		msg   string
		class string
	}{
		// What storeErr, scoped, resolveTicket and the tools say, class by class.
		{"this credential does not carry the tickets:write scope", "scope"},
		{"this credential does not carry the requester_search:read scope", "scope"},
		{`unknown argument: "source_channel"`, "unknown_argument"},
		{"not found: ticket", "not_found"},
		{"not found: ticket GHD-2026-000001", "not_found"},
		{"not found: ticket 0d1c8a0e-7a2c-4f1c-9a0e-0a0a0a0a0a0a", "not_found"},
		{"you do not have permission to perform this action", "forbidden"},
		{"only staff can post internal notes", "forbidden"},
		{"only staff can file a ticket for someone else", "forbidden"},
		{"only admins can use this scope", "forbidden"},
		{"you are not a member of that group", "forbidden"},
		{"item_id is not available to this account", "forbidden"},
		{"requester is not available to requesters", "forbidden"},
		{"sort by sla is not available to requesters", "forbidden"},
		{"custom fields are not available to this caller", "forbidden"},
		{"this action requires a signed-in session, not an API key or OAuth client", "session_required"},
		{"this credential has no user identity, so it cannot be recorded as having acted on a ticket", "no_identity"},
		{"ticket is closed", "state"},
		{"ticket is not closed: a follow-up is created from a closed ticket", "state"},
		{"this ticket already has a follow-up", "state"},
		{"the reopen window for this ticket has closed", "state"},
		{"the account that reported this ticket has been deleted: restore the account, or open a new ticket", "state"},
		{"reopening closed tickets is disabled on this instance; create a follow-up ticket instead", "state"},
		{"reopening closed tickets is restricted to administrators on this instance; ask an administrator, or create a follow-up ticket instead", "state"},
		{`status "Pending": status is inactive`, "state"},
		{"status not found", "state"},
		{"only one of reporter_user_id and reporter_email may be given", "on_behalf"},
		{"reporter_user_id is not an account a ticket can be filed for", "on_behalf"},
		{`reporter_email: "x" is not an email address`, "on_behalf"},
		{"guest_name: name is required with reporter_email", "on_behalf"},
		{"reporter_email has no account, and guest_submission_enabled is off, so the link mailed to it would not open the ticket: turn guest submission on, or file the ticket for an account", "on_behalf"},
		{"too many tickets filed with reporter_email; please wait and try again", "rate_limited"},
		{"too many attempts; please wait and try again", "rate_limited"},
		{"subject is required: validation failed", "validation"},
		{"validation failed: invalid q", "validation"},
		{"validation failed: too many status_id values (max 20)", "validation"},
		{"invalid custom field: field X is required", "validation"},
		{`custom field "Impact" is required`, "field_value"},
		{`value "x" is not a valid option for field "Impact"`, "field_value"},
		{`field "Impact" is deactivated`, "field_value"},
		{"invalid category_id", "invalid_argument"},
		{"invalid priority", "invalid_argument"},
		{"id is required", "invalid_argument"},
		{"ticket_id is required", "invalid_argument"},
		{"arguments must be an object", "invalid_argument"},
		{"reporter_email must be a string", "invalid_argument"},
		{"custom_fields must be an object of field id to string value", "invalid_argument"},
		{"custom_fields values must be strings", "invalid_argument"},
		{`format must be "plain" or "markdown"`, "invalid_argument"},
		{"assignee_user_id is not a valid id", "invalid_argument"},
		{"assignee_user_id must be an id; to take the ticket off whoever has it, pass clear_assignee: true", "invalid_argument"},
		{"clear_assignee cannot be combined with an assignee id", "invalid_argument"},
		{"give assignee_user_id or assignee_group_id, or clear_assignee: true to take the ticket off whoever has it", "invalid_argument"},
		{"limit must be a whole number from 1", "invalid_argument"},
		{"offset must be a whole number from 0", "invalid_argument"},
		{"unknown scope", "invalid_argument"},
		{"SLA tracking is off", "invalid_argument"},
		{"created_after must be before created_before", "invalid_argument"},
		{"requester must be 2 to 254 characters", "invalid_argument"},
		{"q must be more than a single letter", "invalid_argument"},
	}
	for _, tc := range cases {
		t.Run(tc.msg, func(t *testing.T) {
			got, ok := mcpRefusalClass(tc.msg)
			require.True(t, ok, "%q is not classified: %s", tc.msg, got)
			require.Equal(t, tc.class, got)
		})
	}
}

// TestMCPRefusalClass_FaultsAreNotRefusals: a fault is a class, and not a class
// the matrix records: ok is false for it, so a row that is one fails.
func TestMCPRefusalClass_FaultsAreNotRefusals(t *testing.T) {
	faults := []string{
		"internal error", "could not encode the ticket", "custom fields are not available on this server",
		"category catalogue is not available",
		"unauthenticated: this server must be mounted behind ProtectMCP",
		"get ticket failed", "list attachments failed", "add reply failed", "create ticket failed", "create follow-up failed",
		"update ticket status failed", "assign ticket failed", "list categories failed", "list statuses failed",
		"list tickets failed", "list ticket fields failed",
		"the ticket GHD-2026-000001 was filed but its custom field values could not be saved; check it before filing again",
	}
	for _, msg := range faults {
		got, ok := mcpRefusalClass(msg)
		require.False(t, ok, "%q is a fault and was recorded as a refusal (%s)", msg, got)
		require.Equal(t, "fault", got, msg)
	}
}

// TestMCPRefusalClass_UnknownSentencesAreUnclassified: a sentence nobody has put in
// a class fails the matrix by design, and "validation failed" is not the "failed"
// of a fault.
func TestMCPRefusalClass_UnknownSentencesAreUnclassified(t *testing.T) {
	for _, msg := range []string{"", "something went wrong", "failed", "the printer is on fire", "x is required: or else"} {
		got, ok := mcpRefusalClass(msg)
		require.False(t, ok, "%q", msg)
		require.Equal(t, "unclassified", got, msg)
	}
	got, ok := mcpRefusalClass("validation failed: subject")
	require.True(t, ok)
	require.Equal(t, "validation", got)
}

// TestMCPRefusalClass_EveryWordOfTheTableIsForbidden: the words a capability cell
// refuses with are the table's, and the tools answer them as they are.
func TestMCPRefusalClass_EveryWordOfTheTableIsForbidden(t *testing.T) {
	seen := 0
	for c, rules := range capability.Rows() {
		for _, r := range rules {
			if r.Msg == "" {
				continue
			}
			seen++
			got, ok := mcpRefusalClass(r.Msg)
			require.True(t, ok, "%s: %q", c, r.Msg)
			require.Equal(t, "forbidden", got, "%s: %q", c, r.Msg)
		}
	}
	require.Positive(t, seen)
}

// TestMCPRefusalClass_EverySentenceOfTheSourceIsClassified reads the sentences out
// of the files that write them (the tools, the on-behalf and paging refusals, the
// listing's refusals, the ticket's own errors) and holds each to a class, so a
// sentence added to one of them fails here until it has one.
func TestMCPRefusalClass_EverySentenceOfTheSourceIsClassified(t *testing.T) {
	type src struct {
		file string
		re   *regexp.Regexp
	}
	srcs := []src{
		{"../mcp/server.go", regexp.MustCompile(`errResult\("([^"%]+)"\)`)},
		{"../mcp/server.go", regexp.MustCompile(`(?m)^const (?:noActorMessage|noUserIdentityMessage|forbiddenMessage) = "([^"]+)"`)},
		{"../mcp/server.go", regexp.MustCompile(`errors\.New\("([^"%]+)"\)`)},
		{"handler_tickets.go", regexp.MustCompile(`bad\("([^"%]+)"\)`)},
		{"handler_tickets.go", regexp.MustCompile(`Message: +"([^"%]+)"`)},
		{"handler_tickets.go", regexp.MustCompile(`pagingError\{"([^"%]+)"\}`)},
		{"doors.go", regexp.MustCompile(`const noUserIdentityMessage = "([^"]+)"`)},
		{"../domain/ticket/filter.go", regexp.MustCompile(`invalid\("([^"%]+)"\)`)},
		{"../domain/ticket/filter.go", regexp.MustCompile(`Msg: +"([^"%]+)"\}`)},
		{"../domain/ticket/scope.go", regexp.MustCompile(`Msg: +"([^"%]+)"\}`)},
		{"../domain/ticket/scope.go", regexp.MustCompile(`const notAMemberWords = "([^"]+)"`)},
		{"../domain/ticket/ticket.go", regexp.MustCompile(`(?m)^\s*(?:ErrClosed|ErrNotClosed|ErrReopenWindowClosed|ErrStatusInactive|ErrStatusNotFound) += errors\.New\("([^"]+)"\)`)},
	}
	total := 0
	for _, s := range srcs {
		raw, err := os.ReadFile(s.file)
		require.NoError(t, err, s.file)
		found := s.re.FindAllStringSubmatch(string(raw), -1)
		require.NotEmpty(t, found, "%s: %s matched nothing: the source moved", s.file, s.re)
		for _, m := range found {
			total++
			msg := m[1]
			got, ok := mcpRefusalClass(msg)
			if !ok && got == "fault" {
				continue // a fault is classified, and is not a refusal
			}
			require.True(t, ok, "%s says %q and mcpRefusalClass has no class for it", s.file, msg)
		}
	}
	t.Logf("%d sentences read from the source", total)

	// The operations a fault names are the ones storeErr and resolveTicket are called with.
	raw, err := os.ReadFile("../mcp/server.go")
	require.NoError(t, err)
	ops := regexp.MustCompile(`(?:storeErr\(ctx, |resolveTicket\(ctx, v, )"([^"]+)"`).FindAllStringSubmatch(string(raw), -1)
	require.NotEmpty(t, ops)
	for _, m := range ops {
		got, ok := mcpRefusalClass(m[1] + " failed")
		require.False(t, ok, "%q", m[1])
		require.Equal(t, "fault", got, "the operation %q is not one a fault is classified for", m[1])
	}

	// Two strings are built from parts: the reopen policy's refusals and the
	// follow-up's closed-ticket sentence.
	raw, err = os.ReadFile("../domain/ticket/ticket.go")
	require.NoError(t, err)
	require.Contains(t, string(raw), `"reopening closed tickets is disabled on this instance; "`)
	require.Contains(t, string(raw), `"reopening closed tickets is restricted to administrators on this "`)
}

// ---- The reader and the guard, held to what they say (no database) --------------

func mcpBody(isError bool, texts ...string) []byte {
	var content []map[string]any
	for _, s := range texts {
		content = append(content, map[string]any{"type": "text", "text": s})
	}
	raw, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "result": map[string]any{"content": content, "isError": isError}})
	return raw
}

func TestMCPReply_Read(t *testing.T) {
	errBody := func(status int, code string) parityResult {
		raw, _ := json.Marshal(map[string]any{"error": map[string]any{"code": code, "message": "m"}})
		return parityResult{Status: status, ContentType: "application/json", Body: raw}
	}
	ok := func(body []byte) parityResult {
		return parityResult{Status: 200, ContentType: "application/json", Body: body}
	}
	cases := []struct {
		name      string
		res       parityResult
		list      bool
		class     string
		keys      string
		faulty    bool
		wantTools []string
	}{
		{"a 401 carries its code", errBody(401, "unauthorized"), false, "401:unauthorized", "-", false, nil},
		{"a 403 carries its code", errBody(403, "mfa_required"), false, "403:mfa_required", "-", false, nil},
		{"a 404 carries its code", errBody(404, "not_found"), false, "404:not_found", "-", false, nil},
		{"a 4xx with no envelope has no class", parityResult{Status: 400, Body: []byte("nope")}, false, "400:?", "-", true, nil},
		{"a 5xx is a fault", errBody(500, "internal_error"), false, "5xx", "-", true, nil},
		{"a JSON-RPC error is a fault", ok([]byte(`{"jsonrpc":"2.0","id":1,"error":{"code":-32602,"message":"bad"}}`)), false, "rpc_error", "-", true, nil},
		{"a body that is not JSON-RPC is a fault", ok([]byte(`<html>`)), false, "rpc_error", "-", true, nil},
		{"an answer with no content is a fault", ok(mcpBody(false)), false, "rpc_error", "-", true, nil},
		{"an answer is ok, its wrapper a leaf", ok(mcpBody(false, `{"id":"1","subject":{"untrusted_text":"s"},"rows":[{"a":1}]}`)), false, "ok", "id,rows,rows[].a,subject~", false, nil},
		{"a second block is not read as keys", ok(mcpBody(false, `[{"id":"1"}]`, "note: replies could not be searched")), false, "ok", "[].id", false, nil},
		{"a refusal has its class and no keys", ok(mcpBody(true, "you do not have permission to perform this action")), false, "refused:forbidden", "-", false, nil},
		{"a refusal nobody classified is a fault", ok(mcpBody(true, "the printer is on fire")), false, "refused:unclassified", "-", true, nil},
		{"a fault sentence is a fault", ok(mcpBody(true, "internal error")), false, "refused:fault", "-", true, nil},
		{"tools/list names, sorted", ok([]byte(`{"jsonrpc":"2.0","id":1,"result":{"tools":[{"name":"b"},{"name":"a"}]}}`)), true, "ok", "tools:a,b", false, []string{"a", "b"}},
		{"tools/list, nothing", ok([]byte(`{"jsonrpc":"2.0","id":1,"result":{"tools":[]}}`)), true, "ok", "tools:", false, []string{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := readMCP(tc.res, tc.list)
			require.Equal(t, tc.class, r.Class)
			require.Equal(t, tc.keys, r.Keys)
			require.Equal(t, tc.faulty, r.Fault != "", "fault: %q", r.Fault)
			if tc.list {
				require.Equal(t, tc.wantTools, r.Tools)
			}
		})
	}
}

func TestMCPGuard(t *testing.T) {
	reply := func(class string) mcpReply {
		r := mcpReply{Class: class, Keys: "-"}
		if strings.HasPrefix(class, "refused:") {
			r.Texts = []string{"a refusal"}
		}
		return r
	}
	cases := []struct {
		name    string
		caller  string
		key     string
		profile string
		class   string
		bad     bool
	}{
		{"mcp_off is 404 for a signed-in caller", "staff", "get_ticket", "mcp_off", "404:not_found", false},
		{"mcp_off is 404 for nobody too", "anon", "tools/list", "mcp_off", "404:not_found", false},
		{"mcp_off that serves is a leak", "staff", "get_ticket", "mcp_off", "ok", true},
		{"mcp_off that says 401 says too much", "anon", "get_ticket", "mcp_off", "401:unauthorized", true},
		{"anon is 401", "anon", "get_ticket", "base", "401:unauthorized", false},
		{"anon served is a leak", "anon", "get_ticket", "base", "ok", true},
		{"a guest link is 401", "guest", "list_categories", "base", "401:unauthorized", false},
		{"a dead key is 401", "disabled_owner_key", "get_ticket", "base", "401:unauthorized", false},
		{"a dead key that answers 403 is wrong", "demoted_owner_key", "get_ticket", "base", "403:forbidden", true},
		{"half is 403 mfa_required", "half", "get_ticket", "base", "403:mfa_required", false},
		{"half served is a leak", "half", "get_ticket", "base", "ok", true},
		{"a signed-in caller met by the chain is wrong", "staff", "get_ticket", "base", "404:not_found", true},
		{"a key without the scope is refused for it", "staff_key:tickets:read", "add_reply#public", "base", "refused:scope", false},
		{"a key without the scope that is served is a leak", "staff_key:tickets:read", "add_reply#public", "base", "ok", true},
		{"a key with the scope refused for it is wrong", "staff_key:tickets:write", "add_reply#public", "base", "refused:scope", true},
		{"a session is never asked for a scope", "staff", "get_ticket", "base", "refused:scope", true},
		{"an unknown argument is refused as one", "req", "create_ticket#source_channel", "base", "refused:unknown_argument", false},
		{"an unknown argument that is served is a leak", "staff", "create_ticket#source_channel", "base", "ok", true},
		{"a known argument is not unknown", "staff", "create_ticket", "base", "refused:unknown_argument", true},
		{"a refusing cell refused is right", "req", "assign_ticket#assignee", "base", "refused:forbidden", false},
		{"a refusing cell that serves is a leak", "req", "assign_ticket#assignee", "base", "ok", true},
		{"internal notes are refused to a requester", "req", "add_reply#internal", "base", "ok", true},
		{"an admitting cell that serves is right", "staff", "assign_ticket#assignee", "base", "ok", false},
		{"an admitting cell that is refused as forbidden is wrong", "staff", "assign_ticket#assignee", "base", "refused:forbidden", true},
		{"an admitting cell may refuse the state", "staff", "create_follow_up#not_closed", "base", "refused:state", false},
		{"a gate closed in the run refuses a staff reopen", "staff", "update_ticket_status#reopen", "base", "ok", true},
		{"a gate closed in the run, refused by state, is right", "staff", "update_ticket_status#reopen", "base", "refused:state", false},
		{"staff@out is sent its own Closed ticket, so a reopen it is served in the base is read like staff's (the gate is closed): a leak", "staff@out", "update_ticket_status#reopen", "base", "ok", true},
		{"and refused by state is right, as for staff", "staff@out", "update_ticket_status#reopen", "base", "refused:state", false},
		{"a gate open in the run admits", "staff", "update_ticket_status#reopen", "reopen_staff", "ok", false},
		{"a gate open in the run that refuses is wrong", "staff", "update_ticket_status#reopen", "reopen_staff", "refused:forbidden", true},
		{"a requester's priority is the declared exception (ok)", "req", "create_ticket#priority", "base", "ok", false},
		{"staff out of scope is told it is not there", "staff@out", "get_ticket", "scope_on", "refused:not_found", false},
		{"staff out of scope that is served is a leak", "staff@out", "get_ticket", "scope_on", "ok", true},
		{"staff out of scope, in the base run, is only staff", "staff@out", "get_ticket", "base", "ok", false},
		{"the out-of-scope rule is for tools that name a ticket", "staff@out", "list_categories", "scope_on", "ok", false},
		{"tools/list for a signed-in caller is ok", "staff", "tools/list", "base", "ok", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, ok := parityCallerByID(tc.caller)
			require.True(t, ok)
			bad := mcpGuard(c, tc.key, tc.profile, reply(tc.class))
			require.Equal(t, tc.bad, len(bad) > 0, "%v", bad)
		})
	}
}

func TestMCPKeys_AreTheTwinsVariants(t *testing.T) {
	seen := map[string]bool{}
	tools := map[string]bool{}
	for _, k := range mcpKeys() {
		require.False(t, seen[k.Key], "%s twice", k.Key)
		seen[k.Key] = true
		tool, _, _ := strings.Cut(k.Key, "#")
		require.Equal(t, tool, k.Tool, k.Key)
		tools[k.Tool] = true
		_, real := captest.RouteCaps[k.Twin]
		require.True(t, real, "%s: the twin %q is not a RouteCaps key", k.Key, k.Twin)
		require.NotNil(t, k.Args, k.Key)
	}
	for tool := range capability.ToolCaps {
		require.True(t, tools[tool], "%s has no row in the MCP matrix", tool)
	}
	require.Len(t, tools, len(capability.ToolCaps))
}

// TestParityMatrix_MCPGoldenIsComplete: mcp.golden holds a row for every caller x
// tool key (and tools/list) in the base run and in mcp_off, a row from every other
// profile, and no row for a caller, a key or a profile that does not exist. It
// reads the file and nothing else, so a row that goes missing from the runner and
// from the file together is found here.
func TestParityMatrix_MCPGoldenIsComplete(t *testing.T) {
	rows, err := readParityGolden(parityMcpGolden)
	require.NoError(t, err)
	callers := map[string]bool{}
	for _, c := range parityCallers() {
		callers[c.ID] = true
	}
	keys := map[string]bool{mcpToolsListKey: true}
	for _, k := range mcpKeys() {
		keys[k.Key] = true
	}
	profiles := map[string]bool{captest.BaseProfile: true}
	for _, p := range captest.Profiles {
		profiles[p.Name] = true
	}
	count := map[string]int{}
	for _, r := range rows {
		require.True(t, callers[r.Caller], "the golden has a row for a caller that does not exist: %v", r)
		require.True(t, keys[r.Route], "the golden has a row for a tool key that does not exist: %v", r)
		require.True(t, profiles[r.Profile], "the golden has a row for a profile that does not exist: %v", r)
		count[r.Profile]++
	}
	full := len(callers) * len(keys)
	require.Equal(t, full, count[captest.BaseProfile], "base is every caller x every key")
	require.Equal(t, full, count["mcp_off"], "mcp_off is every caller x every key")
	for _, p := range captest.Profiles {
		require.Positive(t, count[p.Name], "profile %s has no MCP row", p.Name)
	}
	// A connection token is served only where connections are on, so that is where
	// every connection caller has every key, tools/list included.
	for _, c := range parityCallers() {
		if !parityOnlyOnMCP(c) {
			continue
		}
		n := 0
		for _, r := range rows {
			if r.Caller == c.ID && r.Profile == "connections_on" {
				n++
			}
		}
		require.Equal(t, len(keys), n, "%s has every key and tools/list in connections_on", c.ID)
	}
}

// ---- The other transport -------------------------------------------------------

// parityMCPStream is an SSE client of the real server: it opens /mcp/sse as the
// caller (the stream is the caller's, and counts against its five), and sends each
// message to the endpoint the stream names, reading the answer off the stream.
type parityMCPStream struct {
	t        *testing.T
	e        *parityEnv
	c        parityCaller
	ts       *httptest.Server
	endpoint string
	events   *bufio.Reader
	closeFn  func()
}

func openParityStream(e *parityEnv, ts *httptest.Server, c parityCaller) *parityMCPStream {
	t := e.t
	req, err := http.NewRequest(http.MethodGet, ts.URL+"/mcp/sse", nil)
	require.NoError(t, err)
	e.cred[c.ID](req)
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, resp.StatusCode, "the stream of %s must open", c.ID)
	s := &parityMCPStream{t: t, e: e, c: c, ts: ts, events: bufio.NewReader(resp.Body), closeFn: func() { _ = resp.Body.Close() }}
	for i := 0; i < 10 && s.endpoint == ""; i++ {
		line, err := s.events.ReadString('\n')
		require.NoError(t, err)
		if strings.HasPrefix(line, "data: ") {
			s.endpoint = strings.TrimSpace(strings.TrimPrefix(line, "data: "))
		}
	}
	require.NotEmpty(t, s.endpoint, "the stream names no endpoint")
	return s
}

// rpc sends one JSON-RPC request over the stream and returns the answer as the
// matrix reads an HTTP one.
func (s *parityMCPStream) rpc(method string, params any) parityResult {
	raw, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params})
	require.NoError(s.t, err)
	req, err := http.NewRequest(http.MethodPost, s.ts.URL+s.endpoint, bytes.NewReader(raw))
	require.NoError(s.t, err)
	req.Header.Set("Content-Type", "application/json")
	s.e.cred[s.c.ID](req)
	resp, err := http.DefaultClient.Do(req)
	require.NoError(s.t, err)
	_ = resp.Body.Close()
	require.Less(s.t, resp.StatusCode, 300, "the message POST of %s is refused", s.c.ID)

	done := make(chan string, 1)
	go func() {
		for {
			line, err := s.events.ReadString('\n')
			if err != nil {
				done <- ""
				return
			}
			if strings.HasPrefix(line, "data: ") {
				payload := strings.TrimSpace(strings.TrimPrefix(line, "data: "))
				if strings.Contains(payload, `"result"`) || strings.Contains(payload, `"error"`) {
					done <- payload
					return
				}
			}
		}
	}()
	select {
	case got := <-done:
		require.NotEmpty(s.t, got, "no JSON-RPC answer on the stream")
		return parityResult{Status: http.StatusOK, ContentType: "application/json", Body: []byte(got)}
	case <-time.After(5 * time.Second):
		s.t.Fatal("timed out waiting for the answer on the stream")
		return parityResult{}
	}
}

// TestParityMatrix_MCPOverSSEAnswersAsOverStreamableHTTP: the matrix's transport is
// Streamable HTTP, and the other door (the SSE stream and its message endpoint)
// reaches the same tools through the same wrapper. For a caller of each kind, every
// key and tools/list are asked over a stream of the caller's own, and the class and
// keys must be what the matrix recorded.
func TestParityMatrix_MCPOverSSEAnswersAsOverStreamableHTTP(t *testing.T) {
	e, cleanup := newParityEnv(t)
	defer cleanup()
	m := newParityMCP(e)
	h := e.h
	srv := mcp.New(h.ticketSvc, h.srv, h.categorySvc).WithCustomFields(h.customFieldSvc)
	ts := httptest.NewServer(h.srv.ProtectMCP(srv.Handler()))
	defer ts.Close()

	for _, id := range []string{"req", "oauth_user_role", "staff", "admin", "staff_key:tickets:read", "staff_key:none", "oauth"} {
		c := parityCallerOrPanic(id)
		s := openParityStream(e, ts, c)
		func() {
			defer s.closeFn()
			var list parityResult
			e.savepointed(func() { list = s.rpc("tools/list", map[string]any{}) })
			want := m.list(c)
			got := readMCP(list, true)
			require.Equal(t, want.Class, got.Class, "tools/list %s", id)
			require.Equal(t, want.Keys, got.Keys, "tools/list %s", id)
			for _, k := range mcpKeys() {
				args := k.Args(c, e.fx, m)
				var res parityResult
				e.savepointed(func() { res = s.rpc("tools/call", map[string]any{"name": k.Tool, "arguments": args}) })
				got := readMCP(res, false)
				want := m.call(c, k)
				require.Empty(t, got.Fault, "%s %s", k.Key, id)
				require.Equal(t, want.Class, got.Class, "%s %s", k.Key, id)
				require.Equal(t, want.Keys, got.Keys, "%s %s", k.Key, id)
			}
		}()
	}
}

// TestParityMatrix_MCPUseIsTheSwitchTheServerReads ties mcp.use to the server: the
// table's cell for every signed-in persona is gated on mcp_enabled, the mcp_off
// profile closes that gate (and nothing else does), and that is the setting
// Server.mcpEnabled reads, so the 404 of every mcp_off row is the table's gate and
// not a coincidence of two settings.
func TestParityMatrix_MCPUseIsTheSwitchTheServerReads(t *testing.T) {
	for _, p := range []capability.Persona{capability.Requester, capability.Staff, capability.Admin} {
		rule, ok := capability.Lookup(capability.MCPUse, p)
		require.True(t, ok)
		require.Equal(t, "mcp_enabled", rule.Gate, p.String())
		require.False(t, captest.GateOpen("mcp_off", rule.Gate, p), p.String())
		for _, prof := range captest.Profiles {
			if prof.Name != "mcp_off" {
				require.True(t, captest.GateOpen(prof.Name, rule.Gate, p), "%s in %s", p, prof.Name)
			}
		}
		require.True(t, captest.GateOpen(captest.BaseProfile, rule.Gate, p), p.String())
	}
	e, cleanup := newParityEnv(t)
	defer cleanup()
	on := func() bool {
		v, err := e.h.adminSvc.MCPEnabled(context.Background())
		require.NoError(t, err)
		return v
	}
	require.True(t, on())
	e.withProfile("mcp_off", func() { require.False(t, on(), "the profile flips the setting the server reads") })
	require.True(t, on())
}

// TestParityMCPCells_CopiesAreSentEveryTicketToolWhereCopiesAreOn: where copy
// recipients are on, the signed-in copies are sent every tool that names a ticket.
// A copy reaches a tool through resolveTicket's CopyViewer, and only these rows
// see that. The base profile already sends every caller every key, so it is skipped.
func TestParityMCPCells_CopiesAreSentEveryTicketToolWhereCopiesAreOn(t *testing.T) {
	for _, p := range captest.Profiles {
		if p.Name == captest.BaseProfile || p.Name == "mcp_off" {
			continue
		}
		if !captest.GateOpen(p.Name, "ticket_cc_enabled", capability.CC) {
			continue
		}
		sent := map[string]bool{}
		for _, c := range mcpCells(p.Name) {
			sent[c.Caller.ID+" "+c.Key.Key] = true
		}
		for _, id := range []string{"cc", "staff@cc"} {
			for _, k := range mcpKeys() {
				if mcpNamesTicket(k) {
					require.True(t, sent[id+" "+k.Key], "%s is a copy in %s and was not sent %s", id, p.Name, k.Key)
				}
			}
		}
	}
}
