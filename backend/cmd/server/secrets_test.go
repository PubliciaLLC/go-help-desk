package main

import (
	"bytes"
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/atrest"
	"github.com/publiciallc/go-help-desk/backend/internal/database/atreststore"
	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

const (
	cliOldSecret = "0123456789abcdef0123456789abcdef-before-rotation"
	cliNewSecret = "fedcba9876543210fedcba9876543210-after-rotation"
)

// The operator rotates from the old secret to the new one, and the server then
// starts under the new one and reads the same secrets.
func TestRotate_ThenStartWithNewKeyReadsSameSecrets(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	defer closeDB()
	ctx := context.Background()
	oldKey, err := atrest.DeriveKey(cliOldSecret)
	require.NoError(t, err)
	_, err = db.SQL.Exec(`INSERT INTO settings (key, value) VALUES ('oidc_client_secret', '"client-secret"'::jsonb)
		ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value`)
	require.NoError(t, err)
	_, err = atreststore.Open(ctx, db.SQL, oldKey)
	require.NoError(t, err)

	var out bytes.Buffer
	require.NoError(t, rotateSecrets(ctx, db.SQL, cliNewSecret, cliOldSecret, true, &out))

	newKey, err := atrest.DeriveKey(cliNewSecret)
	require.NoError(t, err)
	rep, err := atreststore.Open(ctx, db.SQL, newKey)
	require.NoError(t, err, "the server starts under the new secret")
	require.Empty(t, rep.Unreadable)

	var stored string
	require.NoError(t, db.SQL.QueryRow(`SELECT value #>> '{}' FROM settings WHERE key = 'oidc_client_secret'`).Scan(&stored))
	got, err := newKey.Open("settings/oidc_client_secret", stored)
	require.NoError(t, err)
	require.Equal(t, `"client-secret"`, got)
}

func TestRotateSecrets_NeedsThePreviousSecret(t *testing.T) {
	db, closeDB := testutil.NewIsolatedDB(t)
	defer closeDB()
	var out bytes.Buffer
	err := rotateSecrets(context.Background(), db.SQL, cliNewSecret, "", true, &out)
	require.ErrorContains(t, err, "SESSION_SECRET_PREVIOUS")
}
