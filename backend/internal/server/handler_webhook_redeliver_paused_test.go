package server_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// A replay on a hook that is paused (its API key died) used to answer "this
// webhook is disabled; enable it to redeliver". Enabling does nothing for a
// paused hook: only a signed-in administrator re-approving it lifts the pause,
// so the message sent the administrator to a switch that was already on.
func TestWebhookRedeliver_APausedHookSaysItIsPausedAndNotDisabled(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	_, keyID := h.mintAdminKey(t, "webhooks:write", "webhooks:read")
	id := h.seedHookWithURL(t, "https://8.8.8.8/hook", &keyID)
	hook := h.hook(t, id)
	delivery := recordDelivery(t, h, hook, time.Now().UTC(), 200, "")

	require.NoError(t, h.authStore.Delete(context.Background(), keyID))
	require.True(t, h.hook(t, id).Paused)

	res := h.doAsAdmin(t, http.MethodPost, hooksPath+"/"+id.String()+"/deliveries/"+delivery.String()+"/redeliver", nil)
	body := readAll(t, res)
	require.Equal(t, http.StatusConflict, res.StatusCode, string(body))
	var e struct {
		Error struct{ Code, Message string }
	}
	require.NoError(t, json.Unmarshal(body, &e))
	require.Equal(t, "webhook_paused", e.Error.Code)
	require.Contains(t, e.Error.Message, "re-approve")
	require.NotContains(t, e.Error.Message, "disabled")
	require.Equal(t, 0, queuedWebhookRows(t, h), "a refusal must queue nothing")
}

// A hook paused because its signing secret cannot be read is not helped by
// re-approving it, so redeliver names the secret instead.
func TestWebhookRedeliver_AnUnreadableSecretSaysToSetANewOne(t *testing.T) {
	h, cleanup := newHarness(t)
	defer cleanup()
	id := h.seedHookWithURL(t, "https://8.8.8.8/hook", nil)
	delivery := recordDelivery(t, h, h.hook(t, id), time.Now().UTC(), 200, "")

	// Damage the stored secret the way a row sealed under another key looks.
	_, err := h.tx.ExecContext(context.Background(), `UPDATE webhook_configs SET secret = $2 WHERE id = $1`, id,
		"enc:v1:0000000000000000:AAAAAAAAAAAAAAAAAAAAAAAA")
	require.NoError(t, err)
	require.True(t, h.hook(t, id).Paused)

	res := h.doAsAdmin(t, http.MethodPost, hooksPath+"/"+id.String()+"/deliveries/"+delivery.String()+"/redeliver", nil)
	body := readAll(t, res)
	require.Equal(t, http.StatusConflict, res.StatusCode, string(body))
	var e struct {
		Error struct{ Code, Message string }
	}
	require.NoError(t, json.Unmarshal(body, &e))
	require.Equal(t, "webhook_secret_unreadable", e.Error.Code)
	require.NotContains(t, e.Error.Message, "re-approve")
	require.Equal(t, 0, queuedWebhookRows(t, h), "a refusal must queue nothing")
}
