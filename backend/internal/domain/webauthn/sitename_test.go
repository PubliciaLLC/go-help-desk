package webauthn

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// The name the browser puts on its passkey prompt is the site's.
func TestBeginRegistration_ThePromptShowsTheSiteName(t *testing.T) {
	for _, tc := range []struct{ siteName, want string }{
		{"Acme Support", "Acme Support"},
		{"", "Go Help Desk"},
	} {
		svc, err := NewService("https://help.example.com", tc.siteName)
		require.NoError(t, err)

		creation, _, err := svc.BeginRegistration(context.Background(), Account{ID: uuid.New(), Email: "sam@example.com", DisplayName: "Sam"})

		require.NoError(t, err)
		require.Equal(t, tc.want, creation.Response.RelyingParty.Name, "site name %q", tc.siteName)
	}
}
