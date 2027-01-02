package admin_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/admin"
)

// failingKeyStore is a store whose read of one key fails with err, as a
// database fault on that row does; every other key reads as usual.
type failingKeyStore struct {
	*fakeAdminStore
	key string
	err error
}

func (f failingKeyStore) Get(ctx context.Context, key string) ([]byte, error) {
	if key == f.key {
		return nil, f.err
	}
	return f.fakeAdminStore.Get(ctx, key)
}

// wantBool is the check for a reader that answers a bool or an error.
func wantBool(t *testing.T, want bool) func(bool, error) {
	return func(got bool, err error) {
		t.Helper()
		require.NoError(t, err)
		require.Equal(t, want, got)
	}
}

// seed stores each value as JSON, or as the raw bytes when it is a string
// that is not valid JSON (for a damaged row).
func seed(t *testing.T, f *fakeAdminStore, kv map[string]any) {
	t.Helper()
	for k, v := range kv {
		if raw, ok := v.(string); ok && raw == "not json" {
			f.data[k] = []byte(raw)
			continue
		}
		b, err := json.Marshal(v)
		require.NoError(t, err)
		f.data[k] = b
	}
}

// The sign-in policy readers that decide a sign-in answer an error when a read
// fails, and never "off" or "no roles": an unreadable restriction must not
// become no restriction. No row is the default, and a damaged switch reads as it
// always has (off). Damaged role lists are in unreadable_list_test.go.
func TestSignInPolicyReaders_AFailedReadIsAnError(t *testing.T) {
	ctx := context.Background()
	fault := errors.New("connection refused")

	t.Run("no row is the default", func(t *testing.T) {
		svc := admin.NewService(newFakeAdminStore())
		got, err := svc.MFARequiredFor(ctx, "staff")
		require.NoError(t, err)
		require.False(t, got)
		got, err = svc.PasskeyRequiredFor(ctx, "staff")
		require.NoError(t, err)
		require.False(t, got)
		saml, err := svc.ReadSAMLEnabled(ctx)
		require.NoError(t, err)
		require.False(t, saml)
	})

	t.Run("a damaged switch reads as before", func(t *testing.T) {
		f := newFakeAdminStore()
		seed(t, f, map[string]any{
			admin.KeyMFAEnabled: "not json", admin.KeyMFAEnforcedRoles: "not json",
			admin.KeyPasskeyRequiredRoles: "not json", admin.KeySAMLEnabled: "not json",
		})
		svc := admin.NewService(f)
		got, err := svc.MFARequiredFor(ctx, "staff")
		require.NoError(t, err)
		require.False(t, got)
		got, err = svc.PasskeyRequiredFor(ctx, "staff")
		require.NoError(t, err)
		require.False(t, got)
		saml, err := svc.ReadSAMLEnabled(ctx)
		require.NoError(t, err)
		require.False(t, saml)
	})

	t.Run("a set policy is read", func(t *testing.T) {
		f := newFakeAdminStore()
		seed(t, f, map[string]any{
			admin.KeyMFAEnabled: true, admin.KeyMFAEnforcedRoles: []string{"staff"},
			admin.KeyPasskeyRequiredRoles: []string{"user"}, admin.KeySAMLEnabled: true,
		})
		svc := admin.NewService(f)
		got, err := svc.MFARequiredFor(ctx, "staff")
		require.NoError(t, err)
		require.True(t, got)
		got, err = svc.PasskeyRequiredFor(ctx, "user")
		require.NoError(t, err)
		require.True(t, got)
		saml, err := svc.ReadSAMLEnabled(ctx)
		require.NoError(t, err)
		require.True(t, saml)
	})

	type call func(svc *admin.Service) error
	mfa := func(svc *admin.Service) error { _, err := svc.MFARequiredFor(ctx, "staff"); return err }
	passkey := func(svc *admin.Service) error { _, err := svc.PasskeyRequiredFor(ctx, "staff"); return err }
	saml := func(svc *admin.Service) error { _, err := svc.ReadSAMLEnabled(ctx); return err }
	healthy := map[string]any{admin.KeyMFAEnabled: true, admin.KeyMFAEnforcedRoles: []string{"staff"},
		admin.KeyPasskeyRequiredRoles: []string{"staff"}, admin.KeySAMLEnabled: true}

	cases := []struct {
		name string
		read call
		key  string // the key whose read fails
	}{
		{"MFARequiredFor, mfa_enabled", mfa, admin.KeyMFAEnabled},
		{"MFARequiredFor, mfa_enforced_roles", mfa, admin.KeyMFAEnforcedRoles},
		{"MFARequiredFor, passkey_required_roles", mfa, admin.KeyPasskeyRequiredRoles},
		{"PasskeyRequiredFor, mfa_enabled", passkey, admin.KeyMFAEnabled},
		{"PasskeyRequiredFor, passkey_required_roles", passkey, admin.KeyPasskeyRequiredRoles},
		{"ReadSAMLEnabled, saml_enabled", saml, admin.KeySAMLEnabled},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFakeAdminStore()
			seed(t, f, healthy)
			svc := admin.NewService(failingKeyStore{fakeAdminStore: f, key: tc.key, err: fault})
			err := tc.read(svc)
			require.Error(t, err)
			require.ErrorIs(t, err, fault)
			require.Contains(t, err.Error(), tc.key, "the error names the setting")
		})
	}

	t.Run("with mfa_enabled off a failing list is not read", func(t *testing.T) {
		f := newFakeAdminStore()
		seed(t, f, map[string]any{admin.KeyMFAEnabled: false})
		svc := admin.NewService(failingKeyStore{fakeAdminStore: f, key: admin.KeyMFAEnforcedRoles, err: fault})
		got, err := svc.MFARequiredFor(ctx, "staff")
		require.NoError(t, err)
		require.False(t, got)
		got, err = svc.PasskeyRequiredFor(ctx, "staff")
		require.NoError(t, err)
		require.False(t, got)
	})
}
