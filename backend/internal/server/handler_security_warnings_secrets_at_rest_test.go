package server_test

import (
	"io"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/atreststore"
)

// secrets_at_rest is what the start of this process found about the stored
// secrets. It is the only place an administrator learns that a value could not
// be read (it reads as unset, and its webhook is paused) or was found in clear.

func TestGetSecurityWarnings_SecretsAtRestWithoutAStartReportIsEmpty(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()

	resp := h.doAsAdmin(t, http.MethodGet, "/api/v1/admin/security-warnings", nil)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	raw, err := io.ReadAll(resp.Body)
	require.NoError(t, err)

	// Always an object, and unreadable is always an array, never null.
	require.Contains(t, string(raw), `"secrets_at_rest":{"key_id":"","plaintext":0,"unreadable":[],"unreadable_totp_accounts":0}`)
}

func TestGetSecurityWarnings_SecretsAtRestReportsWhatTheStartFound(t *testing.T) {
	const (
		hook1 = "6f1c0a52-0000-4000-8000-000000000001"
		user1 = "6f1c0a52-0000-4000-8000-000000000002"
		user2 = "6f1c0a52-0000-4000-8000-000000000003"
	)
	h, cleanup := newHarness(t)
	defer cleanup()
	h.srv.SetSecretsAtRest(atreststore.Report{
		KeyID:  "0123456789abcdef",
		Sealed: 2,
		Unreadable: []string{
			"settings/oidc_client_secret",
			"webhook_configs.secret/" + hook1,
			"users.mfa_secret/" + user1,
			"users.mfa_secret/" + user2,
		},
	})

	resp := h.doAsAdmin(t, http.MethodGet, "/api/v1/admin/security-warnings", nil)
	require.Equal(t, http.StatusOK, resp.StatusCode)

	var body struct {
		SecretsAtRest struct {
			KeyID                  string   `json:"key_id"`
			Plaintext              int      `json:"plaintext"`
			Unreadable             []string `json:"unreadable"`
			UnreadableTOTPAccounts int      `json:"unreadable_totp_accounts"`
		} `json:"secrets_at_rest"`
	}
	decodeJSON(t, resp, &body)

	got := body.SecretsAtRest
	require.Equal(t, "0123456789abcdef", got.KeyID)
	require.Equal(t, 2, got.Plaintext, "values found in clear at the start and sealed then")
	require.Equal(t, []string{
		"settings/oidc_client_secret",
		"webhook_configs.secret/" + hook1,
		"users.mfa_secret/" + user1,
		"users.mfa_secret/" + user2,
	}, got.Unreadable)
	require.Equal(t, 2, got.UnreadableTOTPAccounts, "only the users.mfa_secret locations count as TOTP accounts")
}
