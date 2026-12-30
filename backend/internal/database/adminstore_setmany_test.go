package database_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
)

// SetMany writes every key or none. Real Postgres, committing for real (the
// harness transaction would hide a write that had no transaction of its own).
func TestSetMany(t *testing.T) {
	t.Run("one bad value writes nothing", func(t *testing.T) {
		f := newSPPairFx(t)
		require.NoError(t, f.svc.SetString(f.ctx, admin.KeySiteName, "Old"))

		// Keys are written sorted, so site_name goes in before zz_bad fails.
		err := f.store.SetMany(f.ctx, map[string][]byte{
			admin.KeySiteName: []byte(`"New"`),
			"zz_bad":          []byte("{"),
		}, nil)
		require.ErrorContains(t, err, "zz_bad")

		got, err := f.svc.GetString(f.ctx, admin.KeySiteName)
		require.NoError(t, err)
		require.Equal(t, "Old", got)
	})

	t.Run("a secret without a secrets key writes nothing", func(t *testing.T) {
		f := newSPPairFx(t)
		require.NoError(t, f.svc.SetString(f.ctx, admin.KeySiteName, "Old"))

		err := f.store.WithKey(nil).SetMany(f.ctx, map[string][]byte{
			admin.KeySiteName:         []byte(`"New"`),
			admin.KeyOIDCClientSecret: []byte(`"s3cret"`),
		}, nil)
		require.ErrorIs(t, err, admin.ErrSecretKeyMissing)
		require.NotContains(t, err.Error(), "s3cret")

		got, err := f.svc.GetString(f.ctx, admin.KeySiteName)
		require.NoError(t, err)
		require.Equal(t, "Old", got)
	})

	t.Run("every key is stored and the secret sealed", func(t *testing.T) {
		f := newSPPairFx(t)
		require.NoError(t, f.store.SetMany(f.ctx, map[string][]byte{
			admin.KeySiteName:         []byte(`"New"`),
			admin.KeyOIDCClientSecret: []byte(`"s3cret"`),
		}, nil))

		name, err := f.svc.GetString(f.ctx, admin.KeySiteName)
		require.NoError(t, err)
		require.Equal(t, "New", name)
		secret, err := f.svc.GetString(f.ctx, admin.KeyOIDCClientSecret)
		require.NoError(t, err)
		require.Equal(t, "s3cret", secret)
		// Sealed at rest: without the key the row does not open.
		_, err = f.store.WithKey(nil).Get(f.ctx, admin.KeyOIDCClientSecret)
		require.ErrorIs(t, err, admin.ErrSecretUnreadable)
	})
}
