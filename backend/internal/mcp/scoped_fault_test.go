package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	mcpgo "github.com/mark3labs/mcp-go/mcp"
	mcpserver "github.com/mark3labs/mcp-go/server"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/viewer"
	authmw "github.com/publiciallc/go-help-desk/backend/internal/middleware"
)

// outcome says how a call ended: "ok", "refused" (an answer that says no, because
// of what the caller sent or may do) or "error" (the server's own fault: a
// failure from below that the caller is told nothing about, an answer it could
// not serialise, a panic). An operator who alerts on outcome=error must hear
// about a database outage, and must not hear about a mistyped argument.
func TestScoped_OutcomeSeparatesAFaultFromARefusal(t *testing.T) {
	uid := uuid.New()
	a := &authmw.Actor{UserID: uid, Role: user.RoleStaff, MFAPassed: true}
	v := viewer.Viewer{Kind: viewer.Staff, UserID: uid}

	cases := []struct {
		name    string
		h       toolHandler
		wantOut string
		wantMsg string
	}{
		{"an answer", func(ctx context.Context, _ mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
			return jsonResult(ctx, map[string]any{"a": 1})
		}, "ok", ""},
		{"a refusal the tool wrote", func(context.Context, mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
			return errResult("not found: ticket")
		}, "refused", "not found: ticket"},
		{"a validation refusal from below", func(ctx context.Context, _ mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
			return storeErr(ctx, "create ticket", fmt.Errorf("subject: %w", ticket.ErrValidation))
		}, "refused", ""},
		{"a role boundary", func(ctx context.Context, _ mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
			return storeErr(ctx, "update ticket", ticket.ErrForbidden)
		}, "refused", forbiddenMessage},
		{"a commit whose outcome is unknown", func(ctx context.Context, _ mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
			// The change may have been saved: the words say so, and the call is a fault.
			return storeErr(ctx, "create ticket", fmt.Errorf("creating ticket: %w", ticket.ErrCommitUnknown))
		}, "error", "create ticket: the change may have been saved; check before trying again"},
		{"a failure from below", func(ctx context.Context, _ mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
			return storeErr(ctx, "update ticket", errors.New("connection refused"))
		}, "error", "update ticket failed"},
		{"a ticket that cannot be encoded", func(ctx context.Context, _ mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
			// A requester's rows are narrowed through JSON; staff's are not.
			return shaped(ctx, viewer.Viewer{Kind: viewer.Requester, UserID: uid}, make(chan int))
		}, "error", "could not encode the ticket"},
		{"an answer that cannot be serialised", func(ctx context.Context, _ mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
			return jsonResult(ctx, map[string]any{"subject": make(chan int)})
		}, "error", "internal error"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var res *mcpgo.CallToolResult
			lines, raw := captureLog(t, func() {
				var err error
				res, err = scopedTool("get_ticket", tc.h)(ctxViewed(a, v), mcpgo.CallToolRequest{})
				require.NoError(t, err)
			})
			require.Len(t, lines, 1, raw)
			require.Equal(t, tc.wantOut, lines[0].Outcome)
			if tc.wantMsg != "" {
				require.Equal(t, tc.wantMsg, resultText(t, res))
			}
		})
	}

	// The mark belongs to one call: a fault on the first leaves the second, on
	// the same incoming context, an "ok".
	t.Run("the mark is per call", func(t *testing.T) {
		ctx := ctxViewed(a, v)
		fails := scopedTool("get_ticket", func(ctx context.Context, _ mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
			return storeErr(ctx, "update ticket", errors.New("boom"))
		})
		works := scopedTool("get_ticket", func(ctx context.Context, _ mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
			return jsonResult(ctx, map[string]any{"a": 1})
		})
		lines, _ := captureLog(t, func() {
			_, _ = fails(ctx, mcpgo.CallToolRequest{})
			_, _ = works(ctx, mcpgo.CallToolRequest{})
		})
		require.Len(t, lines, 2)
		require.Equal(t, "error", lines[0].Outcome)
		require.Equal(t, "ok", lines[1].Outcome)
	})

	// storeErr is also called with no scoped around it (a handler under test):
	// there is nothing to mark and nothing to trip over.
	t.Run("storeErr outside scoped", func(t *testing.T) {
		res, err := storeErr(context.Background(), "update ticket", errors.New("boom"))
		require.NoError(t, err)
		require.Equal(t, "update ticket failed", resultText(t, res))
	})
}

// A tool that panics still leaves its line, and the caller is told "internal
// error" and nothing of the panic.
func TestScoped_APanickingToolLeavesALineAndAnswersInternalError(t *testing.T) {
	uid := uuid.New()
	a := &authmw.Actor{UserID: uid, Role: user.RoleStaff, MFAPassed: true}
	v := viewer.Viewer{Kind: viewer.Staff, UserID: uid}

	var res *mcpgo.CallToolResult
	var callErr error
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&buf, nil)))
	defer slog.SetDefault(prev)

	require.NotPanics(t, func() {
		res, callErr = scopedTool("get_ticket", func(context.Context, mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
			panic("SECRET-PANIC-TEXT")
		})(ctxViewed(a, v), mcpgo.CallToolRequest{Params: mcpgo.CallToolParams{Name: "get_ticket",
			Arguments: map[string]any{"id": "GHD-2026-000001"}}})
	})
	require.NoError(t, callErr)
	require.True(t, res.IsError)
	require.Equal(t, "internal error", resultText(t, res))

	var tool, failed []map[string]any
	for _, raw := range strings.Split(strings.TrimSpace(buf.String()), "\n") {
		var m map[string]any
		require.NoError(t, json.Unmarshal([]byte(raw), &m))
		switch m["msg"] {
		case "mcp tool":
			tool = append(tool, m)
		case "mcp tool panicked":
			failed = append(failed, m)
		}
	}
	require.Len(t, tool, 1, "one call, one line: %s", buf.String())
	require.Equal(t, "error", tool[0]["outcome"])
	require.Equal(t, "get_ticket", tool[0]["tool"])
	require.Equal(t, "GHD-2026-000001", tool[0]["ticket"])
	require.Len(t, failed, 1, buf.String())
	require.Equal(t, "ERROR", failed[0]["level"])
	require.Equal(t, "get_ticket", failed[0]["tool"])
	require.Contains(t, failed[0]["panic"], "SECRET-PANIC-TEXT", "the operator sees what happened")
}

