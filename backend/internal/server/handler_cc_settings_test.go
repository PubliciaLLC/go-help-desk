package server_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
)

// Each CC switch depends on an email the person needs, so without SMTP turning
// it on is refused with email_required, as signup and guest submission are (#456).
// Turning it on with email configured is accepted.
func TestGuestCCEnabled_RefusedWithoutEmail(t *testing.T) {
	testCCSwitchNeedsEmail(t, admin.KeyGuestCCEnabled)
}

func TestTicketCCEnabled_RefusedWithoutEmail(t *testing.T) {
	testCCSwitchNeedsEmail(t, admin.KeyTicketCCEnabled)
}

func TestTicketCCAttachmentsEnabled_RefusedWithoutEmail(t *testing.T) {
	testCCSwitchNeedsEmail(t, admin.KeyTicketCCAttachmentsEnabled)
}

// An install that already has it on keeps it, and its other saves go through.
func TestTicketCCAttachmentsEnabled_AlreadyOnIsKeptWithoutEmail(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	require.NoError(t, h.adminSvc.SetBool(ctx, admin.KeyTicketCCAttachmentsEnabled, true))

	status, _ := patchEmailSettings(t, h, map[string]any{admin.KeyTicketCCAttachmentsEnabled: true, "site_name": "Renamed"})
	require.Equal(t, http.StatusNoContent, status)
	on, err := h.adminSvc.GetBool(ctx, admin.KeyTicketCCAttachmentsEnabled)
	require.NoError(t, err)
	require.True(t, on)

	status, _ = patchEmailSettings(t, h, map[string]any{admin.KeyTicketCCAttachmentsEnabled: false})
	require.Equal(t, http.StatusNoContent, status, "turning it off is always allowed")
}

func testCCSwitchNeedsEmail(t *testing.T, key string) {
	t.Helper()
	t.Run("email off refuses and writes nothing", func(t *testing.T) {
		h, cleanup := newHarness(t)
		defer cleanup()

		status, e := patchEmailSettings(t, h, map[string]any{key: true})
		require.Equal(t, http.StatusBadRequest, status)
		require.Equal(t, "email_required", e.Error.Code)
		on, err := h.adminSvc.GetBool(context.Background(), key)
		if err == nil {
			require.False(t, on, "a refused write was stored")
		}
	})
	t.Run("email on accepts", func(t *testing.T) {
		h, cleanup := newHarnessCfg(t, 0, "", emailOn)
		defer cleanup()

		status, _ := patchEmailSettings(t, h, map[string]any{key: true})
		require.Equal(t, http.StatusNoContent, status)
		on, err := h.adminSvc.GetBool(context.Background(), key)
		require.NoError(t, err)
		require.True(t, on)
	})
}

// A CC switch is a JSON boolean, and a CC limit is an integer in its range: a
// value that is accepted and then read as the default is refused instead.
func TestCCSettings_RefusesWrongTypesAndOutOfRange(t *testing.T) {
	cases := []struct {
		name string
		body map[string]any
	}{
		{"switch as a string", map[string]any{admin.KeyTicketCCEnabled: "yes"}},
		{"switch as null", map[string]any{admin.KeyGuestCCEnabled: nil}},
		{"copy uploads switch as a string", map[string]any{admin.KeyTicketCCAttachmentsEnabled: "yes"}},
		{"max per ticket above range", map[string]any{admin.KeyTicketCCMaxPerTicket: 26}},
		{"adds per hour below range", map[string]any{admin.KeyTicketCCAddsPerHour: 0}},
		{"new per address per day above range", map[string]any{admin.KeyTicketCCNewPerAddressPerDay: 21}},
		{"guest adds per day below range", map[string]any{admin.KeyTicketCCGuestAddsPerDay: 3}},
		{"guest adds per day above range", map[string]any{admin.KeyTicketCCGuestAddsPerDay: 1001}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h, cleanup := newHarnessCfg(t, 0, "", emailOn)
			defer cleanup()
			status, _ := patchEmailSettings(t, h, tc.body)
			require.Equal(t, http.StatusBadRequest, status)
		})
	}
}

// /site says whether copy recipients are on and how many a ticket may have,
// so the ticket page can show the limit. Public, like the other site keys.
func TestSite_CarriesCCKeys(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	get := func() map[string]any {
		rec := httptest.NewRecorder()
		h.srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/site", nil))
		b, _ := io.ReadAll(rec.Result().Body)
		var out map[string]any
		require.NoError(t, json.Unmarshal(b, &out), string(b))
		return out
	}

	cfg := get()
	require.Equal(t, false, cfg["guest_cc_enabled"])
	require.Equal(t, false, cfg["ticket_cc_enabled"])
	require.EqualValues(t, 10, cfg["ticket_cc_max_per_ticket"])
	require.Equal(t, false, cfg["ticket_cc_attachments_enabled"])

	require.NoError(t, h.adminSvc.SetBool(ctx, admin.KeyGuestCCEnabled, true))
	require.NoError(t, h.adminSvc.SetBool(ctx, admin.KeyTicketCCEnabled, true))
	require.NoError(t, h.adminSvc.SetBool(ctx, admin.KeyTicketCCAttachmentsEnabled, true))
	require.NoError(t, h.adminSvc.SetInt(ctx, admin.KeyTicketCCMaxPerTicket, 4))
	cfg = get()
	require.Equal(t, true, cfg["guest_cc_enabled"])
	require.Equal(t, true, cfg["ticket_cc_enabled"])
	require.EqualValues(t, 4, cfg["ticket_cc_max_per_ticket"])
	require.Equal(t, true, cfg["ticket_cc_attachments_enabled"])
	// A copy's link needs the size limit with guest uploads off (copy recipients
	// only), so /site carries the limits while either upload switch is on.
	require.NoError(t, h.adminSvc.SetBool(ctx, admin.KeyGuestAttachmentsEnabled, false))
	cfg = get()
	require.Equal(t, true, cfg["ticket_cc_attachments_enabled"])
	require.Contains(t, cfg, "guest_attachment_max_bytes")
}
