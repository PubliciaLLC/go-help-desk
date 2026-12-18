package server_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
)

// Every audit entry says which door it came through and which credential
// opened it (1.3.0, migration 000075). These tests file a ticket through each
// door and read what the "created" entry says, straight from the table.

type provenance struct {
	via, kind sql.NullString
	id        uuid.NullUUID
}

func createdProvenance(t *testing.T, h *harness, ticketID uuid.UUID) provenance {
	t.Helper()
	var p provenance
	require.NoError(t, h.tx.QueryRowContext(context.Background(), `SELECT via, credential_kind, credential_id FROM audit_log
		WHERE entity_type = 'ticket' AND entity_id = $1 AND action = 'created'`, ticketID).Scan(&p.via, &p.kind, &p.id))
	return p
}

func fileTicket(t *testing.T, h *harness, do func() *http.Response) uuid.UUID {
	t.Helper()
	res := do()
	b := readAll(t, res)
	require.Equal(t, http.StatusCreated, res.StatusCode, "body: %s", b)
	var out struct {
		ID uuid.UUID `json:"id"`
	}
	require.NoError(t, json.Unmarshal(b, &out))
	return out.ID
}

func ticketBody(h *harness) map[string]any {
	return map[string]any{"subject": "Provenance", "description": "x", "category_id": h.catID.String()}
}

func (h *harness) keyRowID(t *testing.T, userID uuid.UUID) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	require.NoError(t, h.tx.QueryRowContext(context.Background(), `SELECT id FROM api_keys WHERE user_id = $1 ORDER BY created_at LIMIT 1`, userID).Scan(&id))
	return id
}

func TestAuditProvenance_KeyRequestRecordsCredential(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	id := fileTicket(t, h, func() *http.Response { return h.do(t, http.MethodPost, "/api/v1/tickets", ticketBody(h)) })
	p := createdProvenance(t, h, id)
	require.Equal(t, "api", p.via.String)
	require.Equal(t, "api_key", p.kind.String)
	require.Equal(t, h.keyRowID(t, h.staffID), p.id.UUID, "the key's row id, which the key screens show")
}

func TestAuditProvenance_OAuthClientRecordsClientRow(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	c := h.newServiceClient(t, "Provenance sync", "tickets:read", "tickets:write")

	id := fileTicket(t, h, func() *http.Response {
		return h.doBearer(t, c.Token, http.MethodPost, "/api/v1/tickets", ticketBody(h))
	})
	p := createdProvenance(t, h, id)
	require.Equal(t, "api", p.via.String)
	require.Equal(t, "oauth_client", p.kind.String)
	require.Equal(t, c.ID, p.id.UUID, "the oauth_clients row id, not the public client_id")
}

func TestAuditProvenance_SessionHasNoCredential(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	for _, w := range []who{asStaff, asAdmin, asReporter} {
		id := fileTicket(t, h, func() *http.Response {
			return h.doSession(t, h.session(t, w), http.MethodPost, "/api/v1/tickets", ticketBody(h))
		})
		p := createdProvenance(t, h, id)
		require.Equal(t, "web", p.via.String)
		require.False(t, p.kind.Valid, "a session is not a credential: NULL, not 'session'")
		require.False(t, p.id.Valid)
	}
}

func TestAuditProvenance_GuestCreateIsGuest(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	require.NoError(t, h.adminSvc.SetBool(context.Background(), admin.KeyGuestSubmissionEnabled, true))

	code, body := h.guestCreate(t, nil)
	require.Equal(t, http.StatusCreated, code, string(body))
	var created struct {
		Tracking string `json:"tracking_number"`
	}
	require.NoError(t, json.Unmarshal(body, &created))
	var id uuid.UUID
	require.NoError(t, h.tx.QueryRowContext(context.Background(), `SELECT id FROM tickets WHERE tracking_number = $1`, created.Tracking).Scan(&id))

	p := createdProvenance(t, h, id)
	require.Equal(t, "guest", p.via.String)
	require.False(t, p.kind.Valid)
	require.False(t, p.id.Valid)

}

func TestAuditProvenance_MCPRecordsMCP(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	keyID := h.keyRowID(t, h.staffID)

	for _, tr := range mcpTransports {
		t.Run(tr.name, func(t *testing.T) {
			c := tr.open(t, h, h.apiKey)
			args := ticketBody(h)
			text, isErr := mcpToolText(t, c.call(t, "create_ticket", args))
			require.False(t, isErr, text)
			var out struct {
				ID uuid.UUID `json:"id"`
			}
			require.NoError(t, json.Unmarshal([]byte(text), &out), text)

			p := createdProvenance(t, h, out.ID)
			require.Equal(t, "mcp", p.via.String, "the door is MCP even though the credential is a key")
			require.Equal(t, "api_key", p.kind.String)
			require.Equal(t, keyID, p.id.UUID)
		})
	}

	// An OAuth client over MCP: the same door, the client's row.
	cl := h.newServiceClient(t, "Provenance MCP", "tickets:read", "tickets:write")
	sess := newMCPSession(t, h, cl.Token)
	text, isErr := sess.tool("create_ticket", ticketBody(h))
	require.False(t, isErr, text)
	var out struct {
		ID uuid.UUID `json:"id"`
	}
	require.NoError(t, json.Unmarshal([]byte(text), &out), text)
	p := createdProvenance(t, h, out.ID)
	require.Equal(t, "mcp", p.via.String)
	require.Equal(t, "oauth_client", p.kind.String)
	require.Equal(t, cl.ID, p.id.UUID)
}
