package server

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/authstore"
)

// A hook whose stored secret cannot be read is paused, and an edit that does not
// send a secret is refused (409 webhook_secret_unreadable): the change would
// otherwise be written on a hook whose signing key is not known.
func TestWebhookPatch_UnreadableSecretRefusesEditsWithoutSecret(t *testing.T) {
	unreadable := func() authstore.WebhookConfig {
		return authstore.WebhookConfig{
			ID: uuid.New(), URL: "https://same.example/hook", Events: []string{"*"}, Enabled: true,
			SecretUnreadable: true, Paused: true, PausedReason: authstore.SecretUnreadableReason,
		}
	}

	cases := []struct {
		name  string
		patch webhookPatch
	}{
		{name: "events only", patch: webhookPatch{events: []string{"ticket.closed"}}},
		{name: "switching it off", patch: webhookPatch{enabled: ptr(false)}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := tc.patch.applyTo(unreadable(), true)
			require.ErrorIs(t, err, errSecretUnreadable)
			require.Equal(t, authstore.WebhookConfig{}, got, "nothing to write comes back with the refusal")
		})
	}
}

// Sending a secret, even an empty one, replaces the unreadable value and clears
// the state. An empty one leaves the hook unsigned, as the API says.
func TestWebhookPatch_NewSecretUnpauses(t *testing.T) {
	before := authstore.WebhookConfig{
		ID: uuid.New(), URL: "https://same.example/hook", Events: []string{"*"}, Enabled: true,
		SecretUnreadable: true, Paused: true, PausedReason: authstore.SecretUnreadableReason,
	}

	t.Run("a new secret", func(t *testing.T) {
		got, err := webhookPatch{secret: str("a-brand-new-signing-secret")}.applyTo(before, false)
		require.NoError(t, err)
		require.False(t, got.SecretUnreadable)
		require.Equal(t, "a-brand-new-signing-secret", got.Secret)
	})

	t.Run("an empty secret clears it", func(t *testing.T) {
		got, err := webhookPatch{secret: str("")}.applyTo(before, false)
		require.NoError(t, err)
		require.False(t, got.SecretUnreadable)
		require.Equal(t, "", got.Secret)
	})
}

// A hook cleared by adoption is disabled with no secret. Re-enabling it with no
// new secret is accepted, and it then sends unsigned like any hook made without
// a secret: no marker is kept and nothing refuses it.
func TestWebhookPatch_ReenablingAClearedHookWithoutSecretIsAccepted(t *testing.T) {
	cleared := authstore.WebhookConfig{
		ID: uuid.New(), URL: "https://same.example/hook", Events: []string{"*"}, Enabled: false,
	}
	got, err := webhookPatch{enabled: ptr(true)}.applyTo(cleared, true)
	require.NoError(t, err)
	require.True(t, got.Enabled)
	require.Equal(t, "", got.Secret)
	require.False(t, got.SecretUnreadable)
	require.False(t, got.Paused)
}

// Clearing an unreadable secret changes the signature, although the plaintext
// before and after are both empty, so the audit must still record it.
func TestWebhookAudit_ClearingAnUnreadableSecretIsSigChanged(t *testing.T) {
	actor := uuid.New()
	before := authstore.WebhookConfig{
		ID: uuid.New(), URL: "https://same.example/hook", Events: []string{"*"}, Enabled: true,
		SecretUnreadable: true,
	}
	after := before
	after.SecretUnreadable = false

	e := webhookUpdatedEntry(actor, before, after)
	require.NotNil(t, e, "the signature changed from unreadable to unsigned")
	require.Equal(t, true, e.After["signature_changed"])
}

// A re-save that leaves the secret as it is writes no entry.
func TestWebhookAudit_ResaveWithoutSecretChangeWritesNoEntry(t *testing.T) {
	before := authstore.WebhookConfig{
		ID: uuid.New(), URL: "https://same.example/hook", Events: []string{"*"}, Enabled: true,
		Secret: "the-same-signing-secret-again",
	}
	require.Nil(t, webhookUpdatedEntry(uuid.New(), before, before))
}

func str(s string) *string { return &s }
