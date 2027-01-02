package server_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/pquerna/otp/totp"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
)

// An enabled account whose TOTP secret does not open (an unreadable sealed
// value) reads as unset. A code computed from the empty key must not verify:
// anyone holding only the password could otherwise sign in past the factor.
func TestMFA_UnreadableSecretRefusesTheEmptyKeyCode(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()
	mfaOptionalForStaff(t, h)
	require.NoError(t, h.adminSvc.SetBool(ctx, admin.KeyMFAEnabled, false))

	// Enabled, with a sealed-looking value that cannot be opened.
	_, err := h.tx.Exec(`UPDATE users SET mfa_enabled = true, mfa_secret = 'enc:v1:not-a-real-envelope', mfa_fp = 'x' WHERE id = $1`, h.staffID)
	require.NoError(t, err)

	code, err := totp.GenerateCode("", time.Now())
	require.NoError(t, err)

	s := staffPasswordLogin(t, h)
	res, body := s.send(t, http.MethodPost, "/api/v1/auth/local/mfa/verify", map[string]any{"code": code})
	require.Equal(t, http.StatusUnauthorized, res.StatusCode, "body: %s", body)
}
