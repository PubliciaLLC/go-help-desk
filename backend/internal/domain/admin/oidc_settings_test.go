package admin_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/auth"
)

type failingListStore struct{ *fakeAdminStore }

func (failingListStore) List(context.Context) (map[string][]byte, error) {
	return nil, errors.New("connection refused")
}

// OIDCSettings is GetOIDCConfig for a caller that acts on "off": the sweep
// unloads a provider only when the stored settings say so, never because a read
// failed (the same reason SAMLSettings exists).
func TestOIDCSettings(t *testing.T) {
	ctx := context.Background()

	t.Run("reads what was stored", func(t *testing.T) {
		svc := admin.NewService(newFakeAdminStore())
		want := auth.OIDCConfig{Enabled: true, IssuerURL: "https://idp.example.test", ClientID: "c", ClientSecret: "s", RedirectURL: "https://x.example.test/cb"}
		require.NoError(t, svc.SetOIDCConfig(ctx, nil, want))
		got, err := svc.OIDCSettings(ctx)
		require.NoError(t, err)
		require.Equal(t, want, got)
		require.Equal(t, svc.GetOIDCConfig(ctx), got)
	})

	t.Run("nothing stored is not an error", func(t *testing.T) {
		got, err := admin.NewService(newFakeAdminStore()).OIDCSettings(ctx)
		require.NoError(t, err)
		require.Equal(t, auth.OIDCConfig{}, got)
	})

	t.Run("a failed read is an error", func(t *testing.T) {
		_, err := admin.NewService(failingListStore{newFakeAdminStore()}).OIDCSettings(ctx)
		require.Error(t, err)
	})
}
