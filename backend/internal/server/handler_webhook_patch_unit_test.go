package server

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/authstore"
)

// The edit of a hook is decided on the hook as it is when the change is
// written, not on the copy the request read first (S1). A stale session that
// saves the events of a hook someone has just moved must neither put the old
// address back nor ask for proof it does not need, and a re-point is judged
// against the address the row holds now.
func TestWebhookPatch_IsAppliedToTheRowAsItIsNow(t *testing.T) {
	key := uuid.New()
	str := func(s string) *string { return &s }
	locked := func(url string, link *uuid.UUID) authstore.WebhookConfig {
		return authstore.WebhookConfig{ID: uuid.New(), URL: url, Events: []string{"*"}, Enabled: true, APIKeyID: link, Paused: link != nil}
	}

	t.Run("an edit of the events keeps what a concurrent re-point wrote", func(t *testing.T) {
		now := locked("https://moved.example/hook", nil) // fresh session re-pointed it, unlinked
		got, err := webhookPatch{events: []string{"ticket.closed"}}.applyTo(now, false)
		require.NoError(t, err)
		require.Equal(t, "https://moved.example/hook", got.URL, "the old address is not put back")
		require.Nil(t, got.APIKeyID, "nor the old key link")
		require.Equal(t, []string{"ticket.closed"}, got.Events)
	})

	t.Run("a stale session's whole-form save, built on a hook that has since moved, is a re-point", func(t *testing.T) {
		now := locked("https://moved.example/hook", nil)
		// The form still carries the address the session read before the move.
		_, err := webhookPatch{url: str("https://old.example/hook"), events: []string{"ticket.closed"}}.applyTo(now, false)
		require.ErrorIs(t, err, errNeedsProof)
	})

	t.Run("the address as it is now, resent by a stale session, is not asked for", func(t *testing.T) {
		now := locked("https://same.example/hook", &key)
		got, err := webhookPatch{url: str("https://same.example/hook"), events: []string{"ticket.closed"}}.applyTo(now, false)
		require.NoError(t, err)
		require.Equal(t, &key, got.APIKeyID, "an edit that is not an approval keeps the link")
		require.True(t, got.Paused, "and the pause")
	})

	t.Run("a fresh session's re-point unlinks the hook", func(t *testing.T) {
		got, err := webhookPatch{url: str("https://new.example/hook")}.applyTo(locked("https://same.example/hook", &key), true)
		require.NoError(t, err)
		require.Equal(t, "https://new.example/hook", got.URL)
		require.Nil(t, got.APIKeyID)
	})

	t.Run("a stale session's re-point changes nothing", func(t *testing.T) {
		before := locked("https://same.example/hook", &key)
		got, err := webhookPatch{url: str("https://new.example/hook"), enabled: new(bool)}.applyTo(before, false)
		require.ErrorIs(t, err, errNeedsProof)
		require.Equal(t, authstore.WebhookConfig{}, got, "nothing to write comes back with the refusal")
	})

	// Turning a hook back on re-opens the channel exactly as reapprove does, so
	// it is judged on the locked row like a re-point (Opus owner question).
	t.Run("a stale session cannot turn a disabled hook on", func(t *testing.T) {
		off := locked("https://same.example/hook", nil)
		off.Enabled = false
		got, err := webhookPatch{enabled: ptr(true)}.applyTo(off, false)
		require.ErrorIs(t, err, errNeedsProof)
		require.Equal(t, authstore.WebhookConfig{}, got)
	})

	t.Run("a fresh session can", func(t *testing.T) {
		off := locked("https://same.example/hook", nil)
		off.Enabled = false
		got, err := webhookPatch{enabled: ptr(true)}.applyTo(off, true)
		require.NoError(t, err)
		require.True(t, got.Enabled)
	})

	t.Run("enabled true on a hook that is on asks for nothing", func(t *testing.T) {
		got, err := webhookPatch{enabled: ptr(true)}.applyTo(locked("https://same.example/hook", nil), false)
		require.NoError(t, err)
		require.True(t, got.Enabled)
	})

	t.Run("a stale session may still turn a hook off", func(t *testing.T) {
		got, err := webhookPatch{enabled: ptr(false)}.applyTo(locked("https://same.example/hook", nil), false)
		require.NoError(t, err)
		require.False(t, got.Enabled)
	})
}

func ptr[T any](v T) *T { return &v }
