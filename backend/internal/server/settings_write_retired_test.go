package server_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
)

// settings:write is no longer offered (the users:write precedent), and a key
// that was issued with it before keeps authenticating: it reads settings, as
// write has always implied read, and it still writes nothing a key could not.
func TestSettingsWrite_NewKeysCannotHoldItOldOnesStillWork(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	admin := h.session(t, asAdmin)

	t.Run("creating one is 400 invalid_scope, by every route that creates keys", func(t *testing.T) {
		for name, path := range map[string]string{"own": meKeys, "on behalf": adminKeys} {
			body := map[string]any{"name": "w", "scopes": []string{"settings:write"}, "expires_at": inYears(1)}
			if name == "on behalf" {
				body["user_id"] = h.adminID.String()
			}
			res := h.doSession(t, admin, http.MethodPost, path, body)
			b := readAll(t, res)
			require.Equal(t, http.StatusBadRequest, res.StatusCode, "%s: %s", name, b)
			require.Equal(t, "invalid_scope", errCodeOf(t, b), name)
		}
	})

	t.Run("a key stored with it still authenticates and reads", func(t *testing.T) {
		token := h.mintLegacySettingsWriteKey(t)
		res := requestWithKey(t, h, token, "/api/v1/admin/settings")
		b := readAll(t, res)
		require.Equal(t, http.StatusOK, res.StatusCode, "a stored settings:write key still reads: %s", b)
	})
}

// mintLegacySettingsWriteKey returns the raw token of an administrator's key
// that holds settings:write and nothing else, the way a key issued before the
// scope was retired does. The API refuses to make one now, so it is made as
// settings:read and rewritten in the table.
func (h *harness) mintLegacySettingsWriteKey(t *testing.T) string {
	t.Helper()
	k := h.mintMine(t, h.session(t, asAdmin), "settings:read")
	_, err := h.tx.Exec(`UPDATE api_keys SET scopes = ARRAY['settings:write'] WHERE id = $1`, k.ID)
	require.NoError(t, err)
	return k.Token
}
