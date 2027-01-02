package userstore_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/publiciallc/go-help-desk/backend/internal/database/userstore"
	"github.com/publiciallc/go-help-desk/backend/internal/database/webauthnstore"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/user"
	"github.com/publiciallc/go-help-desk/backend/internal/domain/webauthn"
	"github.com/publiciallc/go-help-desk/backend/internal/testutil"
)

// FactorHoldersByRole is the settings-page count: how many accounts hold an
// authenticator app or a passkey, by role. It is a property of the SQL, so it
// is tested against a real database. Counts are compared as deltas, because
// the transaction may see rows the database was seeded with.
func TestFactorHoldersByRole(t *testing.T) {
	db, closeDB := testutil.NewDB(t)
	t.Cleanup(closeDB)
	q, tx, rollback := testutil.TxQueriesTx(t, db)
	testutil.UseSecretsKey(t, tx, testAtRestKey())
	t.Cleanup(rollback)
	store := userstore.New(q).WithKey(testAtRestKey())
	passkeys := webauthnstore.New(q)
	ctx := context.Background()
	now := time.Now().UTC()

	add := func(role user.Role, mfaEnabled bool, secret string, passkey bool, extra string) {
		t.Helper()
		id := uuid.New()
		require.NoError(t, store.Create(ctx, user.User{
			ID: id, Email: id.String() + "@test.local", DisplayName: "x", Role: role,
			MFAEnabled: mfaEnabled, MFASecret: secret, CreatedAt: now, UpdatedAt: now,
		}))
		if extra != "" {
			_, err := tx.ExecContext(ctx, `UPDATE users SET `+extra+` WHERE id = $1`, id)
			require.NoError(t, err)
		}
		if passkey {
			require.NoError(t, passkeys.Create(ctx, webauthn.Credential{
				UserID: id, CredentialID: []byte("cred-" + id.String()),
				PublicKey: []byte("cose"), Transports: []string{"usb"}, AAGUID: []byte("model"), Name: "a key",
			}))
		}
	}
	count := func() map[user.Role]int {
		t.Helper()
		got, err := store.FactorHoldersByRole(ctx)
		require.NoError(t, err)
		return got
	}
	before := count()
	for _, r := range []user.Role{user.RoleAdmin, user.RoleStaff, user.RoleUser} {
		require.Contains(t, before, r, "every role is present, zero included")
	}

	add(user.RoleStaff, true, "TOTPSECRET", false, "") // authenticator only: counted
	add(user.RoleUser, false, "", true, "")            // passkey only: counted
	add(user.RoleAdmin, true, "TOTPSECRET", true, "")  // both: counted once
	add(user.RoleStaff, true, "TOTPSECRET", false, "deleted_at = now()")
	add(user.RoleStaff, true, "TOTPSECRET", false, "disabled = true")
	add(user.RoleStaff, false, "", true, "service_account = true") // the inert constraint allows no TOTP here
	add(user.RoleStaff, false, "", false, "")                      // no factor: not counted

	got := count()
	require.Equal(t, before[user.RoleAdmin]+1, got[user.RoleAdmin], "admin")
	require.Equal(t, before[user.RoleStaff]+1, got[user.RoleStaff], "staff")
	require.Equal(t, before[user.RoleUser]+1, got[user.RoleUser], "user")
}
