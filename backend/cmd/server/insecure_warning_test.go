package main

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"testing"

	"github.com/stretchr/testify/require"
)

// #891: the startup error for example secrets says what changing SESSION_SECRET
// really takes. Secrets stored in the database are sealed under it, so a
// restart alone leaves the server waiting for `server rotate-secrets`.
//
// This exercises the logging shape, as scanwarning_test.go does for its warning.
func TestInsecureWarning(t *testing.T) {
	warn := func(insecure ...string) map[string]any {
		var buf bytes.Buffer
		log := slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelInfo}))
		emitInsecureWarning(log, insecure)
		if buf.Len() == 0 {
			return nil
		}
		var out map[string]any
		require.NoError(t, json.Unmarshal(buf.Bytes(), &out))
		return out
	}

	t.Run("SESSION_SECRET: says keep the old value, rotate-secrets if secrets are saved, and links the steps", func(t *testing.T) {
		got := warn("SESSION_SECRET")
		require.NotNil(t, got)
		require.Equal(t, "ERROR", got["level"])
		require.Contains(t, got["fix"], "openssl rand -base64 32")
		require.Contains(t, got["fix"], "keep the old SESSION_SECRET")
		require.Contains(t, got["fix"], "server rotate-secrets --confirm")
		require.Contains(t, got["fix"], "https://gohelpdesk.org/docs/getting-started#change-session-secret")
	})

	t.Run("SESSION_SECRET: the impact is what the value really exposes", func(t *testing.T) {
		got := warn("SESSION_SECRET")
		require.Contains(t, got["impact"], "forge sign-in sessions")
		require.Contains(t, got["impact"], "copy of the database")
		require.NotContains(t, got["impact"], "API tokens")
	})

	t.Run("JWT_SECRET alone: the fix is unchanged and the impact names OAuth tokens", func(t *testing.T) {
		got := warn("JWT_SECRET")
		require.NotNil(t, got)
		require.Equal(t, "generate real values with: openssl rand -base64 32", got["fix"])
		require.Equal(t, "anyone who knows JWT_SECRET can forge OAuth access tokens", got["impact"])
	})

	t.Run("nothing insecure: no line at all", func(t *testing.T) {
		require.Nil(t, warn())
	})
}
