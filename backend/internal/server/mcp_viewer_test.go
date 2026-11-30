package server_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/viewer"
	"github.com/publiciallc/go-help-desk/backend/internal/mcp"
	authmw "github.com/publiciallc/go-help-desk/backend/internal/middleware"
	"github.com/publiciallc/go-help-desk/backend/internal/server"
)

// viewerDoors is the server's doors, recording the viewer a tool hands the view
// door: the one the call arrived with.
type viewerDoors struct {
	*server.Server
	mu   sync.Mutex
	seen []viewer.Viewer
	ctx  []viewer.Viewer
	has  []bool
}

func (d *viewerDoors) TicketView(ctx context.Context, v viewer.Viewer, t ticket.Ticket, withThread bool) (any, error) {
	ctxViewer, ok := authmw.ViewerFrom(ctx)
	d.mu.Lock()
	d.seen, d.ctx, d.has = append(d.seen, v), append(d.ctx, ctxViewer), append(d.has, ok)
	d.mu.Unlock()
	return d.Server.TicketView(ctx, v, t, withThread)
}

var _ mcp.Doors = (*viewerDoors)(nil)

// ProtectMCP builds the viewer and the transport hands it to the tools, with the
// door set to mcp. The tool passes it to the door as it is, end to end, on both
// transports: a tool that rebuilt one (or read a context with none) would answer
// as Anonymous or as a web viewer, and the call would still "work".
func TestMCP_ToolContextCarriesTheViewerViaMCP(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	tk := ticketFor(t, h, "Has one", h.userID)

	open := map[string]func(t *testing.T, m *mcp.Server) mcpCaller{
		"sse": func(t *testing.T, m *mcp.Server) mcpCaller {
			c := openMCPOn(t, h, h.apiKey, m)
			t.Cleanup(c.closeBody)
			return c
		},
		"streamable": func(t *testing.T, m *mcp.Server) mcpCaller {
			ts := httptest.NewServer(h.srv.ProtectMCP(m.Handler()))
			t.Cleanup(ts.Close)
			c := &streamConn{base: ts.URL, url: ts.URL + "/mcp", header: http.Header{}}
			h.authorizeHeader(t, c.header, h.apiKey)
			return c
		},
	}
	for name, mk := range open {
		t.Run(name, func(t *testing.T) {
			spy := &viewerDoors{Server: h.srv}
			m := mcp.New(h.ticketSvc, nil, spy, h.categorySvc, nil, nil).WithCustomFields(h.customFieldSvc)
			text, isErr := mcpToolText(t, mk(t, m).call(t, "get_ticket", map[string]any{"id": tk.ID.String()}))
			require.False(t, isErr, text)

			require.Len(t, spy.seen, 1, "the tool asked the view door once")
			require.True(t, spy.has[0], "the tool's context carries a viewer")
			require.Equal(t, spy.ctx[0], spy.seen[0], "and it is the one the door was given")
			v := spy.seen[0]
			require.Equal(t, viewer.ViaMCP, v.Via, "arriving through MCP, whatever door the credential came by")
			require.Equal(t, viewer.Staff, v.Kind)
			require.Equal(t, h.staffID, v.UserID)
			require.True(t, v.Machine)
			require.Equal(t, viewer.CredentialAPIKey, v.Credential)
		})
	}
}

// An MCP call builds the viewer once, in ProtectMCP, and the tools and the doors
// read that one rather than building another per ticket.
func TestMCP_ViewerIsBuiltOncePerCall(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	tk := ticketFor(t, h, "Has one", h.userID)
	rec := useRecordingSettings(h)

	for _, tr := range mcpTransports {
		t.Run(tr.name, func(t *testing.T) {
			c := tr.open(t, h, h.apiKey)

			rec.reset()
			text, isErr := mcpToolText(t, c.call(t, "get_ticket", map[string]any{"id": tk.ID.String()}))
			require.False(t, isErr, text)
			require.Equal(t, 1, rec.snapshots(), "one viewer for the call, however many checks it makes")

			rec.reset()
			text, isErr = mcpToolText(t, c.call(t, "list_tickets", map[string]any{}))
			require.False(t, isErr, text)
			require.Equal(t, 1, rec.snapshots(), "a listing is one viewer, not one per ticket")
		})
	}
}
