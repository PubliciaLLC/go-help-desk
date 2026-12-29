package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/customfield"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/notification"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
)

// afterCommitAtomic runs then once a change has committed.
type afterCommitAtomic struct {
	ticket.Atomic
	then func()
}

func (a afterCommitAtomic) InTx(ctx context.Context, fn func(ticket.Store, audit.Store, *notification.Changes) error) error {
	err := a.Atomic.InTx(ctx, fn)
	a.then()
	return err
}

// The custom field values of a new ticket are written after it commits. A client
// that hangs up in between has filed the ticket, and must not lose them: a
// required one would leave a ticket that breaks its own rule.
func TestCreate_KeepsTheFieldValuesWhenTheClientHangsUpAfterTheCommit(t *testing.T) {
	for _, door := range []string{"signed in", "guest"} {
		t.Run(door, func(t *testing.T) {
			ctx, hangUp := context.WithCancel(context.Background())
			defer hangUp()
			armed := false
			h, cleanup := newHarnessWrapped(t, func(next ticket.Atomic) ticket.Atomic {
				return afterCommitAtomic{next, func() {
					if armed {
						hangUp()
					}
				}}
			})
			defer cleanup()
			require.NoError(t, h.adminSvc.SetBool(context.Background(), admin.KeyGuestSubmissionEnabled, true))
			field := h.mkField(t, "Serial", customfield.FieldTypeText, nil, 1)
			_, err := h.customFieldSvc.Attach(context.Background(), customfield.Assignment{FieldDefID: field.ID,
				ScopeType: customfield.CategoryScope, ScopeID: h.catID, VisibleOnNew: true, VisibleToGuests: true}, nil)
			require.NoError(t, err)

			body := map[string]any{"subject": "Printer", "description": "jammed", "category_id": h.catID.String(),
				"custom_fields": map[string]string{field.ID.String(): "SN-1"}}
			path := "/api/v1/tickets"
			if door == "guest" {
				path = "/api/v1/guest/tickets"
				body["guest_email"], body["guest_name"] = "visitor@example.test", "Visitor"
			}
			raw, err := json.Marshal(body)
			require.NoError(t, err)
			req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(raw)).WithContext(ctx)
			req.Header.Set("Content-Type", "application/json")
			if door != "guest" {
				h.authorize(t, req, h.asRequester)
			}
			armed = true
			h.srv.ServeHTTP(httptest.NewRecorder(), req)
			require.Error(t, ctx.Err(), "the client is gone")

			var id uuid.UUID
			require.NoError(t, h.tx.QueryRow(`SELECT id FROM tickets WHERE subject = 'Printer'`).Scan(&id))
			var got string
			require.NoError(t, h.tx.QueryRow(`SELECT value FROM ticket_custom_field_values WHERE ticket_id = $1`, id).Scan(&got))
			require.Equal(t, "SN-1", got)
		})
	}
}
