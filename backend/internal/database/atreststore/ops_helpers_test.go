package atreststore

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/atrest"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

// seedSealedNamed writes the setting name sealed under key, as adminstore
// stores a secret: its JSON text is sealed, and the envelope is stored as a JSON
// string.
func seedSealedNamed(t *testing.T, db *testutil.DB, key *atrest.Key, name, plaintext string) {
	t.Helper()
	text, err := json.Marshal(plaintext)
	require.NoError(t, err)
	sealed, err := key.Seal("settings/"+name, string(text))
	require.NoError(t, err)
	raw, err := json.Marshal(sealed)
	require.NoError(t, err)
	_, err = db.SQL.Exec(`INSERT INTO settings (key, value) VALUES ($1, $2::jsonb)
		ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value`, name, string(raw))
	require.NoError(t, err)
}

// seedRawSetting writes a setting as the JSON text given: a bool, for example.
func seedRawSetting(t *testing.T, db *testutil.DB, name, rawJSON string) {
	t.Helper()
	_, err := db.SQL.Exec(`INSERT INTO settings (key, value) VALUES ($1, $2::jsonb)
		ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value`, name, rawJSON)
	require.NoError(t, err)
}

// insertSealedTOTP writes an account whose TOTP secret is sealed as sealed, with
// the fingerprint of plain, as sealing leaves it.
func insertSealedTOTP(t *testing.T, db *testutil.DB, id uuid.UUID, sealed, plain string) {
	t.Helper()
	_, err := db.SQL.Exec(`INSERT INTO users (id, email, display_name, role, mfa_secret, mfa_enabled, mfa_fp)
		VALUES ($1, $2, 'T', 'user', $3, true, $4)`, id, id.String()+"@test.local", sealed, auth.TOTPFingerprint(plain))
	require.NoError(t, err)
}

// storedSecrets returns the check row, the settings, and every stored secret
// column: webhook secrets with their enabled flag, and TOTP columns. A test
// compares two of these to prove a command changed nothing.
func storedSecrets(t *testing.T, db *testutil.DB) string {
	t.Helper()
	var out string
	require.NoError(t, db.SQL.QueryRow(`SELECT
		coalesce((SELECT string_agg(id::text || '|' || enabled::text || '|' || secret, ',' ORDER BY id) FROM webhook_configs), '')
		|| ' ~ ' ||
		coalesce((SELECT string_agg(id::text || '|' || mfa_enabled::text || '|' || mfa_secret || '|' || mfa_fp, ',' ORDER BY id) FROM users), '')`).Scan(&out))
	return snapshot(t, db) + " ~~ " + out
}

// webhookRow returns the enabled flag and the stored secret of a hook.
func webhookRow(t *testing.T, db *testutil.DB, id uuid.UUID) (enabled bool, secret string) {
	t.Helper()
	require.NoError(t, db.SQL.QueryRow(`SELECT enabled, secret FROM webhook_configs WHERE id = $1`, id).Scan(&enabled, &secret))
	return enabled, secret
}

// failAt is a step hook that fails once n values have been written.
func failAt(n int) func(int) error {
	return func(written int) error {
		if written == n {
			return errInjected
		}
		return nil
	}
}

var errInjected = errors.New("injected failure")
