package server_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/customfield"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/viewer"
	"github.com/publiciallc/go-help-desk/backend/internal/mcp"
	authmw "github.com/publiciallc/go-help-desk/backend/internal/middleware"
)

// viewerSpy is a custom-fields service that records the viewer on the context a
// tool hands it: the context get_ticket's own call carries.
type viewerSpy struct {
	*customfield.Service
	mu   sync.Mutex
	seen []viewer.Viewer
	has  []bool
}

func (s *viewerSpy) ListValuesForTicket(ctx context.Context, id uuid.UUID) ([]customfield.TicketFieldValue, error) {
	v, ok := authmw.ViewerFrom(ctx)
	s.mu.Lock()
	s.seen, s.has = append(s.seen, v), append(s.has, ok)
	s.mu.Unlock()
	return s.Service.ListValuesForTicket(ctx, id)
}

var _ mcp.CustomFields = (*viewerSpy)(nil)

// ProtectMCP builds the viewer and the transport hands it to the tools, with the
// door set to mcp. The tool's own context is where the F tools read it, so it is
// asserted there, end to end, on both transports: a tool that read a context
// with no viewer would read Anonymous, and the call would still "work" (the
// Authorizer rebuilds one per call), which is why the count test above cannot
// tell.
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
			spy := &viewerSpy{Service: h.customFieldSvc}
			m := mcp.New(h.ticketSvc, nil, h.srv, h.categorySvc, h.srv, h.srv).WithCustomFields(spy)
			text, isErr := mcpToolText(t, mk(t, m).call(t, "get_ticket", map[string]any{"id": tk.ID.String()}))
			require.False(t, isErr, text)

			require.Len(t, spy.seen, 1, "the tool read the custom values once")
			require.True(t, spy.has[0], "the tool's context carries a viewer")
			v := spy.seen[0]
			require.Equal(t, viewer.ViaMCP, v.Via, "arriving through MCP, whatever door the credential came by")
			require.Equal(t, viewer.Staff, v.Kind)
			require.Equal(t, h.staffID, v.UserID)
			require.True(t, v.Machine)
			require.Equal(t, viewer.CredentialAPIKey, v.Credential)
		})
	}
}

// An MCP call builds the viewer once, in ProtectMCP, and the tools' own
// visibility checks (the Authorizer this Server implements) read that one rather
// than building another per ticket.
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
