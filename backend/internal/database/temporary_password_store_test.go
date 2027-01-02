package database_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/userstore"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/audit"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

// SetTemporaryPassword writes only while the account is as it was when the mail
// went (#876), and a rehash keeps the expiry. The statements that clear it are
// covered from their callers (server and console tests); the CHECK refuses any
// of them that forgets.
func TestUserStore_SetTemporaryPassword(t *testing.T) {
	db, closeDB := testutil.NewDB(t)
	defer closeDB()
	q, rollback := testutil.TxQueries(t, db)
	defer rollback()
	s := userstore.New(q)
	ctx := context.Background()
	expires := time.Now().Add(time.Hour).UTC().Truncate(time.Minute)

	pending := func(disabled, allowed bool) user.User {
		u := user.User{ID: uuid.New(), Email: uuid.NewString() + "@example.com", DisplayName: "P", Role: user.RoleUser,
			Disabled: disabled, FirstPasswordAllowed: allowed, CreatedAt: time.Now(), UpdatedAt: time.Now()}
		require.NoError(t, s.Create(ctx, u))
		if disabled {
			_, _, err := s.DisableUnlessLastAdmin(ctx, u.ID, nil, nil)
			require.NoError(t, err)
		}
		return u
	}
	set := func(u user.User, sentTo string) bool {
		stored, err := s.SetTemporaryPassword(ctx, u.ID, sentTo, "hash-one", expires, audit.Entry{
			ID: uuid.New(), EntityType: "user", EntityID: u.ID, Action: "temporary_password_issued", CreatedAt: time.Now()})
		require.NoError(t, err)
		return stored
	}

	off := pending(true, true)
	require.False(t, set(off, off.Email), "disabled")
	chosen := pending(false, false)
	require.False(t, set(chosen, chosen.Email), "not waiting for a first password")
	moved := pending(false, true)
	require.False(t, set(moved, "old-address@example.com"), "the address changed")

	u := pending(false, true)
	require.True(t, set(u, u.Email))
	got, err := s.GetByID(ctx, u.ID)
	require.NoError(t, err)
	require.Equal(t, "hash-one", got.PasswordHash)
	require.True(t, got.MustChangePassword)
	require.False(t, got.FirstPasswordAllowed)
	require.Equal(t, u.SessionEpoch, got.SessionEpoch, "there was no session to end")
	require.True(t, expires.Equal(*got.TemporaryPasswordExpiresAt))

	rehashed, err := s.RehashPassword(ctx, u.ID, "hash-one", "hash-two")
	require.NoError(t, err)
	require.True(t, rehashed)
	got, err = s.GetByID(ctx, u.ID)
	require.NoError(t, err)
	require.NotNil(t, got.TemporaryPasswordExpiresAt, "a rehash is the same password")
}
