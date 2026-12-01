package server_test

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/config"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
)

// A fresh install has MCP connections on (H6): the setup transaction writes
// mcp_connections_enabled beside post_upgrade_130_seen, when BASE_URL is one an
// assistant can be sent to. An unusable one leaves it off, and the wizard's
// switch (and the settings page) say why. An upgraded install has no row, which
// reads as off: nothing here touches it.

// runSetup is POST /setup and nothing after it: an https BASE_URL sets Secure
// cookies, which the harness's plain requests would drop, so no sign-in follows.
func runSetup(t *testing.T, h *harness) {
	t.Helper()
	res := h.doUnauth(t, http.MethodPost, "/api/v1/setup", connectionsSetupBody())
	res.Body.Close()
	require.Equal(t, http.StatusCreated, res.StatusCode)
}

// settingRow is the stored value of key as the table holds it: "" for no row.
func settingRow(t *testing.T, db *sql.DB, key string) string {
	t.Helper()
	var v string
	err := db.QueryRowContext(context.Background(), `SELECT value::text FROM settings WHERE key = $1`, key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return ""
	}
	require.NoError(t, err)
	return v
}

func connectionsSetupBody() map[string]any {
	return map[string]any{
		"email": "admin@example.com", "display_name": "Admin", "password": "correct-horse-battery",
	}
}

func TestSetup_WritesConnectionsOn(t *testing.T) {
	for _, base := range []string{"https://help.example.com", "http://localhost:8080"} {
		t.Run(base, func(t *testing.T) {
			h, db, cleanup := newBareHarnessMode(t, true, func(c *config.Config) { c.BaseURL = base })
			defer cleanup()
			require.Empty(t, settingRow(t, db, admin.KeyMCPConnectionsEnabled), "precondition: absent is off")

			runSetup(t, h)

			require.Equal(t, "true", settingRow(t, db, admin.KeyMCPConnectionsEnabled))
		})
	}
}

func TestSetup_UnusableBaseURLLeavesOff(t *testing.T) {
	for _, base := range []string{"http://help.example.com", "https://help.example.com/desk"} {
		t.Run(base, func(t *testing.T) {
			h, db, cleanup := newBareHarnessMode(t, true, func(c *config.Config) { c.BaseURL = base })
			defer cleanup()

			runSetup(t, h)

			require.NotEqual(t, "true", settingRow(t, db, admin.KeyMCPConnectionsEnabled))
		})
	}
}
