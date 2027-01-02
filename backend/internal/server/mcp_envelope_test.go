package server_test

import (
	"context"
	"encoding/json"
	"net/http"
	"sort"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// F2 (H3-H5): what the MCP endpoint says about itself and what it lists, over
// the real transport and with real credentials.

// seedKey is a key of the seeded staff member carrying exactly these scopes,
// stored as they are (the API would refuse some: this is what an upgraded
// database may hold).
func seedKey(t *testing.T, h *harness, scopes ...string) string {
	t.Helper()
	raw, _, err := auth.GenerateToken()
	require.NoError(t, err)
	raw = "GHD_" + raw
	require.NoError(t, h.authStore.CreateAPIKey(context.Background(), auth.APIKey{
		ID: uuid.New(), Name: "seeded", HashedToken: auth.HashToken(raw), UserID: h.staffID,
		Scopes: scopes, CreatedAt: time.Now(),
	}, user.RoleStaff))
	return raw
}

func listedOver(t *testing.T, h *harness, token string) []string {
	t.Helper()
	c := openStream(t, h, token)
	resp, body := c.rpc(t, "tools/list", nil)
	require.Equal(t, http.StatusOK, resp.StatusCode, body)
	var list struct {
		Result struct {
			Tools []struct {
				Name string `json:"name"`
			} `json:"tools"`
		} `json:"result"`
	}
	require.NoError(t, json.Unmarshal([]byte(body), &list), body)
	require.NotNil(t, list.Result.Tools, "an empty list is [], not null: %s", body)
	var out []string
	for _, tl := range list.Result.Tools {
		out = append(out, tl.Name)
	}
	sort.Strings(out)
	return out
}

// tools/list shows each caller the tools it could call: nine to a requester,
// eleven to staff and administrators, six to a key that may only read, and none
// to a key with no tickets scope, however it is spelt.
func TestToolsList_PerCaller(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	all := []string{"add_reply", "assign_ticket", "create_follow_up", "create_ticket", "get_ticket", "list_attachments",
		"list_categories", "list_statuses", "list_ticket_fields", "list_tickets", "update_ticket_status"}
	var requester []string
	for _, n := range all {
		if n != "assign_ticket" && n != "update_ticket_status" {
			requester = append(requester, n)
		}
	}
	reads := []string{"get_ticket", "list_attachments", "list_categories", "list_statuses", "list_ticket_fields", "list_tickets"}

	for name, c := range map[string]struct {
		token string
		want  []string
	}{
		"a requester's session":                 {h.asRequester, requester},
		"a staff key":                           {h.apiKey, all},
		"an administrator's key":                {h.adminKey, all},
		"an administrator's key, tickets:read":  {mintKey(t, h, []string{"tickets:read"}), reads},
		"an administrator's key, tickets:write": {mintKey(t, h, []string{"tickets:write"}), all},
		"a staff key, tickets:read":             {seedKey(t, h, "tickets:read"), reads},
		"a key with only users:read":            {seedKey(t, h, "users:read"), []string{}},
		"a key with no scopes":                  {mintLegacyKey(t, h), []string{}},
		"a key with the wildcard":               {seedKey(t, h, "*"), []string{}},
		"a key with tickets:*":                  {seedKey(t, h, "tickets:*"), []string{}},
		"a key with malformed scopes":           {seedKey(t, h, "tickets", ":read", "tickets:", "tickets:delete"), []string{}},
	} {
		t.Run(name, func(t *testing.T) {
			got := listedOver(t, h, c.token)
			if c.want == nil {
				c.want = []string{}
			}
			if got == nil {
				got = []string{}
			}
			require.Equal(t, c.want, got)
		})
	}

	t.Run("an OAuth client", func(t *testing.T) {
		listed := func(token string) []string {
			res := newMCPSession(t, h, token).call("tools/list", nil)
			var out []string
			for _, x := range res["tools"].([]any) {
				out = append(out, x.(map[string]any)["name"].(string))
			}
			sort.Strings(out)
			return out
		}
		require.Equal(t, reads, listed(h.newServiceClient(t, "Reader", "tickets:read").Token))
		require.Equal(t, all, listed(h.newServiceClient(t, "Writer", "tickets:read", "tickets:write").Token))
	})
	t.Run("nobody", func(t *testing.T) {
		resp, _ := openStream(t, h, "").rpc(t, "tools/list", nil)
		require.Equal(t, http.StatusUnauthorized, resp.StatusCode)
	})
}

// A tool the list leaves out is still refused when called, by the tool itself,
// over the real transport.
func TestToolsList_ACallToAFilteredOutToolIsRefused(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	tk := reporterOpenTicket(t, h)
	closed := statusIDNamed(t, h, ticket.StatusNameClosed).String()

	for _, tr := range mcpTransports {
		t.Run(tr.name, func(t *testing.T) {
			req := tr.open(t, h, h.asRequester)
			require.Equal(t, "you do not have permission to perform this action",
				mcpRefused(t, req, "assign_ticket", map[string]any{"ticket_id": tk.ID.String(), "assignee_user_id": h.staffID.String()}))
			require.Equal(t, "you do not have permission to perform this action",
				mcpRefused(t, req, "update_ticket_status", map[string]any{"ticket_id": tk.ID.String(), "status_id": closed}))

			ro := tr.open(t, h, mintKey(t, h, []string{"tickets:read"}))
			before := ticketCount(t, h)
			require.Equal(t, "this credential does not carry the tickets:write scope",
				mcpRefused(t, ro, "create_ticket", map[string]any{"subject": "x", "description": "d", "category_id": h.catID.String()}))
			require.Equal(t, "this credential does not carry the tickets:write scope",
				mcpRefused(t, ro, "add_reply", map[string]any{"ticket_id": tk.ID.String(), "body": "x"}))
			require.Equal(t, before, ticketCount(t, h))
		})
	}
}

// initialize carries the instructions over the real transport.
func TestInitialize_OverTheTransportHasInstructions(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	resp, body := openStream(t, h, h.asRequester).rpc(t, "initialize", initializeParams)
	require.Equal(t, http.StatusOK, resp.StatusCode, body)
	var out struct {
		Result struct {
			Instructions string `json:"instructions"`
		} `json:"result"`
	}
	require.NoError(t, json.Unmarshal([]byte(body), &out))
	require.Contains(t, out.Result.Instructions, `{"untrusted_text": "..."}`)
	require.Contains(t, out.Result.Instructions, "confirm with the person before calling them")
	require.Contains(t, out.Result.Instructions, "a credential with tickets:read only")
}

// The same refusals of a limit or offset on both surfaces, in the same words:
// REST says them with a 400, MCP as the tool's answer.
func TestListPaging_SameRefusalsOnBothSurfaces(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	reporterOpenTicket(t, h)
	c := mcpTransports[0].open(t, h, h.apiKey)

	for name, tc := range map[string]struct {
		query string
		args  map[string]any
		words string
	}{
		"limit zero":        {"limit=0", map[string]any{"limit": 0}, "limit must be a whole number from 1"},
		"limit negative":    {"limit=-5", map[string]any{"limit": -5}, "limit must be a whole number from 1"},
		"limit fractional":  {"limit=20.5", map[string]any{"limit": 20.5}, "limit must be a whole number from 1"},
		"offset negative":   {"offset=-1", map[string]any{"offset": -1}, "offset must be a whole number from 0"},
		"offset fractional": {"offset=1.5", map[string]any{"offset": 1.5}, "offset must be a whole number from 0"},
	} {
		t.Run(name, func(t *testing.T) {
			res := h.do(t, http.MethodGet, "/api/v1/tickets?scope=visible&"+tc.query, nil)
			body := readBody(t, res)
			require.Equal(t, http.StatusBadRequest, res.StatusCode, body)
			require.Equal(t, tc.words, messageOf(t, []byte(body)))
			require.Equal(t, tc.words, mcpRefused(t, c, "list_tickets", tc.args))
		})
	}
}

// What differs on purpose: REST gives a page of 100 and at most 200, MCP a page
// of 20 and at most 100, because an MCP answer goes into a model's context. A
// limit above the maximum is clamped, not refused, on both.
func TestListPaging_SurfaceMaxima(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	for i := 0; i < 205; i++ {
		_, err := h.ticketSvc.Create(ctx, ticket.CreateInput{DescriptionFormat: ticket.TextFormatPlain, SourceChannel: ticket.ChannelWeb,
			Subject: "Paging", Description: "x", CategoryID: h.catID, ReporterUserID: &h.userID})
		require.NoError(t, err)
	}
	rest := func(query string) int {
		res := h.doAsAdmin(t, http.MethodGet, "/api/v1/tickets?scope=all"+query, nil)
		body := readBody(t, res)
		require.Equal(t, http.StatusOK, res.StatusCode, body)
		var rows []json.RawMessage
		require.NoError(t, json.Unmarshal([]byte(body), &rows))
		return len(rows)
	}
	c := mcpTransports[0].open(t, h, h.adminKey)
	mcpN := func(args map[string]any) int {
		text, isErr := mcpToolText(t, c.call(t, "list_tickets", args))
		require.False(t, isErr, text)
		var rows []json.RawMessage
		require.NoError(t, json.Unmarshal([]byte(text), &rows))
		return len(rows)
	}

	require.Equal(t, 100, rest(""), "REST's default page")
	require.Equal(t, 200, rest("&limit=200"), "REST allows 200")
	require.Equal(t, 200, rest("&limit=1000"), "and clamps above it")

	require.Equal(t, 20, mcpN(map[string]any{}), "MCP's default page")
	require.Equal(t, 100, mcpN(map[string]any{"limit": 100}))
	require.Equal(t, 100, mcpN(map[string]any{"limit": 200}), "MCP's maximum is 100, REST's 200")
	require.Equal(t, 100, mcpN(map[string]any{"limit": 100000}), "and clamps above it")
}
