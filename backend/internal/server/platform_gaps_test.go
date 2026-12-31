package server_test

// Behaviours that nothing else would notice losing (#1040).

import (
	"encoding/json"
	"io"
	"net"
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/config"
	"github.com/publiciallc/go-help-desk/backend/internal/database/authstore"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
)

// Layouts written outside the application that cannot be read are not kept: the
// next save of the hook, whatever it changes, stores {} in their place.
func TestUpdateWebhook_UnreadableLayoutsBecomeEmptyOnTheNextSave(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := t.Context()

	id := uuid.New()
	require.NoError(t, h.authStore.CreateWebhook(ctx, authstore.WebhookConfig{
		ID: id, URL: "https://example.com/hook", Events: []string{"*"}, Enabled: true,
		CreatedAt: time.Now().UTC().Truncate(time.Millisecond), PayloadFormat: "slack",
	}))
	_, err := h.tx.ExecContext(ctx,
		`UPDATE webhook_configs SET message_layouts = '{"ticket.created": 5}'::jsonb WHERE id = $1`, id)
	require.NoError(t, err)

	res := h.doAsAdminSession(t, http.MethodPatch, "/api/v1/admin/webhooks/"+id.String(),
		map[string]any{"events": []string{"ticket.created"}})
	body := readAll(t, res)
	require.Equal(t, http.StatusOK, res.StatusCode, string(body))

	var stored string
	require.NoError(t, h.tx.QueryRowContext(ctx,
		`SELECT message_layouts::text FROM webhook_configs WHERE id = $1`, id).Scan(&stored))
	require.Equal(t, "{}", stored)
}

// The copy notice ends a copy recipient's mail and nothing else: the preview and
// the test send of a template carry none, with copy recipients on.
func TestEmailTemplates_PreviewAndTestMailCarryNoCopyNotice(t *testing.T) {
	h, smtp, cleanup := harnessWithSMTP(t)
	defer cleanup()
	require.NoError(t, h.adminSvc.SetBool(t.Context(), admin.KeyTicketCCEnabled, true))

	for _, action := range []string{"preview", "test"} {
		res := h.doAsAdminSession(t, http.MethodPost, tmplPath+"/ticket_created/"+action, map[string]any{})
		body := readAll(t, res)
		require.Equal(t, http.StatusOK, res.StatusCode, action+": "+string(body))
		require.NotContains(t, string(body), "copy recipient", action)
	}
	_, data := smtp.snapshot()
	require.Len(t, data, 1)
	require.NotContains(t, data[0], "copy recipient")
	require.NotContains(t, data[0], "Auto-Submitted")
}

// A relay that fails is still a relay being hit: a failed test send spends one of
// the five.
func TestEmailTemplates_AFailedTestSendCountsTowardTheLimit(t *testing.T) {
	// A port nothing listens on.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	_, portStr, err := net.SplitHostPort(ln.Addr().String())
	require.NoError(t, err)
	require.NoError(t, ln.Close())
	port, err := strconv.Atoi(portStr)
	require.NoError(t, err)
	h, cleanup := newHarnessCfg(t, 0, "", func(c *config.Config) {
		c.SMTPHost, c.SMTPPort, c.SMTPFrom = "127.0.0.1", port, "helpdesk@example.com"
	})
	defer cleanup()

	send := func() (int, string) {
		res := h.doAsAdminSession(t, http.MethodPost, tmplPath+"/ticket_created/test", map[string]any{})
		return res.StatusCode, errCode(t, readAll(t, res))
	}
	for i := range 5 {
		status, code := send()
		require.Equal(t, http.StatusBadGateway, status, "send %d", i+1)
		require.Equal(t, "send_failed", code)
	}
	status, code := send()
	require.Equal(t, http.StatusTooManyRequests, status)
	require.Equal(t, "rate_limited", code)
}

