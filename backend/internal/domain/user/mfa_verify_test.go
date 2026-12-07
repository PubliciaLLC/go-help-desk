package user_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/pquerna/otp/totp"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
)

// An enabled account whose TOTP secret reads as unset (an unreadable sealed
// value) must fail closed. An empty secret is a valid base32 key to the TOTP
// library, so a code computed from "" would otherwise verify for anyone.
func TestVerifyMFACodeSecret_EmptySecretNeverVerifies(t *testing.T) {
	ctx := context.Background()
	emptyKeyCode, err := totp.GenerateCode("", time.Now())
	require.NoError(t, err)

	cases := []struct {
		name    string
		secret  string
		code    string
		enabled bool
	}{
		{name: "unreadable secret, code from empty key", secret: "", code: emptyKeyCode, enabled: true},
		{name: "unreadable secret, arbitrary code", secret: "", code: "000000", enabled: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store := newFakeUserStore()
			u := user.User{ID: uuid.New(), Email: "a@test.local", MFAEnabled: tc.enabled, MFASecret: tc.secret}
			store.seed(u)

			got, err := user.NewService(store, testCeiling).VerifyMFACodeSecret(ctx, u.ID, tc.code)
			require.Error(t, err)
			require.Empty(t, got)
		})
	}
}

// A readable enrolled secret still verifies its own code: the refusal above
// must not reach the normal path.
func TestVerifyMFACodeSecret_ReadableSecretVerifies(t *testing.T) {
	ctx := context.Background()
	key, err := totp.Generate(totp.GenerateOpts{Issuer: "t", AccountName: "a@test.local"})
	require.NoError(t, err)
	code, err := totp.GenerateCode(key.Secret(), time.Now())
	require.NoError(t, err)

	store := newFakeUserStore()
	u := user.User{ID: uuid.New(), Email: "a@test.local", MFAEnabled: true, MFASecret: key.Secret()}
	store.seed(u)

	got, err := user.NewService(store, testCeiling).VerifyMFACodeSecret(ctx, u.ID, code)
	require.NoError(t, err)
	require.Equal(t, key.Secret(), got)
}