// probeServer is a server with two test-only tools registered the way every tool
// is (addTool, so behind scoped), served on both transports with the same actor
// injected as ProtectMCP would.
func probeServer(t *testing.T) *httptest.Server {
	t.Helper()
	s := New(nil, nil, nil)
	s.addTool(newTool("panic_probe", mcpgo.WithDescription("test only")),
		func(context.Context, mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
			panic("SECRET-PANIC-TEXT")
		})
	s.addTool(newTool("ok_probe", mcpgo.WithDescription("test only")),
		func(ctx context.Context, _ mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
			return jsonResult(ctx, map[string]any{"fine": true})
		})

	a := &authmw.Actor{UserID: uuid.New(), Role: user.RoleStaff, MFAPassed: true}
	inject := func(ctx context.Context, _ *http.Request) context.Context {
		return context.WithValue(ctx, actorCtxKey{}, a)
	}
	sse := mcpserver.NewSSEServer(s.mcp, mcpserver.WithStaticBasePath("/mcp"), mcpserver.WithSSEContextFunc(inject))
	streamable := mcpserver.NewStreamableHTTPServer(s.mcp,
		mcpserver.WithSessionIdManager(&noSessions{}),
		mcpserver.WithDisableStreaming(true),
		mcpserver.WithHTTPContextFunc(inject))
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/mcp" {
			streamable.ServeHTTP(w, r)
			return
		}
		sse.ServeHTTP(w, r)
	}))
	t.Cleanup(ts.Close)
	return ts
}

func callBody(id int, tool string) string {
	return fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":"tools/call","params":{"name":%q,"arguments":{}}}`, id, tool)
}

// toolAnswer is the text of the one content block of a tools/call response, and
// whether the call was an error.
func toolAnswer(t *testing.T, raw string) (string, bool) {
	t.Helper()
	var out struct {
		Result struct {
			IsError bool `json:"isError"`
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
		} `json:"result"`
		Error *struct{ Message string } `json:"error"`
	}
	require.NoError(t, json.Unmarshal([]byte(raw), &out), raw)
	require.Nil(t, out.Error, "a tool's panic must not become a protocol error that carries its text: %s", raw)
	require.Len(t, out.Result.Content, 1, raw)
	return out.Result.Content[0].Text, out.Result.IsError
}

// A panic in a tool must not take the process down on either transport: over
// SSE mcp-go runs the call in a goroutine of its own, outside every net/http
// recovery, so an unrecovered panic there ends the process. After it, the same
// transport still answers.
func TestScoped_APanickingToolOverBothTransportsLeavesTheServerServing(t *testing.T) {
	run := func(t *testing.T, call func(id int, tool string) string) {
		lines, raw := captureLog(t, func() {
			text, isErr := toolAnswer(t, call(1, "panic_probe"))
			require.True(t, isErr)
			require.Equal(t, "internal error", text)

			text, isErr = toolAnswer(t, call(2, "ok_probe"))
			require.False(t, isErr, "the server serves the next call")
			require.Contains(t, text, "fine")
		})
		require.Len(t, lines, 2, raw)
		require.Equal(t, "panic_probe", lines[0].Tool)
		require.Equal(t, "error", lines[0].Outcome)
		require.Equal(t, "ok_probe", lines[1].Tool)
		require.Equal(t, "ok", lines[1].Outcome)
	}

	t.Run("streamable http", func(t *testing.T) {
		ts := probeServer(t)
		run(t, func(id int, tool string) string {
			req, err := http.NewRequest(http.MethodPost, ts.URL+"/mcp", strings.NewReader(callBody(id, tool)))
			require.NoError(t, err)
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Accept", "application/json, text/event-stream")
			resp, err := (&http.Client{Timeout: 5 * time.Second}).Do(req)
			require.NoError(t, err)
			defer resp.Body.Close()
			b, err := io.ReadAll(resp.Body)
			require.NoError(t, err)
			require.Equal(t, http.StatusOK, resp.StatusCode, string(b))
			return string(b)
		})
	})

	t.Run("sse", func(t *testing.T) {
		ts := probeServer(t)
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/mcp/sse", nil)
		require.NoError(t, err)
		resp, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		defer resp.Body.Close()
		br := bufio.NewReader(resp.Body)

		// readData is the data line of the next event.
		readData := func() string {
			for {
				line, err := br.ReadString('\n')
				require.NoError(t, err)
				if data, ok := strings.CutPrefix(line, "data: "); ok {
					return strings.TrimSpace(data)
				}
			}
		}
		endpoint := readData()
		require.Contains(t, endpoint, "sessionId=")

		run(t, func(id int, tool string) string {
			post, err := http.Post(ts.URL+endpoint, "application/json", strings.NewReader(callBody(id, tool)))
			require.NoError(t, err)
			_ = post.Body.Close()
			require.Equal(t, http.StatusAccepted, post.StatusCode)
			return readData()
		})
	})
}
