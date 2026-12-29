package server_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// A hook whose stored secret cannot be read is paused. An edit that does not
// send a secret is refused with 409 webhook_secret_unreadable, and sending a new
// one lifts the pause.
func TestWebhookPatch_UnreadableSecretWithoutNewSecretIs409(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	ctx := context.Background()

	res := h.doAsAdminSession(t, http.MethodPost, "/api/v1/admin/webhooks",
		map[string]any{"url": "https://8.8.8.8/hook", "events": []string{"ticket.created"},
			"secret": "the-original-signing-secret"})
	defer res.Body.Close()
	require.Equal(t, http.StatusCreated, res.StatusCode)
	var created struct {
		ID string `json:"id"`
	}
	require.NoError(t, json.NewDecoder(res.Body).Decode(&created))
	id := uuid.MustParse(created.ID)

	// Damage the stored secret the way a row sealed under another key looks.
	_, err := h.tx.ExecContext(ctx, `UPDATE webhook_configs SET secret = $2 WHERE id = $1`, id,
		"enc:v1:0000000000000000:AAAAAAAAAAAAAAAAAAAAAAAA")
	require.NoError(t, err)

	// The list says which hook it is, so the page can ask for a new secret.
	listed := func() map[string]any {
		t.Helper()
		res := h.doAsAdminSession(t, http.MethodGet, "/api/v1/admin/webhooks", nil)
		defer res.Body.Close()
		require.Equal(t, http.StatusOK, res.StatusCode)
		var hooks []map[string]any
		require.NoError(t, json.NewDecoder(res.Body).Decode(&hooks))
		require.Len(t, hooks, 1)
		return hooks[0]
	}
	require.Equal(t, true, listed()["secret_unreadable"])

	res = h.doAsAdminSession(t, http.MethodPatch, "/api/v1/admin/webhooks/"+id.String(),
		map[string]any{"events": []string{"ticket.closed"}})
	defer res.Body.Close()
	require.Equal(t, http.StatusConflict, res.StatusCode)
	var refused struct {
		Error struct{ Code string } `json:"error"`
	}
	require.NoError(t, json.NewDecoder(res.Body).Decode(&refused))
	require.Equal(t, "webhook_secret_unreadable", refused.Error.Code)

	res = h.doAsAdminSession(t, http.MethodPatch, "/api/v1/admin/webhooks/"+id.String(),
		map[string]any{"secret": "a-replacement-signing-secret"})
	defer res.Body.Close()
	require.Equal(t, http.StatusOK, res.StatusCode)

	var saved struct {
		Paused bool `json:"paused"`
	}
	require.NoError(t, json.NewDecoder(res.Body).Decode(&saved))
	require.False(t, saved.Paused, "a new secret lifts the pause")
	require.NotContains(t, listed(), "secret_unreadable", "a healthy hook omits the field")

	got, err := h.authStore.GetWebhook(ctx, id)
	require.NoError(t, err)
	require.False(t, got.SecretUnreadable)
	require.Equal(t, "a-replacement-signing-secret", got.Secret)
}
