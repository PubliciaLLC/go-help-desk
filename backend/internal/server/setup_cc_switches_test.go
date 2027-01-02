package server_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/config"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
)

// A fresh install with email configured starts with both CC switches on, since
// copy recipients are mailed. Without email setup writes neither, because
// turning either on without email is refused: the rows stay absent (off).
func TestSetup_WritesCCSwitchesOnlyWithEmail(t *testing.T) {
	t.Run("email configured", func(t *testing.T) {
		h, db, cleanup := newBareHarnessMode(t, true, func(c *config.Config) { emailOn(c) })
		defer cleanup()

		runSetup(t, h)

		require.Equal(t, "true", settingRow(t, db, admin.KeyTicketCCEnabled))
		require.Equal(t, "true", settingRow(t, db, admin.KeyGuestCCEnabled))
	})
	t.Run("email not configured", func(t *testing.T) {
		h, db, cleanup := newBareHarnessMode(t, true, nil)
		defer cleanup()

		runSetup(t, h)

		require.Empty(t, settingRow(t, db, admin.KeyTicketCCEnabled))
		require.Empty(t, settingRow(t, db, admin.KeyGuestCCEnabled))
	})
}
