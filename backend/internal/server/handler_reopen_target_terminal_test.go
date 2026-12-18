package server_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/ticket"
)

// The reopen target is where a requester's reply sends a Resolved ticket. New
// is the answer to "reopen", and a custom status is a refinement of it; Resolved
// and Closed are the opposite of reopening. The settings page offers neither,
// and the server refuses them, so a script cannot store one: with Closed
// stored, a requester's reply closed the ticket.
func TestUpdateSettings_ReopenTargetRefusesTerminalStatuses(t *testing.T) {
	cases := []struct {
		name     string
		value    string
		wantCode string // empty means accepted
	}{
		{"Closed", ticket.StatusNameClosed, "invalid_reopen_target"},
		{"Resolved", ticket.StatusNameResolved, "invalid_reopen_target"},
		{"New", ticket.StatusNameNew, ""},
		{"empty", "", ""},
		{"an active custom status", "Awaiting parts", ""},
		{"a name that matches nothing", "No such status", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h, cleanup := newHarness(t)
			defer cleanup()
			if c.value == "Awaiting parts" {
				mkStatus(t, h, c.value)
			}
			sess := signInAsAdmin(t, h)
			before := h.adminSvc.ReopenTargetStatusName(context.Background())

			res, body := sess.send(t, http.MethodPatch, "/api/v1/admin/settings",
				map[string]any{"reopen_target_status_name": c.value})

			if c.wantCode == "" {
				require.Equal(t, http.StatusNoContent, res.StatusCode, "body: %s", body)
				return
			}
			require.Equal(t, http.StatusBadRequest, res.StatusCode, "body: %s", body)
			var got struct {
				Error struct{ Code string }
			}
			require.NoError(t, json.Unmarshal(body, &got))
			require.Equal(t, c.wantCode, got.Error.Code)
			require.Equal(t, before, h.adminSvc.ReopenTargetStatusName(context.Background()),
				"a refused request writes nothing")
		})
	}
}

// A value stored before the refusal existed (1.2 and the early Beta took any
// string) must not close the ticket or leave it Resolved: it reopens into New,
// by every path that reopens.
func TestReopenTarget_TerminalTargetFallsBackToNew_OnEveryPath(t *testing.T) {
	for _, stored := range []string{ticket.StatusNameClosed, ticket.StatusNameResolved} {
		for _, p := range reopenPaths() {
			t.Run(p.name+"/stored "+stored, func(t *testing.T) {
				h, cleanup := newHarness(t)
				defer cleanup()
				require.NoError(t, h.adminSvc.SetString(context.Background(), admin.KeyReopenTargetStatusName, stored))
				id := p.reopen(t, h)
				require.Equal(t, ticket.StatusNameNew, statusOfString(t, h, id))
			})
		}
	}
}
