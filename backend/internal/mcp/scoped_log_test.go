package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"github.com/google/uuid"
	mcpgo "github.com/mark3labs/mcp-go/mcp"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/viewer"
	authmw "github.com/publiciallc/go-help-desk/backend/internal/middleware"
)

// Every tool call leaves one line: who, through what, on which ticket, and how it
// ended. Before this a refused call left only "POST /mcp 200", which is what a
// call that worked left too. The line is written by scoped, which every tool
// passes through, around the whole closure, so the refusals that never reach the
// tool (no actor, scope, an argument the tool does not declare) are logged.
//
// The only argument ever logged is the one that names the ticket. What a caller
// wrote into a subject, a description or a reply is theirs and is not in the log.

// callLine is one "mcp tool" log line.
type callLine struct {
	Msg          string  `json:"msg"`
	Tool         string  `json:"tool"`
	ActorID      string  `json:"actor_id"`
	Kind         string  `json:"kind"`
	Credential   string  `json:"credential"`
	CredentialID string  `json:"credential_id"`
	Ticket       *string `json:"ticket"`
	Outcome      string  `json:"outcome"`
	Ms           *int64  `json:"ms"`
}

// captureLog runs f with the default logger writing JSON lines, and returns the
// "mcp tool" lines and the raw text.
func captureLog(t *testing.T, f func()) ([]callLine, string) {
	t.Helper()
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&buf, nil)))
	defer slog.SetDefault(prev)
	f()

	var lines []callLine
	for _, raw := range strings.Split(strings.TrimSpace(buf.String()), "\n") {
		if raw == "" {
			continue
		}
		var l callLine
		require.NoError(t, json.Unmarshal([]byte(raw), &l), "every log line is one JSON object: %q", raw)
		if l.Msg == "mcp tool" {
			lines = append(lines, l)
		}
	}
	return lines, buf.String()
}

func ctxViewed(a *authmw.Actor, v viewer.Viewer) context.Context {
	ctx := context.Background()
	if a != nil {
		ctx = context.WithValue(ctx, actorCtxKey{}, a)
	}
	return authmw.WithViewer(ctx, v)
}