// SETUP_TOKEN is compared as sent: space around the right token is a wrong one.
func TestSetup_TokenIsNotTrimmed(t *testing.T) {
	h, cleanup := newBareHarnessCfg(t, func(c *config.Config) { c.SetupToken = testSetupToken })
	defer cleanup()
	for _, sent := range []string{" " + testSetupToken, testSetupToken + " ", testSetupToken + "\n"} {
		res := h.doUnauth(t, http.MethodPost, "/api/v1/setup", setupReqBody(map[string]any{"setup_token": sent}))
		require.Equal(t, http.StatusForbidden, res.StatusCode, "%q", sent)
		require.Equal(t, "setup_token_invalid", setupError(t, res))
	}
}

// The first administrator is stored with every staff-email switch on, the same
// as any other new account. The 201 body is not asserted here: it is built from
// the request, not read back.
func TestSetup_TheFirstAdministratorIsStoredWithEmailSwitchesOn(t *testing.T) {
	h, db, cleanup := newCommittedBareHarness(t)
	defer cleanup()
	res := h.doUnauth(t, http.MethodPost, "/api/v1/setup", setupReqBody(nil))
	res.Body.Close()
	require.Equal(t, http.StatusCreated, res.StatusCode)

	var assigned, activity, group, sla bool
	require.NoError(t, db.QueryRowContext(t.Context(),
		`SELECT email_notify_assigned, email_notify_activity, email_notify_group, email_notify_sla FROM users`,
	).Scan(&assigned, &activity, &group, &sla))
	require.Equal(t, []bool{true, true, true, true}, []bool{assigned, activity, group, sla})
}

// The plugin routes: nothing is installed, and installing and uninstalling are
// not built.
func TestAdminPlugins_EmptyListAndTheTwo501s(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	call := func(method, path string) (int, string) {
		res := h.doAsAdminSession(t, method, path, nil)
		defer res.Body.Close()
		b, err := io.ReadAll(res.Body)
		require.NoError(t, err)
		return res.StatusCode, string(b)
	}
	status, body := call(http.MethodGet, "/api/v1/admin/plugins")
	require.Equal(t, http.StatusOK, status, body)
	require.JSONEq(t, `[]`, body)

	for _, tc := range []struct{ method, path, message string }{
		{http.MethodPost, "/api/v1/admin/plugins", "WASM plugin upload not yet implemented"},
		{http.MethodDelete, "/api/v1/admin/plugins/anything", "plugin uninstall not yet implemented"},
	} {
		status, body := call(tc.method, tc.path)
		require.Equal(t, http.StatusNotImplemented, status, body)
		var e struct {
			Error struct{ Code, Message string } `json:"error"`
		}
		require.NoError(t, json.Unmarshal([]byte(body), &e))
		require.Equal(t, "not_implemented", e.Error.Code)
		require.Equal(t, tc.message, e.Error.Message)
	}
}

// The two password budgets that are not keyed on an address are off at 0 too:
// wrong passwords at sign-in, and a wrong current password on the change form
// and the re-authentication.
func TestPasswordBudgets_LimitZeroTurnsThemOff(t *testing.T) {
	h, cleanup := newHarnessWithRateLimit(t, 0)
	defer cleanup()
	cookie := h.session(t, asStaff)
	for _, tc := range []struct {
		name, method, path string
		body               map[string]any
	}{
		{"sign-in", http.MethodPost, "/api/v1/auth/login", map[string]any{"email": "staff@test.local", "password": "wrong-password"}},
		{"change form", http.MethodPatch, "/api/v1/me/password", map[string]any{"current_password": "wrong-password", "new_password": "a-long-enough-one"}},
		{"reauth", http.MethodPost, "/api/v1/me/reauth", map[string]any{"password": "wrong-password"}},
	} {
		for i := range 12 {
			res := h.doSession(t, cookie, tc.method, tc.path, tc.body)
			body := readAll(t, res)
			require.NotEqual(t, http.StatusTooManyRequests, res.StatusCode, "%s %d: %s", tc.name, i+1, body)
		}
	}
	require.Empty(t, rateRows(t, h, "auth:"))
}