func TestScoped_LogsEveryCall(t *testing.T) {
	uid, keyID := uuid.New(), uuid.New()
	staffKey := &authmw.Actor{UserID: uid, Role: user.RoleStaff, MFAPassed: true, Machine: true, APIKeyID: keyID,
		Scopes: []string{"tickets:write"}}
	staffView := viewer.Viewer{Kind: viewer.Staff, UserID: uid, Credential: viewer.CredentialAPIKey, CredentialID: keyID,
		Machine: true, Scopes: []string{"tickets:write"}}
	readKey := &authmw.Actor{UserID: uid, Role: user.RoleStaff, MFAPassed: true, Machine: true, APIKeyID: keyID,
		Scopes: []string{"tickets:read"}}
	readView := staffView
	readView.Scopes = []string{"tickets:read"}

	ok := func(ctx context.Context, _ mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
		return jsonResult(ctx, map[string]any{"a": 1})
	}
	refuses := func(context.Context, mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
		return errResult("not found: ticket")
	}
	faults := func(context.Context, mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
		return nil, errors.New("boom")
	}
	neverRuns := func(context.Context, mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
		require.FailNow(t, "the handler must not run")
		return nil, nil
	}

	long := strings.Repeat("A", 1<<20)
	cases := []struct {
		name       string
		tool       string
		h          toolHandler
		ctx        context.Context
		args       any
		wantOut    string
		wantTicket *string // nil: the field is empty
		wantActor  string
		wantKind   string
		wantCred   string
	}{
		{name: "an answer", tool: "get_ticket", h: ok, ctx: ctxViewed(staffKey, staffView),
			args: map[string]any{"id": "GHD-2026-000001"}, wantOut: "ok", wantTicket: ptr("GHD-2026-000001"),
			wantActor: uid.String(), wantKind: "staff", wantCred: "api_key"},
		{name: "a refusal by the tool", tool: "get_ticket", h: refuses, ctx: ctxViewed(staffKey, staffView),
			args: map[string]any{"id": "GHD-2026-000002"}, wantOut: "refused", wantTicket: ptr("GHD-2026-000002"),
			wantActor: uid.String(), wantKind: "staff", wantCred: "api_key"},
		{name: "a failure", tool: "get_ticket", h: faults, ctx: ctxViewed(staffKey, staffView),
			args: map[string]any{"id": "GHD-2026-000003"}, wantOut: "error", wantTicket: ptr("GHD-2026-000003"),
			wantActor: uid.String(), wantKind: "staff", wantCred: "api_key"},
		{name: "ticket_id names the ticket on the other tools", tool: "add_reply", h: ok, ctx: ctxViewed(staffKey, staffView),
			args: map[string]any{"ticket_id": "GHD-2026-000004", "body": "SECRET-REPLY-TEXT"}, wantOut: "ok", wantTicket: ptr("GHD-2026-000004"),
			wantActor: uid.String(), wantKind: "staff", wantCred: "api_key"},
		{name: "a tool with no ticket argument", tool: "list_tickets", h: ok, ctx: ctxViewed(staffKey, staffView),
			args: map[string]any{"q": "SECRET-SEARCH"}, wantOut: "ok",
			wantActor: uid.String(), wantKind: "staff", wantCred: "api_key"},

		// The three refusals that return before the tool runs.
		{name: "no actor", tool: "get_ticket", h: neverRuns, ctx: ctxViewed(nil, viewer.Viewer{}),
			args: map[string]any{"id": "GHD-2026-000005"}, wantOut: "refused", wantTicket: ptr("GHD-2026-000005"),
			wantKind: "anonymous"},
		{name: "a scope the credential lacks", tool: "update_ticket_status", h: neverRuns, ctx: ctxViewed(readKey, readView),
			args: map[string]any{"ticket_id": "GHD-2026-000006", "status_id": uuid.NewString()}, wantOut: "refused",
			wantTicket: ptr("GHD-2026-000006"), wantActor: uid.String(), wantKind: "staff", wantCred: "api_key"},
		{name: "an argument the tool does not declare", tool: "get_ticket", h: neverRuns, ctx: ctxViewed(staffKey, staffView),
			args: map[string]any{"id": "GHD-2026-000007", "actor_user_id": uuid.NewString()}, wantOut: "refused",
			wantTicket: ptr("GHD-2026-000007"), wantActor: uid.String(), wantKind: "staff", wantCred: "api_key"},
		{name: "arguments that are not an object", tool: "get_ticket", h: neverRuns, ctx: ctxViewed(staffKey, staffView),
			args: []any{"GHD-2026-000008"}, wantOut: "refused",
			wantActor: uid.String(), wantKind: "staff", wantCred: "api_key"},

		// A ticket argument is whatever the caller sent, up to the request body's 1 MiB.
		{name: "a ticket argument of a million characters", tool: "get_ticket", h: ok, ctx: ctxViewed(staffKey, staffView),
			args: map[string]any{"id": long}, wantOut: "ok", wantTicket: ptr(long[:maxIdentifier]),
			wantActor: uid.String(), wantKind: "staff", wantCred: "api_key"},
		{name: "a ticket argument that forges a log line", tool: "get_ticket", h: refuses, ctx: ctxViewed(staffKey, staffView),
			args: map[string]any{"id": "x\"}\n{\"msg\":\"mcp tool\",\"tool\":\"forged\",\"outcome\":\"ok\"}"}, wantOut: "refused",
			wantTicket: ptr("x\"}\n{\"msg\":\"mcp tool\",\"tool\":\"forged\",\"outcome\":\"ok\"}"),
			wantActor:  uid.String(), wantKind: "staff", wantCred: "api_key"},
		{name: "a ticket argument that is an object", tool: "get_ticket", h: refuses, ctx: ctxViewed(staffKey, staffView),
			args: map[string]any{"id": map[string]any{"$ne": "SECRET-OBJECT"}}, wantOut: "refused",
			wantActor: uid.String(), wantKind: "staff", wantCred: "api_key"},
		{name: "a ticket argument that is a number", tool: "get_ticket", h: refuses, ctx: ctxViewed(staffKey, staffView),
			args: map[string]any{"id": 12345}, wantOut: "refused",
			wantActor: uid.String(), wantKind: "staff", wantCred: "api_key"},
		{name: "a ticket argument that is null", tool: "get_ticket", h: refuses, ctx: ctxViewed(staffKey, staffView),
			args: map[string]any{"id": nil}, wantOut: "refused",
			wantActor: uid.String(), wantKind: "staff", wantCred: "api_key"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var req mcpgo.CallToolRequest
			req.Params.Name = tc.tool
			req.Params.Arguments = tc.args

			lines, raw := captureLog(t, func() {
				_, _ = scopedTool(tc.tool, tc.h)(tc.ctx, req)
			})
			require.Len(t, lines, 1, "one call, one line: %s", raw)
			l := lines[0]
			require.Equal(t, tc.tool, l.Tool)
			require.Equal(t, tc.wantOut, l.Outcome)
			require.Equal(t, tc.wantActor, l.ActorID)
			require.Equal(t, tc.wantKind, l.Kind)
			require.Equal(t, tc.wantCred, l.Credential)
			if tc.wantCred != "" {
				require.Equal(t, keyID.String(), l.CredentialID)
			}
			if tc.wantTicket == nil {
				require.True(t, l.Ticket == nil || *l.Ticket == "", "no ticket logged: %v", l.Ticket)
			} else {
				require.NotNil(t, l.Ticket)
				require.Equal(t, *tc.wantTicket, *l.Ticket)
			}
			require.NotNil(t, l.Ms, "the duration is logged")
			require.GreaterOrEqual(t, *l.Ms, int64(0))

			// Nothing a caller wrote into the other arguments is in the log, and
			// neither is a value of the wrong type given as the ticket.
			for _, secret := range []string{"SECRET-REPLY-TEXT", "SECRET-SEARCH", "SECRET-OBJECT"} {
				require.NotContains(t, raw, secret)
			}
			require.Less(t, len(raw), 4096, "a long argument is cut, not logged")
		})
	}
}

// Every registered tool is wrapped: the line comes from registration, not from
// a handler that remembers to write it.
func TestScoped_EveryRegisteredToolIsLogged(t *testing.T) {
	s := New(nil, nil, nil)
	for name := range registered(t) {
		t.Run(name, func(t *testing.T) {
			var req mcpgo.CallToolRequest
			req.Params.Name = name
			lines, _ := captureLog(t, func() {
				res, err := s.mcp.GetTool(name).Handler(context.Background(), req)
				require.NoError(t, err)
				require.True(t, res.IsError, "no actor: refused")
			})
			require.Len(t, lines, 1)
			require.Equal(t, name, lines[0].Tool)
			require.Equal(t, "refused", lines[0].Outcome)
		})
	}
}

func ptr(s string) *string { return &s }
